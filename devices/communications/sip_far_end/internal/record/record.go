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
}

// Media is the far end's audio offer: what it answered with, first seen.
type Media struct {
	Formats []string `json:"formats"`         // payload types, in the far end's order
	Attrs   []string `json:"attrs,omitempty"` // rtpmap, fmtp, ptime lines, without "a="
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
	Media     *Media `json:"media,omitempty"`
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
	var farSDP *sip.SDP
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
			if resp.SDP && farSDP == nil {
				if d, ok := sip.ParseSDP(m.Body); ok {
					farSDP = &d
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
		}
	}
	// A final response after the caller's CANCEL is the far end's answer to
	// the CANCEL, not its own doing: the replay answers the replayed CANCEL.
	if rec.CancelMs != nil && rec.Final != nil && rec.Final.AtMs >= *rec.CancelMs {
		rec.Final = nil
	}
	if farSDP != nil {
		rec.Media = &Media{Formats: farSDP.Formats, Attrs: farSDP.Attrs}
	}

	// The far end's audio is the RTP sent to where the caller asked for it,
	// by anyone but the caller; without the caller's offer, the RTP from
	// where the far end said it sends from.
	var nearMedia netip.AddrPort
	if invite.msg.HasSDP() {
		if d, ok := sip.ParseSDP(invite.msg.Body); ok {
			nearMedia = d.Addr
		}
	}
	isFar := func(d capture.Datagram) bool {
		if nearMedia.IsValid() {
			return d.Dst == nearMedia && d.Src.Addr() != nearMedia.Addr()
		}
		return farSDP != nil && farSDP.Addr.IsValid() && d.Src == farSDP.Addr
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

// isRTP: version 2, at least a header, and not RTCP (payload types 72..76
// with the marker bit are RTCP's packet types 200..204).
func isRTP(p []byte) bool {
	if len(p) < 12 || p[0]>>6 != 2 {
		return false
	}
	pt := p[1] & 0x7f
	return pt < 72 || pt > 76
}
