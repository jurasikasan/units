// Package record reads one leg of a recorded call — the leg between the
// caller's side and the far end — into what the far end did: its responses to
// the INVITE with their times, who hung up and when, the codec it answered
// with, and the audio it sent.
package record

import (
	"errors"
	"fmt"
	"io"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/capture"
	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/sip"
)

// Response is one response of the far end to the INVITE.
type Response struct {
	At     time.Duration `json:"-"`
	AtMs   int64         `json:"at_ms"`
	Status int           `json:"status"`
	Phrase string        `json:"phrase,omitempty"`
	Reason string        `json:"reason,omitempty"` // the Reason header, as sent
	SDP    bool          `json:"sdp"`
	Media  *Media        `json:"media,omitempty"` // its own SDP's audio
}

// Media is the audio of a far end's SDP.
type Media struct {
	Formats []string `json:"formats"`         // payload types, in the far end's order
	Attrs   []string `json:"attrs,omitempty"` // rtpmap, fmtp, ptime lines, without "a="
}

// MediaMove is one offer/answer exchange after the call's own: a re-INVITE
// with an SDP, from either side, and its 2xx. To is the caller's media
// address after it (from the caller's offer or its answer), Formats the
// answer's, when the 2xx carried one.
type MediaMove struct {
	At      time.Duration `json:"-"`
	AtMs    int64         `json:"at_ms"` // the re-INVITE's time
	By      string        `json:"by"`    // who sent the re-INVITE: caller or far_end
	To      string        `json:"to,omitempty"`
	Formats []string      `json:"formats,omitempty"`
}

// exchange is a re-INVITE's offer/answer, keyed by who sent the re-INVITE
// and its CSeq: each side counts its own.
type exchange struct {
	move          int
	offer, answer *sip.SDP
}

type exchangeKey struct {
	byCaller bool
	cseq     int
}

// Packet is one RTP packet the far end sent, its time since the INVITE.
type Packet struct {
	At      time.Duration
	Payload []byte
}

// Who hung up an answered call.
const (
	ByFarEnd = "far_end"
	ByCaller = "caller"
)

// Record is what the far end did on the recorded call. Times are since the
// INVITE was seen.
type Record struct {
	Provisional []Response `json:"provisional"` // 101..199 in order; 100 Trying is the simulator's own
	Final       *Response  `json:"final,omitempty"`
	// CancelMs is when the caller cancelled the INVITE, if it did.
	CancelMs *int64 `json:"cancel_ms,omitempty"`
	// HangupBy and HangupMs: the first BYE after the answer.
	HangupBy  string `json:"hangup_by,omitempty"`
	HangupMs  *int64 `json:"hangup_ms,omitempty"`
	ReInvites int    `json:"reinvites,omitempty"` // in-dialog INVITEs seen; not replayed
	// MediaMoves: the re-INVITEs with an SDP, from either side, in order.
	// The audio after them is played; the re-INVITEs themselves are not.
	MediaMoves []MediaMove `json:"media_moves,omitempty"`
	// Media is what the answer offers: its own SDP — or, when it had none,
	// the last one before it — then any format that first appeared in the
	// answer of a later offer/answer exchange (a re-INVITE from either side
	// and its 2xx).
	Media *Media `json:"media,omitempty"`
	// AudioMs is when the far end's first RTP packet was seen; AudioPackets
	// how many it sent.
	AudioMs      *int64   `json:"audio_ms,omitempty"`
	AudioPackets int      `json:"audio_packets"`
	Audio        []Packet `json:"-"`
}

// Answered says whether the far end answered with 2xx.
func (r *Record) Answered() bool { return r.Final != nil && r.Final.Status < 300 }

type sipAt struct {
	at       time.Time
	src, dst netip.AddrPort
	msg      sip.Message
}

// Read reads a leg's pcap.
func Read(r io.Reader) (*Record, error) {
	dgs, err := capture.Read(r)
	if err != nil {
		return nil, err
	}
	return FromDatagrams(dgs)
}

