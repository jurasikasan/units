package rtp

import (
	"log"
	"math/rand"
	"net"
	"sync"
	"time"

	pionrtp "github.com/pion/rtp"
)

// stepSlack is how far ahead of the arrival time a far end's timestamp step
// may run and still be believed: a second of jitter on 8 kHz.
const stepSlack = sampleRate8kHz

// Out is one call's far-end audio egress (CONTRACT.md §2.3): it re-sends the
// G.711 the call receives, as it arrives and as the trunk sent it — no
// transcoding, its own payload type — with the call's own sequence, timestamp and SSRC. One
// destination at a time; SetDest moves it, nil stops it.
//
// The timestamp is the far end's media time (revision 11): between two
// received packets it advances by the far end's own step, so a sender's
// silence — no RTP, its timestamp jumping by the gap — stays a gap. Where
// that step means nothing (a new SSRC, a step backwards or far ahead of the
// time that passed), it advances by the arrival time instead. It never moves
// backwards. The clock runs while stopped too: a listen that starts or moves
// later carries on in the far end's time.
type Out struct {
	s    *Session
	ssrc uint32
	mu   sync.Mutex
	dst  *net.UDPAddr // nil: stopped
	seq  uint16
	ts   uint32

	heard   bool // a packet was received; the far* fields are its
	farSSRC uint32
	farTS   uint32
	farAt   time.Time
}

// NewOut gives the session a listener egress with its own SSRC — the one
// SSRC per call the contract asks for.
func (s *Session) NewOut() *Out {
	return &Out{s: s, ssrc: rand.Uint32()} //nolint:gosec
}

// SetDest moves the egress to addr; a nil addr stops it.
func (o *Out) SetDest(addr *net.UDPAddr) {
	o.mu.Lock()
	o.dst = addr
	o.mu.Unlock()
}

// Send emits one received G.711 packet, arrived at at, as one RTP packet to
// the current destination, its payload type, payload and marker as they
// came; only the clock moves while stopped. Send errors are logged, not
// returned: one dead listener must not take the call down.
func (o *Out) Send(in *pionrtp.Packet, at time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.heard {
		o.ts += o.step(in, at)
	}
	o.heard, o.farSSRC, o.farTS, o.farAt = true, in.SSRC, in.Timestamp, at

	dst := o.dst
	if dst == nil {
		return
	}
	pkt := pionrtp.Packet{
		Header: pionrtp.Header{
			Version:        2,
			Marker:         in.Marker,
			PayloadType:    in.PayloadType,
			SequenceNumber: o.seq,
			Timestamp:      o.ts,
			SSRC:           o.ssrc,
		},
		Payload: in.Payload,
	}
	buf, err := pkt.Marshal()
	if err != nil {
		log.Printf("[rtp] listen: marshal: %v", err)
		return
	}
	if _, err := o.s.conn.WriteToUDP(buf, dst); err != nil {
		log.Printf("[rtp] listen: write to %v: %v", dst, err)
	}
	o.seq++
}

// step is how far the egress clock moves from the last received packet to
// in: the far end's own timestamp step when it is the same stream and the
// step is forward and not far ahead of the time that passed; otherwise the
// time that passed, in whole 20 ms frames, at least one.
func (o *Out) step(in *pionrtp.Packet, at time.Time) uint32 {
	elapsed := int64(at.Sub(o.farAt)) * sampleRate8kHz / int64(time.Second)
	if in.SSRC == o.farSSRC {
		d := int64(int32(in.Timestamp - o.farTS)) // wraps like RTP's clock
		if d > 0 && d <= max(elapsed, 0)+stepSlack {
			return uint32(d)
		}
	}
	frames := (elapsed + SamplesPerFrame/2) / SamplesPerFrame
	return uint32(max(frames, 1) * SamplesPerFrame)
}
