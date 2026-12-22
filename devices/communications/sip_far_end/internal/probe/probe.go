// Package probe calls a far end as a record's caller did — it cancels and
// hangs up when the caller did — and notes when each answer came and how
// much audio arrived, to hold the replay to the record.
package probe

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/record"
	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/sip"
)

// Observed is what the probe saw of the far end, ms since its INVITE.
type Observed struct {
	Provisional  []Seen `json:"provisional"`
	Final        *Seen  `json:"final,omitempty"`
	FarByeMs     *int64 `json:"far_bye_ms,omitempty"`
	AudioMs      *int64 `json:"audio_ms,omitempty"`
	AudioPackets int    `json:"audio_packets"`
	// AudioFrom is where the audio came from; SDPMedia where the far end's
	// SDP said it would be (symmetric RTP when they are the same).
	AudioFrom string `json:"audio_from,omitempty"`
	SDPMedia  string `json:"sdp_media,omitempty"`
	payloads  map[string]int
}

// Seen is one response.
type Seen struct {
	Status  int      `json:"status"`
	AtMs    int64    `json:"at_ms"`
	Formats []string `json:"formats,omitempty"` // its SDP's payload types; none without SDP
}

func token() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Call places one call to the far end at to and replays the record's caller.
func Call(to string, rec *record.Record) (*Observed, error) {
	raddr, err := net.ResolveUDPAddr("udp", to)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	local := conn.LocalAddr().(*net.UDPAddr)
	media, err := net.ListenUDP("udp", &net.UDPAddr{IP: local.IP})
	if err != nil {
		return nil, err
	}
	defer func() { _ = media.Close() }()
	mport := media.LocalAddr().(*net.UDPAddr).Port

	obs := &Observed{payloads: map[string]int{}}
	var mu sync.Mutex
	start := time.Now()
	since := func() int64 { return time.Since(start).Milliseconds() }

	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := media.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if n < 12 || buf[0]>>6 != 2 {
				continue
			}
			mu.Lock()
			if obs.AudioMs == nil {
				v := since()
				obs.AudioMs = &v
				obs.AudioFrom = from.String()
			}
			obs.AudioPackets++
			obs.payloads[string(rtpPayload(buf[:n]))]++
			mu.Unlock()
		}
	}()

	host := local.IP.String()
	callID := token() + "@" + host
	fromTag, branch := token(), "z9hG4bK"+token()
	target := "sip:15550199@" + raddr.String()
	from := fmt.Sprintf("<sip:15550100@%s>;tag=%s", host, fromTag)
	toHdr := "<" + target + ">"
	body := fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 %s\r\ns=-\r\nc=IN IP4 %s\r\nt=0 0\r\nm=audio %d RTP/AVP 8 0 18 101\r\na=rtpmap:8 PCMA/8000\r\na=rtpmap:0 PCMU/8000\r\na=rtpmap:18 G729/8000\r\na=rtpmap:101 telephone-event/8000\r\na=fmtp:101 0-15\r\na=sendrecv\r\n", host, host, mport)
	via := fmt.Sprintf("SIP/2.0/UDP %s;branch=%s;rport", local, branch)
	invite := fmt.Sprintf("INVITE %s SIP/2.0\r\nVia: %s\r\nFrom: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: 1 INVITE\r\nContact: <sip:15550100@%s>\r\nMax-Forwards: 70\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s",
		target, via, from, toHdr, callID, local, len(body), body)
	send := func(s string) error { _, err := conn.Write([]byte(s)); return err }
	if err := send(invite); err != nil {
		return nil, err
	}

	var farTo string // the To with the far end's tag
	var cancelAt, byeAt time.Time
	if rec.CancelMs != nil {
		cancelAt = start.Add(time.Duration(*rec.CancelMs) * time.Millisecond)
	}
	if rec.HangupBy == record.ByCaller && rec.HangupMs != nil {
		byeAt = start.Add(time.Duration(*rec.HangupMs) * time.Millisecond)
	}
	lastRecorded := int64(0)
	for _, v := range []*int64{rec.CancelMs, rec.HangupMs} {
		if v != nil && *v > lastRecorded {
			lastRecorded = *v
		}
	}
	if rec.Final != nil && rec.Final.AtMs > lastRecorded {
		lastRecorded = rec.Final.AtMs
	}
	giveUp := start.Add(time.Duration(lastRecorded)*time.Millisecond + 15*time.Second)

	anyResponse, cancelled, byeSent, done := false, false, false, false
	var doneAt time.Time
	retrans := 500 * time.Millisecond
	nextRetrans := start.Add(retrans)
	buf := make([]byte, 65535)
	for {
		now := time.Now()
		if done && now.After(doneAt) {
			break
		}
		if now.After(giveUp) {
			return obs, fmt.Errorf("the far end left the call unfinished after %d ms", since())
		}
		if !anyResponse && now.After(nextRetrans) {
			_ = send(invite)
			retrans *= 2
			nextRetrans = now.Add(retrans)
		}
		if !cancelAt.IsZero() && !cancelled && now.After(cancelAt) && obs.Final == nil {
			cancelled = true
			_ = send(fmt.Sprintf("CANCEL %s SIP/2.0\r\nVia: %s\r\nFrom: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: 1 CANCEL\r\nMax-Forwards: 70\r\nContent-Length: 0\r\n\r\n",
				target, via, from, toHdr, callID))
		}
		if !byeAt.IsZero() && !byeSent && now.After(byeAt) && farTo != "" && obs.FarByeMs == nil {
			byeSent = true
			_ = send(fmt.Sprintf("BYE %s SIP/2.0\r\nVia: SIP/2.0/UDP %s;branch=z9hG4bK%s;rport\r\nFrom: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: 2 BYE\r\nMax-Forwards: 70\r\nContent-Length: 0\r\n\r\n",
				target, local, token(), from, farTo, callID))
		}
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Millisecond))
		n, err := conn.Read(buf)
		if err != nil {
			continue
		}
		at := since()
		m, ok := sip.Parse(buf[:n])
		if !ok {
			continue
		}
		cseq, method := m.CSeq()
		switch {
		case m.Status > 0 && method == "INVITE":
			anyResponse = true
			if m.Status == 100 {
				continue
			}
			formats := noteSDP(obs, &mu, m)
			if m.Status < 200 {
				if obs.Final == nil {
					mu.Lock()
					obs.Provisional = append(obs.Provisional, Seen{m.Status, at, formats})
					mu.Unlock()
				}
				continue
			}
			if obs.Final == nil {
				obs.Final = &Seen{m.Status, at, formats}
				farTo = m.Header("to")
			}
			ackBranch := branch
			if m.Status < 300 {
				ackBranch = "z9hG4bK" + token()
			}
			_ = send(fmt.Sprintf("ACK %s SIP/2.0\r\nVia: SIP/2.0/UDP %s;branch=%s;rport\r\nFrom: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %d ACK\r\nMax-Forwards: 70\r\nContent-Length: 0\r\n\r\n",
				target, local, ackBranch, from, m.Header("to"), callID, cseq))
			if m.Status >= 300 && !done {
				done, doneAt = true, time.Now().Add(300*time.Millisecond)
			}
		case m.Status > 0 && method == "BYE":
			if !done {
				done, doneAt = true, time.Now().Add(300*time.Millisecond)
			}
		case m.Method == "BYE":
			if obs.FarByeMs == nil {
				obs.FarByeMs = &at
			}
			_ = send(fmt.Sprintf("SIP/2.0 200 OK\r\nVia: %s\r\nFrom: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %s\r\nContent-Length: 0\r\n\r\n",
				m.Header("via"), m.Header("from"), m.Header("to"), m.Header("call-id"), m.Header("cseq")))
			if !done {
				done, doneAt = true, time.Now().Add(300*time.Millisecond)
			}
		}
	}
	mu.Lock()
	defer mu.Unlock()
	cp := *obs
	return &cp, nil
}

