// Package fixture writes synthetic recorded legs: the SIP of a call between a
// caller and a far end and the far end's audio, on documentation addresses
// (RFC 5737) with made-up numbers. Checks and the showcase replay them; no
// real call is in this repository.
package fixture

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"net/netip"
	"time"

	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/capture"
)

var (
	nearSIP   = netip.MustParseAddrPort("198.51.100.10:5060")
	farSIP    = netip.MustParseAddrPort("203.0.113.20:5060")
	nearMedia = netip.MustParseAddrPort("198.51.100.10:40000")
	movedTo   = netip.MustParseAddrPort("198.51.100.10:40100")
	farMedia  = netip.MustParseAddrPort("203.0.113.20:30000")
	base      = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
)

// Kinds are the legs Leg writes.
var Kinds = []string{"early_answer", "codec_at_answer", "refused_503", "cancelled", "moved", "moved_codec", "far_moved"}

// Times of the early_answer leg, ms since the INVITE: 183 with SDP and early
// media (European ringback, 425 Hz 1 s on 4 s off), the answer, then a
// 1 kHz tone at -12 dBFS until the far end hangs up. codec_at_answer has the
// same times: its 183 names PCMA and its early media is PCMA, its 200 names
// PCMU and the tone is PCMU.
const (
	EarlyAt  = 1200
	AnswerAt = 8000
	HangupAt = 12000
)

// Times of the other legs: the 503 straight away, and a ringing call (180,
// no SDP) the caller cancels.
const (
	RefusedAt = 30
	RingingAt = 800
	CancelAt  = 3000
)

// Times of the moved legs: answered with PCMU, the caller re-INVITEs to a
// new media port (MovedTo) at MoveAt, the far end goes on sending there —
// in PCMA from then on in moved_codec, in PCMU in moved — until it hangs up.
const (
	MovedAnswerAt = 1000
	MoveAt        = 5000
	MovedHangupAt = 9000
)

// Times of the far_moved leg, shaped like the real legs that move: ringing,
// answered with PCMU; the far end switches to PCMA a few packets before it
// re-INVITEs (offering 8 18 0 101) at FarMoveAt, still to the old port; the
// caller answers 8 101 on MovedTo, the far end's PCMA goes there, one stray
// packet of a payload type no SDP named among it, until the caller hangs up.
const (
	FarRingingAt  = 800
	FarAnswerAt   = 2000
	FarSwitchAt   = 5940 // PCMA, still to the old port
	FarMoveAt     = 6000
	FarStrayAt    = 6500 // PT 110
	FarHangupAt   = 10000
	FarStrayPT    = 110
	farMovedCSeq  = 21800
	farAnswerWait = 10
)

// MovedTo is the caller's media address after the move.
var MovedTo = movedTo.String()

