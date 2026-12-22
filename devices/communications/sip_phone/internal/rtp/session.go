// Package rtp is plain RTP/G.711 media for one call: one UDP socket per call,
// PCMU or PCMA as agreed in SDP, symmetric (latches onto where packets come
// from).
package rtp

import (
	"context"
	"fmt"
	"log"
	"math/rand"
	"net"
	"sync"
	"sync/atomic"
	"time"

	pionrtp "github.com/pion/rtp"
)

const (
	sampleRate8kHz = 8000
	frameMs        = 20
	// SamplesPerFrame is the number of 8kHz samples in one 20ms RTP packet
	// (160 bytes for either G.711 flavour, one byte per sample).
	SamplesPerFrame = sampleRate8kHz * frameMs / 1000
)

// Session owns one UDP socket for one call's RTP media.
type Session struct {
	conn *net.UDPConn
	// payloadType is the codec agreed in the SDP answer; outbound packets are
	// stamped with it. Inbound ones say their own: either G.711 is audio
	// (ReadLoop), whichever the answer named.
	// Atomic: early media (a 183 with SDP) starts ReadLoop before the 200 OK
	// may change the codec.
	payloadType atomic.Uint32
	// remoteAddr is where we send RTP. Seeded from the SDP offer, then latched
	// to the actual packet source on first inbound RTP (symmetric RTP, RFC 4961)
	// — switches/SBCs commonly send from a different port than they advertise.
	// Read in WritePayload (audioOut goroutine), written in ReadLoop (audioIn
	// goroutine), so it's an atomic pointer.
	remoteAddr   atomic.Pointer[net.UDPAddr]
	earlyAddr    atomic.Pointer[net.UDPAddr] // the SDP address of the last early-media provisional, if any
	latched      atomic.Bool
	lastInbound  atomic.Int64 // UnixNano of the last inbound RTP packet, or the answer time
	sentFirst    atomic.Bool
	unexpectedPT atomic.Bool // log unknown inbound payload types once, not per packet
	otherG711    atomic.Bool // log a far end sending the G.711 not agreed once
	ssrc         uint32
	writeMu      sync.Mutex // seq and timestamp: audio_in, the silence fill and a press all write
	seq          uint16
	timestamp    uint32
	// dtmf is the telephone-event payload type agreed in the SDP, 0 for none
	// (a press is then in-band). pressing holds audio back while a digit is
	// on the line: one source on the stream at a time.
	dtmf     atomic.Uint32
	pressing atomic.Bool
	// What the far end really sent (§3, far_media): its first RTP packet's
	// arrival, and how many came before the answer. Every packet counts,
	// whatever its payload type, whether or not anyone listens.
	firstRTP     atomic.Int64 // UnixNano, 0 = none yet
	earlyPackets atomic.Int64
	answered     atomic.Bool
}

// FarMedia is what the far end sent: when its first RTP packet arrived (zero
// when none did) and how many arrived before the answer — before the end, for
// a call never answered.
func (s *Session) FarMedia() (first time.Time, early int64) {
	if n := s.firstRTP.Load(); n != 0 {
		first = time.Unix(0, n)
	}
	return first, s.earlyPackets.Load()
}

// SetDTMF records the telephone-event payload type the SDP agreed, 0 for none.
func (s *Session) SetDTMF(pt PayloadType) { s.dtmf.Store(uint32(pt)) }

// DTMF is the telephone-event payload type agreed, 0 for none.
func (s *Session) DTMF() PayloadType { return PayloadType(s.dtmf.Load()) }

// NewSession opens a UDP socket targeting remoteAddr (parsed from the inbound
// SDP offer's c=/m=audio lines). When portMin/portMax define a range it binds
// the first free port in it — required behind Docker so the port can be
// published and the far switch's RTP actually reaches us. portMin<=0 falls back
// to an OS-assigned ephemeral port (local dev, no NAT in the way).
func NewSession(remoteAddr *net.UDPAddr, portMin, portMax int, payloadType PayloadType) (*Session, error) {
	conn, err := listenInRange(portMin, portMax)
	if err != nil {
		return nil, fmt.Errorf("rtp: failed to open UDP socket: %w", err)
	}
	s := &Session{
		conn: conn,
		ssrc: rand.Uint32(), //nolint:gosec
	}
	s.payloadType.Store(uint32(payloadType))
	s.remoteAddr.Store(remoteAddr)
	log.Printf("[rtp] session up: local=:%d  sdp-remote=%v  codec=%s", s.LocalPort(), remoteAddr, payloadType.Name())
	return s, nil
}

