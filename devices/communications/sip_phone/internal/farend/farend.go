// Package farend is a SIP far end for phone's tests: an in-process sipgo UA
// on loopback whose behaviour is picked by the number dialled. check.sh needs
// no docker, so sipp is for the end-to-end run only.
package farend

import (
	"bytes"
	"context"
	"math"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	"github.com/icholy/digest"
	pionrtp "github.com/pion/rtp"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/rtp"
)

const (
	AnswerThenBye = "+380000000001"
	Busy          = "+380000000002"
	RingForever   = "+380000000003"
	Decline       = "+380000000004"
	Auth          = "+380000000005"
	AnswerAndHold = "+380000000006"
	NotFound      = "+380000000007"

	// EarlyMediaThenAnswer is a far end that plays before it answers (CONTRACT
	// §2.3, revision 6): 183 with SDP (PCMA), EarlyTone for EarlyToneFrames
	// from the early media port, then 200 OK whose SDP moves the media to
	// another port and to PCMU, AnswerTone for AnswerToneFrames from there,
	// then a BYE carrying ByeReason.
	EarlyMediaThenAnswer = "+380000000008"
	// RingThenAnswer rings (180, no SDP) for RingThenAnswerHold, then answers
	// and holds until phone hangs up.
	RingThenAnswer = "+380000000009"
	// RingThenEarlyMedia rings (180, no SDP), then sends 183 with SDP and
	// rings until cancelled.
	RingThenEarlyMedia = "+380000000010"
	// EarlyMediaRefreshed sends 183 with SDP Refreshes times, RefreshEvery
	// apart, as a carrier refreshing it through a long announcement does
	// (UNIT-175), then answers, sends AnswerTone for RefreshedToneFrames and
	// holds until phone hangs up.
	EarlyMediaRefreshed = "+380000000013"
	// EarlySDPNoMedia sends 183 with SDP and no RTP for SilentEarly — a
	// promise of early media never kept (UNIT-184) — then answers, sends
	// AnswerTone for RefreshedToneFrames and holds until phone hangs up.
	EarlySDPNoMedia = "+380000000014"
	// NotAcceptable rings, then refuses the offer with 488: no codec agreed.
	NotAcceptable = "+380000000015"
	// TryingOnly sends 100 Trying and then nothing at all until cancelled:
	// the trunk took the INVITE, the far end never said a word (UNIT-212).
	TryingOnly = "+380000000016"
	// EarlyMediaThenCodec is EarlyMediaThenAnswer with the media staying where
	// the 183 put it: only the codec changes at the 200, PCMA to PCMU
	// (UNIT-249).
	EarlyMediaThenCodec = "+380000000017"

	User     = "trunkuser"
	Password = "trunkpass"
)

// scripts are the numbers whose script the far end plays.
var scripts = []string{AnswerThenBye, Busy, RingForever, Decline, Auth, AnswerAndHold, NotFound,
	EarlyMediaThenAnswer, RingThenAnswer, RingThenEarlyMedia, AnswerWithDTMF, AnswerInband, EarlyMediaRefreshed,
	EarlySDPNoMedia, NotAcceptable, TryingOnly, EarlyMediaThenCodec}

// scriptUser is the script number (without +) that user ends with, or user
// itself when none.
func scriptUser(user string) string {
	for _, n := range scripts {
		if strings.HasSuffix(user, n[1:]) {
			return n[1:]
		}
	}
	return user
}

// AnswerSDP is what the far end answers with: PCMA on loopback, media at port.
func AnswerSDP(port int) string {
	return "v=0\r\no=- 0 0 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio " +
		strconv.Itoa(port) + " RTP/AVP 8\r\na=rtpmap:8 PCMA/8000\r\n"
}

// DefaultAnswerMediaPort is where the far end puts phone's media unless a test
// listening for it names a port of its own. phone sends silence there on every
// answered call, so a test reading media must not share it with tests in other
// packages running at the same time.
const DefaultAnswerMediaPort = 40000