// Leg writes the pcap of one kind of leg.
func Leg(kind string) ([]byte, error) {
	l := &leg{}
	switch kind {
	case "early_answer":
		l.invite(0)
		l.respond(50, 100, "Trying", "", false)
		l.respond(EarlyAt, 183, "Session Progress", "", true)
		l.audio(EarlyAt, AnswerAt, ringback)
		l.respond(AnswerAt, 200, "OK", "", true)
		l.request(AnswerAt+40, nearSIP, farSIP, "ACK", 1, true)
		l.audio(AnswerAt, HangupAt, steady)
		l.request(HangupAt, farSIP, nearSIP, "BYE", 7, true)
		l.respondTo(HangupAt+30, nearSIP, farSIP, 200, "OK", 7, "BYE")
	case "codec_at_answer":
		l.invite(0)
		l.respond(50, 100, "Trying", "", false)
		l.reply(EarlyAt, 183, "Session Progress", 1, sdpOf(farMedia, "8 101", "rtpmap:8 PCMA/8000", "rtpmap:101 telephone-event/8000", "fmtp:101 0-15"))
		l.rtp(EarlyAt, AnswerAt, ringback, 8, nearMedia)
		l.answer(AnswerAt, 1, sdpOf(farMedia, "0 101", "rtpmap:0 PCMU/8000", "rtpmap:101 telephone-event/8000", "fmtp:101 0-15"))
		l.request(AnswerAt+40, nearSIP, farSIP, "ACK", 1, true)
		l.rtp(AnswerAt, HangupAt, steady, 0, nearMedia)
		l.request(HangupAt, farSIP, nearSIP, "BYE", 7, true)
		l.respondTo(HangupAt+30, nearSIP, farSIP, 200, "OK", 7, "BYE")
	case "refused_503":
		l.invite(0)
		l.respond(10, 100, "Trying", "", false)
		l.respond(RefusedAt, 503, "Service Unavailable", "Q.850;cause=34;text=\"no circuit available\"", false)
		l.request(RefusedAt+20, nearSIP, farSIP, "ACK", 1, true)
	case "cancelled":
		l.invite(0)
		l.respond(20, 100, "Trying", "", false)
		l.respond(RingingAt, 180, "Ringing", "", false)
		l.request(CancelAt, nearSIP, farSIP, "CANCEL", 1, false)
		l.respondTo(CancelAt+20, farSIP, nearSIP, 200, "OK", 1, "CANCEL")
		l.respond(CancelAt+25, 487, "Request Terminated", "", false)
		l.request(CancelAt+45, nearSIP, farSIP, "ACK", 1, true)
	case "moved", "moved_codec":
		pcmu := sdpOf(farMedia, "0 101", "rtpmap:0 PCMU/8000", "rtpmap:101 telephone-event/8000", "fmtp:101 0-15")
		after, pt := pcmu, byte(0)
		if kind == "moved_codec" {
			after, pt = sdpOf(farMedia, "8 101", "rtpmap:8 PCMA/8000", "rtpmap:101 telephone-event/8000", "fmtp:101 0-15"), 8
		}
		l.invite(0)
		l.respond(20, 100, "Trying", "", false)
		l.answer(MovedAnswerAt, 1, pcmu)
		l.request(MovedAnswerAt+40, nearSIP, farSIP, "ACK", 1, true)
		l.rtp(MovedAnswerAt, MoveAt, steady, 0, nearMedia)
		l.reInvite(MoveAt, 2)
		l.answer(MoveAt+30, 2, after)
		l.request(MoveAt+60, nearSIP, farSIP, "ACK", 2, true)
		l.rtp(MoveAt+40, MovedHangupAt, ringback, pt, movedTo)
		l.request(MovedHangupAt, farSIP, nearSIP, "BYE", 7, true)
		l.respondTo(MovedHangupAt+30, nearSIP, farSIP, 200, "OK", 7, "BYE")
	case "far_moved":
		pcmu := sdpOf(farMedia, "0 101", "rtpmap:0 PCMU/8000", "rtpmap:101 telephone-event/8000", "fmtp:101 0-15")
		l.invite(0)
		l.respond(20, 100, "Trying", "", false)
		l.respond(FarRingingAt, 180, "Ringing", "", false)
		l.answer(FarAnswerAt, 1, pcmu)
		l.request(FarAnswerAt+40, nearSIP, farSIP, "ACK", 1, true)
		l.rtp(FarAnswerAt, FarSwitchAt, steady, 0, nearMedia)
		l.rtp(FarSwitchAt, FarMoveAt+farAnswerWait, ringback, 8, nearMedia)
		l.farReInvite(FarMoveAt, farMovedCSeq, sdpOf(farMedia, "8 18 0 101", "rtpmap:8 PCMA/8000", "rtpmap:18 G729/8000", "fmtp:18 annexb=no", "rtpmap:0 PCMU/8000", "rtpmap:101 telephone-event/8000", "fmtp:101 0-15"))
		l.farReInviteReply(FarMoveAt+farAnswerWait, farMovedCSeq, 100, "Trying", "")
		l.farReInviteReply(FarMoveAt+farAnswerWait, farMovedCSeq, 200, "OK", sdpOf(movedTo, "8 101", "rtpmap:8 PCMA/8000", "rtpmap:101 telephone-event/8000", "fmtp:101 0-15"))
		l.farRequest(FarMoveAt+150, "ACK", farMovedCSeq)
		l.rtp(FarMoveAt+farAnswerWait+10, FarHangupAt, ringback, 8, movedTo)
		l.stray(FarStrayAt+5, FarStrayPT, movedTo)
		l.request(FarHangupAt, nearSIP, farSIP, "BYE", 2, true)
		l.respondTo(FarHangupAt+30, farSIP, nearSIP, 200, "OK", 2, "BYE")
	default:
		return nil, fmt.Errorf("fixture kind %q: one of %v", kind, Kinds)
	}
	return l.pcap()
}