// noteSDP is the payload types of m's SDP, its first address noted.
func noteSDP(obs *Observed, mu *sync.Mutex, m sip.Message) []string {
	if !m.HasSDP() {
		return nil
	}
	d, ok := sip.ParseSDP(m.Body)
	if !ok {
		return nil
	}
	if d.Addr.IsValid() {
		mu.Lock()
		if obs.SDPMedia == "" {
			obs.SDPMedia = d.Addr.String()
		}
		mu.Unlock()
	}
	return d.Formats
}

// rtpPayload is an RTP packet past its header, CSRCs and extension.
func rtpPayload(p []byte) []byte {
	if len(p) < 12 {
		return nil
	}
	n := 12 + 4*int(p[0]&0x0f)
	if p[0]&0x10 != 0 && len(p) >= n+4 {
		n += 4 + 4*int(binary.BigEndian.Uint16(p[n+2:n+4]))
	}
	if n > len(p) {
		return nil
	}
	return p[n:]
}

// Comparison holds a replay to its record.
type Comparison struct {
	OK       bool     `json:"ok"`
	Record   []string `json:"record"`
	Replay   []string `json:"replay"`
	Problems []string `json:"problems,omitempty"`
	// AudioMatched is how many replayed audio packets carry a recorded
	// packet's payload byte for byte.
	AudioMatched int  `json:"audio_matched"`
	Symmetric    bool `json:"symmetric_rtp"`
	// MaxDeltaMs is the largest gap between a recorded and a replayed time.
	MaxDeltaMs int64 `json:"max_delta_ms"`
}