// The early-media far end's script, for tests to hold it to.
const (
	EarlyTone          = 425.0 // Hz: European ringback, the classic fake one
	AnswerTone         = 1000.0
	EarlyToneFrames    = 50 // 20 ms each: one second
	AnswerToneFrames   = 50
	EarlyToneDelay     = 200 * time.Millisecond // after 183, before the tone: time for a driver to listen
	ByeReason          = `Q.850;cause=16;text="Normal call clearing"`
	BusyReason         = `Q.850;cause=17;text="User busy"`
	RingThenAnswerHold = 700 * time.Millisecond

	Refreshes           = 20
	RefreshEvery        = 50 * time.Millisecond
	RefreshedToneFrames = 10
	SilentEarly         = 300 * time.Millisecond
)

// AnswerPayloadType is the G.711 the far end answers with and sends in SendRTP.
const AnswerPayloadType = uint8(8) // PCMA

// InviteSeen is the source address of an INVITE as it arrived and the ports
// its Via and Contact name.
type InviteSeen struct {
	Source      string
	User        string // the Request-URI's user part, as the trunk would route it
	Host        string // the Request-URI's host: where phone meant the call to go
	Port        int    // the Request-URI's port, 0 when it names none
	From        string // the From header's user: the caller ID phone sent
	CallID      string // the INVITE's Call-ID
	ViaPort     int
	ContactPort int
}

type FarEnd struct {
	Addr      string
	Invites   atomic.Int32
	Cancelled atomic.Bool
	AuthOK    atomic.Bool
	GotBye    chan struct{}
	// Media is the media address of the last offer seen: where the far end's
	// half of the call's audio (SendRTP) goes.
	Media atomic.Pointer[net.UDPAddr]
	// LastInvite is what the last INVITE said about where it came from.
	LastInvite atomic.Pointer[InviteSeen]
	// AnswerMediaPort is the media port the far end answers with; 0 is
	// DefaultAnswerMediaPort.
	AnswerMediaPort atomic.Int32
	// DTMF is what AnswerWithDTMF and AnswerInband heard pressed.
	DTMF *DTMFLog
}

func (fe *FarEnd) answerSDP() []byte {
	port := int(fe.AnswerMediaPort.Load())
	if port == 0 {
		port = DefaultAnswerMediaPort
	}
	return []byte(AnswerSDP(port))
}

// ListenUDP opens a loopback UDP socket on a free port.
func ListenUDP(t *testing.T) (net.PacketConn, int) {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	return conn, conn.LocalAddr().(*net.UDPAddr).Port
}

// Start runs a far end; the number dialled picks its script.
func Start(t *testing.T) *FarEnd {
	t.Helper()
	return StartAt(t, "127.0.0.1:0")
}

