package rtp

import (
	"log"
	"math/rand"
	"net"
	"sync"
	"time"

	pionrtp "github.com/pion/rtp"
)

const (
	// stepSlack is how far ahead of the arrival time a far end's timestamp
	// step may run and still be believed: a second of jitter on 8 kHz.
	stepSlack = sampleRate8kHz

	// maxLag is how far the egress clock may be behind the call's time and
	// be left there: jitter. Beyond it the packet is held (Out.hold).
	maxLag = 60 * sampleRate8kHz / 1000
	// holdWindow is how long a held packet waits for what tells a stall from
	// a pause; the packets of a stall's backlog win back at least half of it.
	holdWindow = 40 * time.Millisecond
	// holdMax is how long packets are held in all while a backlog still comes.
	holdMax = 200 * time.Millisecond
)

// Out is one call's far-end audio egress (CONTRACT.md §2.3): it re-sends the
// G.711 the call receives, as it arrives and as the trunk sent it — no
// transcoding, its own payload type — with the call's own sequence,
// timestamp and SSRC. One destination at a time; SetDest moves it, nil stops
// it.
//
// The timestamp is the far end's media time (revision 11): between two
// received packets it advances by the far end's own step, so a sender's
// silence — no RTP, its timestamp jumping by the gap — stays a gap. Where
// that step means nothing (a new SSRC, a step backwards or far ahead of the
// time that passed), it advances by the arrival time instead. It never moves
// backwards. The clock runs while stopped too: a listen that starts or moves
// later carries on in the far end's time.
//
// A far end may also pause with its timestamp standing still (revision 20,
// UNIT-250): its next packet is one frame on, seconds later, and the clock
// is behind the call by the pause. A network stall looks the same in its
// first packet, but its backlog follows at once and wins the time back. So
// packets that come with the clock more than maxLag behind are held until
// one or the other shows: see hold.
type Out struct {
	s    *Session
	ssrc uint32
	mu   sync.Mutex
	dst  *net.UDPAddr // nil: stopped
	seq  uint16

	heard   bool // a packet was received; the far* fields are its
	farSSRC uint32
	farTS   uint32
	farAt   time.Time
	firstAt time.Time // the call's first packet: clock 0
	clock   int64     // the last packet's place, in samples since the first

	held     []heldPacket
	holdID   int       // which hold a timer was set for
	holdEnds time.Time // when the window ends, on the arrivals' clock
	holdStop time.Time // when the last window does
	lagBegan int64     // the lag when the window began
	lagLeast int64     // the least lag of a held packet: what is missing
	after    func(d time.Duration, f func())
}

type heldPacket struct {
	pkt   pionrtp.Packet
	clock int64
}

// NewOut gives the session a listener egress with its own SSRC — the one
// SSRC per call the contract asks for.
func (s *Session) NewOut() *Out {
	return &Out{s: s, ssrc: rand.Uint32(), //nolint:gosec
		after: func(d time.Duration, f func()) { time.AfterFunc(d, f) }}
}

// SetDest moves the egress to addr; a nil addr stops it. What is held was
// received before that and still goes to the old one.
func (o *Out) SetDest(addr *net.UDPAddr) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.held) > 0 {
		if o.draining() {
			o.release(0)
		} else {
			o.release(o.lagLeast)
		}
	}
	o.dst = addr
}

// Send emits one received G.711 packet, arrived at at, as one RTP packet to
// the current destination, its payload type, payload and marker as they
// came, at once or after a hold; only the clock moves while stopped. in is
// not kept. Send errors are logged, not returned: one dead listener must not
// take the call down.
func (o *Out) Send(in *pionrtp.Packet, at time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.held) > 0 && !at.Before(o.holdEnds) {
		o.settle()
	}
	if o.heard {
		o.clock += o.step(in, at)
	} else {
		o.firstAt = at
	}
	o.heard, o.farSSRC, o.farTS, o.farAt = true, in.SSRC, in.Timestamp, at

	lag := samplesIn(at.Sub(o.firstAt)) - o.clock
	if len(o.held) == 0 && lag <= maxLag {
		o.emit(in, o.clock)
		return
	}
	o.hold(in, at, lag)
}

// hold keeps a packet that came with the clock lag behind the call's time,
// more than jitter, until it shows why. The lag falls under maxLag: it was a
// stall, the backlog brought the clock back, and all go out as they are. A
// window passes and the lag is not falling: the far end paused and its
// timestamp did not say so; the clock moves on by what is missing.
func (o *Out) hold(in *pionrtp.Packet, at time.Time, lag int64) {
	first := len(o.held) == 0
	kept := *in
	kept.Payload = append([]byte(nil), in.Payload...) // the caller's buffer is reused
	o.held = append(o.held, heldPacket{kept, o.clock})
	switch {
	case first:
		o.lagLeast = lag
		o.holdStop = at.Add(holdMax)
		o.window(at)
	case lag <= maxLag:
		o.release(0)
	default:
		o.lagLeast = min(o.lagLeast, lag)
	}
}

// window begins a wait of holdWindow from from. The timer ends it when no
// packet does (Send).
func (o *Out) window(from time.Time) {
	o.holdID++
	id := o.holdID
	o.lagBegan, o.holdEnds = o.lagLeast, from.Add(holdWindow)
	o.after(holdWindow, func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		if len(o.held) > 0 && o.holdID == id {
			o.settle()
		}
	})
}

// draining is whether a stall's backlog is coming in: packets faster than
// they play, the lag falling.
func (o *Out) draining() bool {
	return o.lagBegan-o.lagLeast >= samplesIn(holdWindow/2)
}

// settle decides at a window's end.
func (o *Out) settle() {
	switch {
	case !o.draining():
		o.release(o.lagLeast)
	case o.holdEnds.Before(o.holdStop):
		o.window(o.holdEnds)
	default:
		o.release(0) // a long backlog: out as it is, the rest is held anew
	}
}

// release sends what is held, the clock moved on by jump before the first.
func (o *Out) release(jump int64) {
	o.clock += jump
	for i := range o.held {
		o.emit(&o.held[i].pkt, o.held[i].clock+jump)
	}
	o.held = nil
}

// emit sends one packet to the destination, if there is one, at clock.
func (o *Out) emit(in *pionrtp.Packet, clock int64) {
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
			Timestamp:      uint32(clock), // wraps as RTP's does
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

// samplesIn is d on the 8 kHz clock.
func samplesIn(d time.Duration) int64 {
	return int64(d/time.Microsecond) * sampleRate8kHz / 1e6
}

// step is how far the egress clock moves from the last received packet to
// in: the far end's own timestamp step when it is the same stream and the
// step is forward and not far ahead of the time that passed; otherwise the
// time that passed, in whole 20 ms frames, at least one.
func (o *Out) step(in *pionrtp.Packet, at time.Time) int64 {
	elapsed := samplesIn(at.Sub(o.farAt))
	if in.SSRC == o.farSSRC {
		d := int64(int32(in.Timestamp - o.farTS)) // wraps like RTP's clock
		if d > 0 && d <= max(elapsed, 0)+stepSlack {
			return d
		}
	}
	frames := (elapsed + SamplesPerFrame/2) / SamplesPerFrame
	return max(frames, 1) * SamplesPerFrame
}