// FromDatagrams reads a leg from its UDP datagrams in capture order.
func FromDatagrams(dgs []capture.Datagram) (*Record, error) {
	var sips []sipAt
	for _, d := range dgs {
		if m, ok := sip.Parse(d.Payload); ok {
			sips = append(sips, sipAt{d.At, d.Src, d.Dst, m})
		}
	}
	// The call is the first INVITE outside a dialog; after a challenge the
	// caller sends it again with a higher CSeq, and that one is the call.
	var callID string
	var near netip.AddrPort
	inviteCSeq := -1
	var invite *sipAt
	for i := range sips {
		s := &sips[i]
		if s.msg.Method != "INVITE" || s.msg.ToTag() != "" {
			continue
		}
		if callID == "" {
			callID, near = s.msg.Header("call-id"), s.src
		}
		if s.msg.Header("call-id") != callID {
			continue
		}
		if n, _ := s.msg.CSeq(); n > inviteCSeq {
			inviteCSeq, invite = n, s
		}
	}
	if invite == nil {
		return nil, errors.New("no INVITE in the capture")
	}
	t0 := invite.at
	since := func(t time.Time) time.Duration {
		if d := t.Sub(t0); d > 0 {
			return d
		}
		return 0
	}
	ms := func(d time.Duration) int64 { return d.Milliseconds() }

	rec := &Record{}
	var farSDP *sip.SDP // the last in a response to the call's INVITE
	// The re-INVITEs with an SDP (a retransmission is the same one), in
	// order; the SDPs each side sent in them, offers and answers.
	exchanges := map[exchangeKey]*exchange{}
	var order []*exchange
	var callerSDPs, farSDPs []sip.SDP
	for i := range sips {
		s := &sips[i]
		m := s.msg
		if m.Header("call-id") != callID || s.at.Before(t0) {
			continue
		}
		fromCaller := s.src == near
		n, method := m.CSeq()
		switch {
		case m.Status > 0 && !fromCaller && method == "INVITE" && n == inviteCSeq:
			if rec.Final != nil || m.Status == 100 {
				continue
			}
			resp := Response{At: since(s.at), Status: m.Status, Phrase: m.Phrase, Reason: m.Header("reason"), SDP: m.HasSDP()}
			resp.AtMs = ms(resp.At)
			if resp.SDP {
				if d, ok := sip.ParseSDP(m.Body); ok {
					farSDP = &d
					farSDPs = append(farSDPs, d)
					resp.Media = &Media{Formats: d.Formats, Attrs: d.Attrs}
				}
			}
			if m.Status < 200 {
				rec.Provisional = append(rec.Provisional, resp)
			} else {
				rec.Final = &resp
			}
		case m.Method == "CANCEL" && fromCaller:
			if rec.CancelMs == nil && rec.Final == nil {
				v := ms(since(s.at))
				rec.CancelMs = &v
			}
		case m.Method == "BYE":
			if rec.HangupMs == nil && rec.Answered() {
				v := ms(since(s.at))
				rec.HangupMs = &v
				rec.HangupBy = ByFarEnd
				if fromCaller {
					rec.HangupBy = ByCaller
				}
			}
		case m.Method == "INVITE" && m.ToTag() != "":
			rec.ReInvites++
			key := exchangeKey{fromCaller, n}
			if _, seen := exchanges[key]; seen || !m.HasSDP() {
				continue
			}
			d, ok := sip.ParseSDP(m.Body)
			if !ok {
				continue
			}
			mv := MediaMove{At: since(s.at), By: ByFarEnd}
			mv.AtMs = ms(mv.At)
			if fromCaller {
				mv.By = ByCaller
				if d.Addr.IsValid() {
					mv.To = d.Addr.String()
				}
				callerSDPs = append(callerSDPs, d)
			} else {
				farSDPs = append(farSDPs, d)
			}
			x := &exchange{move: len(rec.MediaMoves), offer: &d}
			exchanges[key] = x
			order = append(order, x)
			rec.MediaMoves = append(rec.MediaMoves, mv)
		case m.Status >= 200 && m.Status < 300 && method == "INVITE" && m.HasSDP():
			// a 2xx to the other side's re-INVITE
			x, ok := exchanges[exchangeKey{!fromCaller, n}]
			if !ok || x.answer != nil {
				continue
			}
			d, ok := sip.ParseSDP(m.Body)
			if !ok {
				continue
			}
			x.answer = &d
			mv := &rec.MediaMoves[x.move]
			mv.Formats = d.Formats
			if fromCaller {
				if d.Addr.IsValid() {
					mv.To = d.Addr.String()
				}
				callerSDPs = append(callerSDPs, d)
			} else {
				farSDPs = append(farSDPs, d)
			}
		}
	}
	// A final response after the caller's CANCEL is the far end's answer to
	// the CANCEL, not its own doing: the replay answers the replayed CANCEL.
	if rec.CancelMs != nil && rec.Final != nil && rec.Final.AtMs >= *rec.CancelMs {
		rec.Final = nil
	}
	if farSDP != nil {
		rec.Media = offered(*farSDP, order)
	}

	// The far end's audio is the RTP sent to where the caller's side asked
	// for it, in any SDP of the call (its INVITE, its re-INVITEs, its answers
	// to the far end's), by anyone but the caller; without the caller's offer,
	// the RTP from where the far end said it sends from, in any of its SDPs.
	nearMedia := map[netip.AddrPort]bool{}
	nearHosts := map[netip.Addr]bool{}
	if invite.msg.HasSDP() {
		if d, ok := sip.ParseSDP(invite.msg.Body); ok && d.Addr.IsValid() {
			nearMedia[d.Addr] = true
			nearHosts[d.Addr.Addr()] = true
			for _, mv := range callerSDPs {
				if mv.Addr.IsValid() {
					nearMedia[mv.Addr] = true
					nearHosts[mv.Addr.Addr()] = true
				}
			}
		}
	}
	farMedia := map[netip.AddrPort]bool{}
	for _, d := range farSDPs {
		if d.Addr.IsValid() {
			farMedia[d.Addr] = true
		}
	}
	isFar := func(d capture.Datagram) bool {
		if len(nearMedia) > 0 {
			return nearMedia[d.Dst] && !nearHosts[d.Src.Addr()]
		}
		return farMedia[d.Src]
	}
	for _, d := range dgs {
		if d.At.Before(t0) || !isRTP(d.Payload) || !isFar(d) {
			continue
		}
		rec.Audio = append(rec.Audio, Packet{At: since(d.At), Payload: d.Payload})
	}
	sort.SliceStable(rec.Audio, func(i, j int) bool { return rec.Audio[i].At < rec.Audio[j].At })
	rec.AudioPackets = len(rec.Audio)
	if len(rec.Audio) > 0 {
		v := ms(rec.Audio[0].At)
		rec.AudioMs = &v
	}
	if rec.Final == nil && len(rec.Provisional) == 0 && rec.CancelMs == nil {
		return rec, fmt.Errorf("the far end never answered the INVITE in the capture")
	}
	return rec, nil
}