// StartAt runs a far end on a loopback address of its own, e.g.
// 127.0.0.2 on another far end's port: a second switch on the same port.
func StartAt(t *testing.T, addr string) *FarEnd {
	t.Helper()
	conn, err := net.ListenPacket("udp", addr)
	require.NoError(t, err)
	port := conn.LocalAddr().(*net.UDPAddr).Port
	host := conn.LocalAddr().(*net.UDPAddr).IP.String()
	fe := &FarEnd{Addr: conn.LocalAddr().String(), GotBye: make(chan struct{}, 1), DTMF: &DTMFLog{}}

	ua, err := sipgo.NewUA(sipgo.WithUserAgent("far-end"))
	require.NoError(t, err)
	srv, err := sipgo.NewServer(ua)
	require.NoError(t, err)
	cli, err := sipgo.NewClient(ua, sipgo.WithClientHostname(host), sipgo.WithClientPort(port))
	require.NoError(t, err)
	dsc := sipgo.NewDialogServerCache(cli, sip.ContactHeader{Address: sip.Uri{Scheme: "sip", Host: host, Port: port}})
	chal := &digest.Challenge{Realm: "trunk", Nonce: "4b1d", Algorithm: "MD5"}

	srv.OnAck(func(req *sip.Request, tx sip.ServerTransaction) { _ = dsc.ReadAck(req, tx) })
	srv.OnBye(func(req *sip.Request, tx sip.ServerTransaction) {
		_ = dsc.ReadBye(req, tx)
		fe.GotBye <- struct{}{}
	})
	srv.OnInvite(func(req *sip.Request, tx sip.ServerTransaction) {
		fe.Invites.Add(1)
		seen := &InviteSeen{Source: req.Source(), User: req.Recipient.User, Host: req.Recipient.Host, Port: req.Recipient.Port}
		if f := req.From(); f != nil {
			seen.From = f.Address.User
		}
		if cid := req.CallID(); cid != nil {
			seen.CallID = cid.Value()
		}
		// A route prefix may stand in front of the number: the script is the
		// number the user part ends with.
		user := scriptUser(req.Recipient.User)
		if v := req.Via(); v != nil {
			seen.ViaPort = v.Port
		}
		if c := req.Contact(); c != nil {
			seen.ContactPort = c.Address.Port
		}
		fe.LastInvite.Store(seen)
		tx.OnCancel(func(*sip.Request) { fe.Cancelled.Store(true) })

		// The real trunk refuses an unlabelled body the same way.
		if ct := req.ContentType(); ct == nil || ct.Value() != "application/sdp" {
			_ = tx.Respond(sip.NewResponseFromRequest(req, sip.StatusUnsupportedMediaType, "Unsupported Media Type", nil))
			return
		}

		if user == Auth[1:] {
			h := req.GetHeader("Proxy-Authorization")
			if h == nil {
				res := sip.NewResponseFromRequest(req, sip.StatusProxyAuthRequired, "Proxy Authentication Required", nil)
				res.AppendHeader(sip.NewHeader("Proxy-Authenticate", chal.String()))
				_ = tx.Respond(res)
				return
			}
			creds, err := digest.ParseCredentials(h.Value())
			want, err2 := digest.Digest(chal, digest.Options{Method: "INVITE", URI: req.Recipient.Addr(), Username: User, Password: Password})
			if err != nil || err2 != nil || creds.Response != want.Response {
				_ = tx.Respond(sip.NewResponseFromRequest(req, sip.StatusForbidden, "Forbidden", nil))
				return
			}
			fe.AuthOK.Store(true)
		}

		if "+"+user == TryingOnly {
			_ = tx.Respond(sip.NewResponseFromRequest(req, sip.StatusTrying, "Trying", nil))
			<-tx.Done()
			return
		}

		dlg, err := dsc.ReadInvite(req, tx)
		if err != nil {
			return
		}
		defer dlg.Close() //nolint:errcheck
		// A trunk sends the call's audio to the address in our offer; record
		// it so SendRTP can aim the far end's RTP there.
		if port := offerPort(req.Body()); port > 0 {
			fe.Media.Store(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
		}
		if "+"+user == EarlyMediaThenAnswer || "+"+user == EarlyMediaThenCodec {
			fe.earlyMediaThenAnswer(t, dlg, tx, "+"+user == EarlyMediaThenAnswer)
			return
		}
		_ = dlg.Respond(sip.StatusRinging, "Ringing", nil)

		// A real far end rings for a while; a final response hard on the heels
		// of 180 can overtake WaitAnswer starting to read, and ringing is not
		// guaranteed by the contract anyway.
		time.Sleep(50 * time.Millisecond)

		switch "+" + user {
		case Busy:
			_ = dlg.Respond(sip.StatusBusyHere, "Busy Here", nil, sip.NewHeader("Reason", BusyReason))
		case Decline:
			_ = dlg.Respond(sip.StatusGlobalDecline, "Decline", nil)
		case NotFound:
			_ = dlg.Respond(sip.StatusNotFound, "Not Found", nil)
		case NotAcceptable:
			_ = dlg.Respond(sip.StatusNotAcceptableHere, "Not Acceptable Here", nil)
		case RingForever:
			<-tx.Done()
		case AnswerThenBye, Auth:
			_ = dlg.RespondSDP(fe.answerSDP())
			time.Sleep(150 * time.Millisecond)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = dlg.Bye(ctx)
			cancel()
		case AnswerAndHold:
			_ = dlg.RespondSDP(fe.answerSDP())
			<-dlg.Context().Done()
		case RingThenAnswer:
			select {
			case <-time.After(RingThenAnswerHold):
			case <-tx.Done():
				return
			}
			_ = dlg.RespondSDP(fe.answerSDP())
			<-dlg.Context().Done()
		case AnswerWithDTMF:
			fe.DTMF.mu.Lock()
			fe.DTMF.EventPT = DTMFPayloadType
			fe.DTMF.mu.Unlock()
			fe.answerAndLog(t, dlg, true)
		case AnswerInband:
			fe.answerAndLog(t, dlg, false)
		case EarlyMediaRefreshed:
			fe.earlyMediaRefreshed(t, dlg, tx)
		case EarlySDPNoMedia:
			fe.earlySDPNoMedia(t, dlg, tx)
		case RingThenEarlyMedia:
			early, port := ListenUDP(t)
			defer early.Close() //nolint:errcheck
			_ = dlg.Respond(sip.StatusSessionInProgress, "Session Progress", []byte(AnswerSDP(port)),
				sip.NewHeader("Content-Type", "application/sdp"))
			<-tx.Done()
		}
	})

	go srv.ServeUDP(conn) //nolint:errcheck
	t.Cleanup(func() { _ = ua.Close(); _ = conn.Close() })
	return fe
}

// Silent is a far end that sends nothing back, not even 100 Trying: a
// trunk that is down, or a host that drops SIP. A sipgo UA would not do
// (its INVITE transaction sends 100 on its own), so it is a bare socket that
// reads and counts the INVITEs that reach it, retransmissions included.
type Silent struct {
	Addr    string
	Invites atomic.Int32
}

// StartSilent starts a Silent far end on loopback.
func StartSilent(t *testing.T) *Silent {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	s := &Silent{Addr: conn.LocalAddr().String()}
	go func() {
		buf := make([]byte, 65535)
		for {
			n, _, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			if bytes.HasPrefix(buf[:n], []byte("INVITE ")) {
				s.Invites.Add(1)
			}
		}
	}()
	t.Cleanup(func() { _ = conn.Close() })
	return s
}

// earlyMediaThenAnswer is the EarlyMediaThenAnswer script; without moves, the
// EarlyMediaThenCodec one.
func (fe *FarEnd) earlyMediaThenAnswer(t *testing.T, dlg *sipgo.DialogServerSession, tx sip.ServerTransaction, moves bool) {
	dst := fe.Media.Load()
	if dst == nil {
		return
	}
	early, earlyPort := ListenUDP(t)
	defer early.Close() //nolint:errcheck
	answer, answerPort := early, earlyPort
	if moves {
		answer, answerPort = ListenUDP(t)
		defer answer.Close() //nolint:errcheck
	}

	_ = dlg.Respond(sip.StatusSessionInProgress, "Session Progress", []byte(AnswerSDP(earlyPort)),
		sip.NewHeader("Content-Type", "application/sdp"))
	select {
	case <-time.After(EarlyToneDelay):
	case <-tx.Done():
		return
	}
	seq := sendTone(early, dst, rtp.PayloadTypePCMA, EarlyTone, EarlyToneFrames, 0)

	pcmu := "v=0\r\no=- 0 0 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio " +
		strconv.Itoa(answerPort) + " RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n"
	if err := dlg.RespondSDP([]byte(pcmu)); err != nil {
		return
	}
	sendTone(answer, dst, rtp.PayloadTypePCMU, AnswerTone, AnswerToneFrames, seq)

	bye := sip.NewRequest(sip.BYE, dlg.InviteRequest.Contact().Address)
	bye.AppendHeader(sip.NewHeader("Reason", ByeReason))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = dlg.WriteBye(ctx, bye)
}

// earlyMediaRefreshed is the EarlyMediaRefreshed script.
func (fe *FarEnd) earlyMediaRefreshed(t *testing.T, dlg *sipgo.DialogServerSession, tx sip.ServerTransaction) {
	dst := fe.Media.Load()
	if dst == nil {
		return
	}
	media, port := ListenUDP(t)
	defer media.Close() //nolint:errcheck
	for i := 0; i < Refreshes; i++ {
		_ = dlg.Respond(sip.StatusSessionInProgress, "Session Progress", []byte(AnswerSDP(port)),
			sip.NewHeader("Content-Type", "application/sdp"))
		select {
		case <-time.After(RefreshEvery):
		case <-tx.Done():
			return
		}
	}
	if err := dlg.RespondSDP([]byte(AnswerSDP(port))); err != nil {
		return
	}
	sendTone(media, dst, rtp.PayloadTypePCMA, AnswerTone, RefreshedToneFrames, 0)
	<-dlg.Context().Done()
}

// earlySDPNoMedia is the EarlySDPNoMedia script.
func (fe *FarEnd) earlySDPNoMedia(t *testing.T, dlg *sipgo.DialogServerSession, tx sip.ServerTransaction) {
	dst := fe.Media.Load()
	if dst == nil {
		return
	}
	media, port := ListenUDP(t)
	defer media.Close() //nolint:errcheck
	_ = dlg.Respond(sip.StatusSessionInProgress, "Session Progress", []byte(AnswerSDP(port)),
		sip.NewHeader("Content-Type", "application/sdp"))
	select {
	case <-time.After(SilentEarly):
	case <-tx.Done():
		return
	}
	if err := dlg.RespondSDP([]byte(AnswerSDP(port))); err != nil {
		return
	}
	sendTone(media, dst, rtp.PayloadTypePCMA, AnswerTone, RefreshedToneFrames, 0)
	<-dlg.Context().Done()
}

// sendTone sends frames 20 ms packets of a sine at freq, paced in real time,
// from conn to dst in the given G.711; seq is the first sequence number, and
// the next one is returned.
func sendTone(conn net.PacketConn, dst *net.UDPAddr, pt rtp.PayloadType, freq float64, frames int, seq uint16) uint16 {
	const samples = rtp.SamplesPerFrame
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for i := 0; i < frames; i++ {
		pcm := make([]int16, samples)
		for j := range pcm {
			n := float64(i*samples + j)
			pcm[j] = int16(8000 * math.Sin(2*math.Pi*freq*n/8000))
		}
		pkt := pionrtp.Packet{
			Header: pionrtp.Header{
				Version: 2, PayloadType: uint8(pt),
				SequenceNumber: seq, Timestamp: uint32(seq) * samples, SSRC: 0xEA21E,
			},
			Payload: pt.EncodePCM(pcm),
		}
		if buf, err := pkt.Marshal(); err == nil {
			_, _ = conn.WriteTo(buf, dst)
		}
		seq++
		<-tick.C
	}
	return seq
}

// SendRTP sends n 20 ms G.711 packets with the given payload toward the media
// address of the last offer — the far end's half of the call's audio, as a
// trunk would send it, in the payload type the far end answers with.
func (fe *FarEnd) SendRTP(t *testing.T, n int, payload []byte) {
	t.Helper()
	fe.SendRTPFrom(t, 0, 0, n, payload)
}

// SendRTPFrom is SendRTP with the first packet's sequence number and
// timestamp given, each next one +1 and +160: a stream that goes on after a
// silence the far end sent nothing in.
func (fe *FarEnd) SendRTPFrom(t *testing.T, seq uint16, ts uint32, n int, payload []byte) {
	t.Helper()
	fe.SendRTPType(t, AnswerPayloadType, seq, ts, n, payload)
}

// SendRTPType is SendRTPFrom in the payload type given, whatever the far end
// answered with.
func (fe *FarEnd) SendRTPType(t *testing.T, pt uint8, seq uint16, ts uint32, n int, payload []byte) {
	t.Helper()
	dst := fe.Media.Load()
	require.NotNil(t, dst, "the far end must have seen an offer before it can send media")
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	for i := 0; i < n; i++ {
		pkt := pionrtp.Packet{
			Header: pionrtp.Header{
				Version: 2, PayloadType: pt,
				SequenceNumber: seq + uint16(i), Timestamp: ts + uint32(i)*160, SSRC: 0xF00D5EED,
			},
			Payload: payload,
		}
		buf, err := pkt.Marshal()
		require.NoError(t, err)
		_, err = conn.WriteToUDP(buf, dst)
		require.NoError(t, err)
	}
}

// offerPort is the port of the m=audio line of an SDP body, 0 if it has none.
func offerPort(body []byte) int {
	for _, line := range bytes.Split(body, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if !bytes.HasPrefix(line, []byte("m=audio ")) {
			continue
		}
		f := bytes.Fields(line)
		if len(f) < 2 {
			return 0
		}
		p, err := strconv.Atoi(string(f[1]))
		if err != nil {
			return 0
		}
		return p
	}
	return 0
}