// PayloadType returns the codec agreed for this call.
func (s *Session) PayloadType() PayloadType { return PayloadType(s.payloadType.Load()) }

// EarlyMedia sets the codec and the remote address from the SDP of a
// provisional response (180/183 with SDP, CONTRACT §2.3): media comes up
// before the answer, so ReadLoop may start. A later provisional with SDP calls
// it again and moves the stream. It does not start the inbound-media clock:
// that is the answer's.
func (s *Session) EarlyMedia(addr *net.UDPAddr, pt PayloadType) {
	s.payloadType.Store(uint32(pt))
	if addr == nil || addr.IP == nil {
		return
	}
	if prev := s.earlyAddr.Swap(addr); prev != nil && prev.String() == addr.String() {
		return
	}
	s.remoteAddr.Store(addr)
	s.latched.Store(false)
}

// Answered sets the codec and the remote address from the SDP answer. As the
// caller, phone opens the socket before it knows either: the port goes into
// the offer. Call it before anything writes media; reading may have begun
// with the INVITE, the far end's packets before it counted as early. It also starts
// the inbound-media clock: from here, LastInbound is how long ago the last
// inbound RTP arrived (now, since none has yet).
//
// After early media (EarlyMedia) the answer's SDP decides again: the same
// address keeps the symmetric-RTP latch already made, a different one is
// followed and the latch armed afresh, as on a re-INVITE.
func (s *Session) Answered(addr *net.UDPAddr, pt PayloadType) {
	s.payloadType.Store(uint32(pt))
	if addr != nil && addr.IP != nil {
		early := s.earlyAddr.Load()
		if early == nil || early.String() != addr.String() {
			s.remoteAddr.Store(addr)
			if early != nil {
				s.latched.Store(false)
				log.Printf("[rtp] the answer moved the remote from %v to %v", early, addr)
			}
		}
	}
	s.lastInbound.Store(time.Now().UnixNano())
	s.answered.Store(true)
}

// Latched reports whether any inbound RTP was ever received. False means the
// far end never sent media — the call never really came up.
func (s *Session) Latched() bool { return s.latched.Load() }

// LastInbound is the last inbound RTP packet's arrival (any payload type),
// or the answer time if none has come yet. The RTP-idle watchdog compares
// against it.
func (s *Session) LastInbound() time.Time {
	n := s.lastInbound.Load()
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

// SetRemote repoints outbound RTP, for when a re-INVITE moves the far end's
// media (an SBC re-anchoring mid-call, typically around hold/transfer). The
// symmetric-RTP latch is armed again so the first packet from the new address
// still wins over what the SDP claimed — see ReadLoop.
func (s *Session) SetRemote(addr *net.UDPAddr) {
	if addr == nil || addr.IP == nil {
		return
	}
	s.remoteAddr.Store(addr)
	s.latched.Store(false)
	log.Printf("[rtp] remote moved to %v (re-INVITE)", addr)
}

// listenInRange binds the first free UDP port in [portMin, portMax]; with an
// empty/invalid range it lets the OS pick any ephemeral port.
func listenInRange(portMin, portMax int) (*net.UDPConn, error) {
	if portMin <= 0 || portMax < portMin {
		return net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	}
	for port := portMin; port <= portMax; port++ {
		conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4zero, Port: port})
		if err == nil {
			return conn, nil
		}
	}
	return nil, fmt.Errorf("no free UDP port in range %d-%d", portMin, portMax)
}

// LocalPort returns the OS-assigned local UDP port, used to build the SDP answer.
func (s *Session) LocalPort() int {
	return s.conn.LocalAddr().(*net.UDPAddr).Port
}