type leg struct{ dgs []capture.Datagram }

func (l *leg) add(ms int, src, dst netip.AddrPort, payload string) {
	l.dgs = append(l.dgs, capture.Datagram{At: base.Add(time.Duration(ms) * time.Millisecond), Src: src, Dst: dst, Payload: []byte(payload)})
}

const (
	callID  = "fixture-call-1@198.51.100.10"
	fromHdr = "<sip:15550100@198.51.100.10>;tag=caller1"
	toHdr   = "<sip:15550199@203.0.113.20>"
	farTag  = "farend1"
	via     = "SIP/2.0/UDP 198.51.100.10:5060;branch=z9hG4bK-fixture-1"
	farVia  = "SIP/2.0/UDP 203.0.113.20:5060;branch=z9hG4bK-fixture-far-1"
)

func sdpOf(addr netip.AddrPort, formats string, rtpmaps ...string) string {
	s := fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 %s\r\ns=-\r\nc=IN IP4 %s\r\nt=0 0\r\nm=audio %d RTP/AVP %s\r\n", addr.Addr(), addr.Addr(), addr.Port(), formats)
	for _, r := range rtpmaps {
		s += "a=" + r + "\r\n"
	}
	return s + "a=ptime:20\r\na=sendrecv\r\n"
}

func (l *leg) invite(ms int) {
	body := sdpOf(nearMedia, "8 0 101", "rtpmap:8 PCMA/8000", "rtpmap:0 PCMU/8000", "rtpmap:101 telephone-event/8000", "fmtp:101 0-15")
	l.add(ms, nearSIP, farSIP, fmt.Sprintf("INVITE sip:15550199@203.0.113.20 SIP/2.0\r\nVia: %s\r\nFrom: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: 1 INVITE\r\nContact: <sip:15550100@198.51.100.10:5060>\r\nMax-Forwards: 70\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s",
		via, fromHdr, toHdr, callID, len(body), body))
}

// reInvite is the caller's in-dialog INVITE moving its media to movedTo.
func (l *leg) reInvite(ms, cseq int) {
	body := sdpOf(movedTo, "8 0 101", "rtpmap:8 PCMA/8000", "rtpmap:0 PCMU/8000", "rtpmap:101 telephone-event/8000", "fmtp:101 0-15")
	l.add(ms, nearSIP, farSIP, fmt.Sprintf("INVITE sip:15550199@203.0.113.20 SIP/2.0\r\nVia: %s\r\nFrom: %s\r\nTo: %s;tag=%s\r\nCall-ID: %s\r\nCSeq: %d INVITE\r\nContact: <sip:15550100@198.51.100.10:5060>\r\nMax-Forwards: 70\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s",
		via, fromHdr, toHdr, farTag, callID, cseq, len(body), body))
}

// farReInvite is the far end's in-dialog INVITE, its own CSeq, with body.
func (l *leg) farReInvite(ms, cseq int, body string) {
	l.add(ms, farSIP, nearSIP, fmt.Sprintf("INVITE sip:15550100@198.51.100.10:5060 SIP/2.0\r\nVia: %s\r\nFrom: %s;tag=%s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %d INVITE\r\nContact: <sip:15550199@203.0.113.20:5060>\r\nMax-Forwards: 70\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s",
		farVia, toHdr, farTag, fromHdr, callID, cseq, len(body), body))
}