// Compare holds what the probe saw to the record: the same responses in the
// same order, each within tol and with the codecs its SDP had, the far end's hangup within tol, the audio's
// start within tol and at least minAudio of its packets.
func Compare(rec *record.Record, obs *Observed, tol time.Duration, minAudio float64) Comparison {
	var c Comparison
	tolMs := tol.Milliseconds()
	check := func(what string, want, got int64) {
		d := got - want
		if d < 0 {
			d = -d
		}
		if d > c.MaxDeltaMs {
			c.MaxDeltaMs = d
		}
		if d > tolMs {
			c.Problems = append(c.Problems, fmt.Sprintf("%s at %d ms, recorded at %d ms", what, got, want))
		}
	}
	codecs := func(what string, want *record.Media, got []string) {
		if want != nil && !slices.Equal(got, want.Formats) {
			c.Problems = append(c.Problems, fmt.Sprintf("%s offers %v, recorded %v", what, got, want.Formats))
		}
	}
	for _, p := range rec.Provisional {
		c.Record = append(c.Record, fmt.Sprintf("%d@%d", p.Status, p.AtMs))
	}
	for _, p := range obs.Provisional {
		c.Replay = append(c.Replay, fmt.Sprintf("%d@%d", p.Status, p.AtMs))
	}
	if len(rec.Provisional) != len(obs.Provisional) {
		c.Problems = append(c.Problems, fmt.Sprintf("%d provisional responses, recorded %d", len(obs.Provisional), len(rec.Provisional)))
	} else {
		for i, p := range rec.Provisional {
			if obs.Provisional[i].Status != p.Status {
				c.Problems = append(c.Problems, fmt.Sprintf("provisional %d is %d, recorded %d", i, obs.Provisional[i].Status, p.Status))
			}
			check(fmt.Sprintf("%d", p.Status), p.AtMs, obs.Provisional[i].AtMs)
			codecs(fmt.Sprintf("%d", p.Status), p.Media, obs.Provisional[i].Formats)
		}
	}
	wantFinal, wantAt := 0, int64(0)
	switch {
	case rec.Final != nil:
		wantFinal, wantAt = rec.Final.Status, rec.Final.AtMs
	case rec.CancelMs != nil:
		wantFinal, wantAt = 487, *rec.CancelMs
	}
	if rec.Final != nil {
		c.Record = append(c.Record, fmt.Sprintf("%d@%d", rec.Final.Status, rec.Final.AtMs))
	} else if rec.CancelMs != nil {
		c.Record = append(c.Record, fmt.Sprintf("CANCEL@%d", *rec.CancelMs))
	}
	if obs.Final != nil {
		c.Replay = append(c.Replay, fmt.Sprintf("%d@%d", obs.Final.Status, obs.Final.AtMs))
	}
	switch {
	case wantFinal == 0:
	case obs.Final == nil:
		c.Problems = append(c.Problems, fmt.Sprintf("no final response, recorded %d", wantFinal))
	case obs.Final.Status != wantFinal:
		c.Problems = append(c.Problems, fmt.Sprintf("final %d, recorded %d", obs.Final.Status, wantFinal))
	default:
		check(fmt.Sprintf("final %d", wantFinal), wantAt, obs.Final.AtMs)
		if rec.Answered() {
			codecs("the answer", rec.Media, obs.Final.Formats)
		}
	}
	end := wantAt
	if rec.Answered() && rec.HangupMs != nil {
		end = *rec.HangupMs
		c.Record = append(c.Record, fmt.Sprintf("BYE(%s)@%d", rec.HangupBy, *rec.HangupMs))
	}
	if obs.FarByeMs != nil {
		c.Replay = append(c.Replay, fmt.Sprintf("BYE(far_end)@%d", *obs.FarByeMs))
	}
	if rec.HangupBy == record.ByFarEnd && rec.HangupMs != nil {
		if obs.FarByeMs == nil {
			c.Problems = append(c.Problems, "the far end did not hang up")
		} else {
			check("the far end's BYE", *rec.HangupMs, *obs.FarByeMs)
		}
	}
	// the audio the record holds up to the call's end
	want := 0
	for _, p := range rec.Audio {
		if end == 0 || p.At.Milliseconds() <= end {
			want++
		}
	}
	if rec.AudioMs != nil && want > 0 {
		c.Record = append(c.Record, fmt.Sprintf("audio@%d×%d", *rec.AudioMs, want))
	}
	if obs.AudioMs != nil {
		c.Replay = append(c.Replay, fmt.Sprintf("audio@%d×%d", *obs.AudioMs, obs.AudioPackets))
	}
	if want > 0 {
		if obs.AudioMs == nil {
			c.Problems = append(c.Problems, "no audio arrived")
		} else {
			check("the audio", *rec.AudioMs, *obs.AudioMs)
			left := map[string]int{}
			for k, v := range obs.payloads {
				left[k] = v
			}
			for _, p := range rec.Audio {
				if k := string(rtpPayload(p.Payload)); left[k] > 0 {
					left[k]--
					c.AudioMatched++
				}
			}
			if float64(c.AudioMatched) < minAudio*float64(want) {
				c.Problems = append(c.Problems, fmt.Sprintf("%d audio packets carry the recorded audio (%d arrived), recorded %d", c.AudioMatched, obs.AudioPackets, want))
			}
		}
	}
	c.Symmetric = obs.AudioFrom != "" && obs.AudioFrom == obs.SDPMedia
	c.OK = len(c.Problems) == 0
	return c
}