// WritePayload sends one G.711 payload (160 bytes for a 20ms frame) as one
// RTP packet. While a digit is pressed it is dropped: the press owns the
// stream and keeps its timestamp running.
func (s *Session) WritePayload(payload []byte) error {
	if s.pressing.Load() {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.writeLocked(s.PayloadType(), false, s.timestamp, payload)
}

// writeLocked sends one packet with the stream's next sequence number and
// moves the timestamp on by a frame. writeMu is held.
func (s *Session) writeLocked(pt PayloadType, marker bool, ts uint32, payload []byte) error {
	pkt := pionrtp.Packet{
		Header: pionrtp.Header{
			Version:        2,
			Marker:         marker,
			PayloadType:    uint8(pt),
			SequenceNumber: s.seq,
			Timestamp:      ts,
			SSRC:           s.ssrc,
		},
		Payload: payload,
	}
	buf, err := pkt.Marshal()
	if err != nil {
		return fmt.Errorf("rtp: marshal packet: %w", err)
	}
	dst := s.remoteAddr.Load()
	if s.sentFirst.CompareAndSwap(false, true) {
		log.Printf("[rtp] first outbound RTP → %v (local :%d)", dst, s.LocalPort())
	}
	if _, err := s.conn.WriteToUDP(buf, dst); err != nil {
		return fmt.Errorf("rtp: write packet: %w", err)
	}
	s.seq++
	s.timestamp += uint32(SamplesPerFrame)
	return nil
}

// ReadLoop reads RTP packets and forwards each G.711 one, PCMU or PCMA
// whichever was agreed, with the moment it arrived, to onPacket until ctx is cancelled or the socket errors (which
// Close triggers). The packet is only valid during the call.
func (s *Session) ReadLoop(ctx context.Context, onPacket func(pkt *pionrtp.Packet, at time.Time)) {
	buf := make([]byte, 1500)
	for {
		if ctx.Err() != nil {
			return
		}
		n, src, err := s.conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("[rtp] read error: %v", err)
			return
		}
		at := time.Now()
		now := at.UnixNano()
		s.lastInbound.Store(now)
		s.firstRTP.CompareAndSwap(0, now)
		if !s.answered.Load() {
			s.earlyPackets.Add(1)
		}
		// Symmetric RTP: latch outbound onto the address we actually receive
		// from, overriding the SDP offer, on the first inbound packet.
		if s.latched.CompareAndSwap(false, true) {
			sdp := s.remoteAddr.Load()
			log.Printf("[rtp] first inbound RTP from %v (SDP offered %v) — latching replies to %v", src, sdp, src)
			s.remoteAddr.Store(src)
		}
		var pkt pionrtp.Packet
		if err := pkt.Unmarshal(buf[:n]); err != nil {
			log.Printf("[rtp] unmarshal error: %v", err)
			continue
		}
		// Trunks multiplex RFC 2833 DTMF and comfort noise onto the same
		// stream. Feeding those to the G.711 decoder produces noise bursts
		// that trip the VAD, so drop anything that isn't G.711. Either G.711
		// is audio, not only the agreed one: far ends answer with one and
		// send the other (UNIT-249), and an offerer has to be ready for any
		// codec it offered (RFC 3264 §5.1).
		pt := s.PayloadType()
		got := PayloadType(pkt.PayloadType)
		if got != PayloadTypePCMU && got != PayloadTypePCMA {
			if s.unexpectedPT.CompareAndSwap(false, true) {
				log.Printf("[rtp] dropping non-audio payload type %d (call is %s/%d)",
					got, pt.Name(), pt)
			}
			continue
		}
		if got != pt && s.otherG711.CompareAndSwap(false, true) {
			log.Printf("[rtp] the far end sends %s, the call agreed %s: heard all the same", got.Name(), pt.Name())
		}
		onPacket(&pkt, at)
	}
}

// Close shuts down the UDP socket, unblocking ReadLoop.
func (s *Session) Close() error {
	return s.conn.Close()
}