// offered is what the far end's answer offers: its SDP, then each format that first
// appears in the answer of a later exchange, with its rtpmap and fmtp lines
// from the answer, or else from the offer. A format only offered and not
// answered is not added; a payload type number already offered keeps its
// first meaning.
func offered(answer sip.SDP, later []*exchange) *Media {
	m := &Media{Formats: append([]string(nil), answer.Formats...), Attrs: append([]string(nil), answer.Attrs...)}
	have := map[string]bool{}
	for _, f := range m.Formats {
		have[f] = true
	}
	for _, x := range later {
		if x.answer == nil {
			continue
		}
		for _, f := range x.answer.Formats {
			if have[f] {
				continue
			}
			have[f] = true
			m.Formats = append(m.Formats, f)
			attrs := formatAttrs(x.answer.Attrs, f)
			if len(attrs) == 0 && x.offer != nil {
				attrs = formatAttrs(x.offer.Attrs, f)
			}
			m.Attrs = append(m.Attrs, attrs...)
		}
	}
	return m
}

// formatAttrs is the rtpmap and fmtp lines of payload type f.
func formatAttrs(attrs []string, f string) []string {
	var out []string
	for _, a := range attrs {
		name, rest, _ := strings.Cut(a, ":")
		if id, _, _ := strings.Cut(rest, " "); (name == "rtpmap" || name == "fmtp") && id == f {
			out = append(out, a)
		}
	}
	return out
}

// isRTP: version 2, at least a header, and not RTCP (payload types 72..76
// with the marker bit are RTCP's packet types 200..204).
func isRTP(p []byte) bool {
	if len(p) < 12 || p[0]>>6 != 2 {
		return false
	}
	pt := p[1] & 0x7f
	return pt < 72 || pt > 76
}
