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
	farMedia  = netip.MustParseAddrPort("203.0.113.20:30000")
	base      = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
)

// Kinds are the legs Leg writes.
var Kinds = []string{"early_answer", "refused_503", "cancelled"}

// Times of the early_answer leg, ms since the INVITE: 183 with SDP and early
// media (European ringback, 425 Hz 1 s on 4 s off), the answer, then a
// 1 kHz tone at -12 dBFS until the far end hangs up.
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
func (l *leg) audio(fromMs, toMs int, s sound) {
	ssrc := uint32(0x0f00d000 + fromMs)
	for i, at := 0, fromMs; at < toMs; i, at = i+1, at+20 {
		p := make([]byte, 12+160)
		p[0], p[1] = 0x80, 8
		binary.BigEndian.PutUint16(p[2:4], uint16(i))
		binary.BigEndian.PutUint32(p[4:8], uint32(i*160))
		binary.BigEndian.PutUint32(p[8:12], ssrc)
		for n := 0; n < 160; n++ {
			p[12+n] = ALaw(int16(32767 * s(float64(i*160+n)/8000)))
		}
		l.add(at, farMedia, nearMedia, string(p))
	}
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