// farReInviteReply is the caller's response to the far end's re-INVITE;
// body empty for none.
func (l *leg) farReInviteReply(ms, cseq, status int, phrase, body string) {
	extra := ""
	if body != "" {
		extra = "Contact: <sip:15550100@198.51.100.10:5060>\r\nContent-Type: application/sdp\r\n"
	}
	l.add(ms, nearSIP, farSIP, fmt.Sprintf("SIP/2.0 %d %s\r\nVia: %s\r\nFrom: %s;tag=%s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %d INVITE\r\n%sContent-Length: %d\r\n\r\n%s",
		status, phrase, farVia, toHdr, farTag, fromHdr, callID, cseq, extra, len(body), body))
}

// farRequest is an in-dialog request of the far end's without a body.
func (l *leg) farRequest(ms int, method string, cseq int) {
	l.add(ms, farSIP, nearSIP, fmt.Sprintf("%s sip:15550100@198.51.100.10:5060 SIP/2.0\r\nVia: %s\r\nFrom: %s;tag=%s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %d %s\r\nMax-Forwards: 70\r\nContent-Length: 0\r\n\r\n",
		method, farVia, toHdr, farTag, fromHdr, callID, cseq, method))
}

// answer is the far end's 200 with body to the caller's INVITE cseq.
func (l *leg) answer(ms, cseq int, body string) { l.reply(ms, 200, "OK", cseq, body) }

// reply is the far end's response with body to the caller's INVITE cseq.
func (l *leg) reply(ms, status int, phrase string, cseq int, body string) {
	l.add(ms, farSIP, nearSIP, fmt.Sprintf("SIP/2.0 %d %s\r\nVia: %s\r\nFrom: %s\r\nTo: %s;tag=%s\r\nCall-ID: %s\r\nCSeq: %d INVITE\r\nContact: <sip:15550199@203.0.113.20:5060>\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s",
		status, phrase, via, fromHdr, toHdr, farTag, callID, cseq, len(body), body))
}

func (l *leg) respond(ms, status int, phrase, reason string, withSDP bool) {
	to := toHdr
	if status > 100 {
		to += ";tag=" + farTag
	}
	extra := ""
	if reason != "" {
		extra = "Reason: " + reason + "\r\n"
	}
	body := ""
	if withSDP {
		body = sdpOf(farMedia, "8 101", "rtpmap:8 PCMA/8000", "rtpmap:101 telephone-event/8000", "fmtp:101 0-15")
		extra += "Content-Type: application/sdp\r\n"
	}
	l.add(ms, farSIP, nearSIP, fmt.Sprintf("SIP/2.0 %d %s\r\nVia: %s\r\nFrom: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: 1 INVITE\r\nContact: <sip:15550199@203.0.113.20:5060>\r\n%sContent-Length: %d\r\n\r\n%s",
		status, phrase, via, fromHdr, to, callID, extra, len(body), body))
}

func (l *leg) respondTo(ms int, src, dst netip.AddrPort, status int, phrase string, cseq int, method string) {
	l.add(ms, src, dst, fmt.Sprintf("SIP/2.0 %d %s\r\nVia: %s\r\nFrom: %s\r\nTo: %s;tag=%s\r\nCall-ID: %s\r\nCSeq: %d %s\r\nContent-Length: 0\r\n\r\n",
		status, phrase, via, fromHdr, toHdr, farTag, callID, cseq, method))
}

func (l *leg) request(ms int, src, dst netip.AddrPort, method string, cseq int, inDialog bool) {
	to := toHdr
	if inDialog {
		to += ";tag=" + farTag
	}
	l.add(ms, src, dst, fmt.Sprintf("%s sip:15550199@203.0.113.20 SIP/2.0\r\nVia: %s\r\nFrom: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %d %s\r\nMax-Forwards: 70\r\nContent-Length: 0\r\n\r\n",
		method, via, fromHdr, to, callID, cseq, method))
}

// A sound gives the sample at t seconds since its start, in -1..1.
type sound func(t float64) float64

// ringback: 425 Hz, 1 s on, 4 s off, at -10 dBFS.
func ringback(t float64) float64 {
	if math.Mod(t, 5) >= 1 {
		return 0
	}
	return 0.316 * math.Sin(2*math.Pi*425*t)
}

// steady: 1 kHz at -12 dBFS.
func steady(t float64) float64 { return 0.251 * math.Sin(2*math.Pi*1000*t) }

// audio adds the far end's RTP, PCMA, 20 ms packets, from fromMs to toMs.
func (l *leg) audio(fromMs, toMs int, s sound) { l.rtp(fromMs, toMs, s, 8, nearMedia) }

// rtp adds the far end's RTP to dst, 20 ms packets of payload type pt (0
// PCMU, 8 PCMA), from fromMs to toMs.
func (l *leg) rtp(fromMs, toMs int, s sound, pt byte, dst netip.AddrPort) {
	enc := ALaw
	if pt == 0 {
		enc = ULaw
	}
	ssrc := uint32(0x0f00d000 + fromMs)
	for i, at := 0, fromMs; at < toMs; i, at = i+1, at+20 {
		p := make([]byte, 12+160)
		p[0], p[1] = 0x80, pt
		binary.BigEndian.PutUint16(p[2:4], uint16(i))
		binary.BigEndian.PutUint32(p[4:8], uint32(i*160))
		binary.BigEndian.PutUint32(p[8:12], ssrc)
		for n := 0; n < 160; n++ {
			p[12+n] = enc(int16(32767 * s(float64(i*160+n)/8000)))
		}
		l.add(at, farMedia, dst, string(p))
	}
}

// stray adds one RTP packet of the far end's with payload type pt, which no
// SDP of the call names.
func (l *leg) stray(ms int, pt byte, dst netip.AddrPort) {
	p := make([]byte, 12+160)
	p[0], p[1] = 0x80, pt
	binary.BigEndian.PutUint32(p[8:12], 0x0f00dfff)
	for n := 12; n < len(p); n++ {
		p[n] = byte(n)
	}
	l.add(ms, farMedia, dst, string(p))
}

func (l *leg) pcap() ([]byte, error) {
	// in capture order
	for i := 1; i < len(l.dgs); i++ {
		for j := i; j > 0 && l.dgs[j].At.Before(l.dgs[j-1].At); j-- {
			l.dgs[j], l.dgs[j-1] = l.dgs[j-1], l.dgs[j]
		}
	}
	var b bytes.Buffer
	w, err := capture.NewWriter(&b)
	if err != nil {
		return nil, err
	}
	for _, d := range l.dgs {
		if err := w.Write(d); err != nil {
			return nil, err
		}
	}
	return b.Bytes(), nil
}

// ALaw encodes one 16-bit linear sample as G.711 A-law.
func ALaw(s int16) byte {
	sign := byte(0x80)
	v := int(s) >> 3 // 13-bit magnitude
	if v < 0 {
		sign = 0
		v = -v - 1
	}
	if v > 0xfff {
		v = 0xfff
	}
	var seg byte
	for seg = 0; seg < 7 && v >= 32<<seg; seg++ {
	}
	var mant byte
	if seg == 0 {
		mant = byte(v>>1) & 0x0f
	} else {
		mant = byte(v>>seg) & 0x0f
	}
	return (sign | seg<<4 | mant) ^ 0x55
}

// ULaw encodes one 16-bit linear sample as G.711 mu-law.
func ULaw(s int16) byte {
	const bias, clip = 0x84, 32635
	v := int(s)
	sign := byte(0)
	if v < 0 {
		sign, v = 0x80, -v
	}
	if v > clip {
		v = clip
	}
	v += bias
	exp := byte(7)
	for mask := 0x4000; v&mask == 0 && exp > 0; mask >>= 1 {
		exp--
	}
	mant := byte(v>>(exp+3)) & 0x0f
	return ^(sign | exp<<4 | mant)
}
