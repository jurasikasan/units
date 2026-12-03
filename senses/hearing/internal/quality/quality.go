// Package quality measures how one RTP stream's packets came: how many
// arrived, how many never did, how many came too late to be played, out of
// order or twice, and the interarrival jitter of RFC 3550 §6.4.1. It knows
// packets and times only: no session, no events, no I/O, no sound.
//
// The figures are counted from the stream's first packet on:
//
//   - Received: every packet that arrived, each copy of a duplicate and each
//     late one included, as RFC 3550 counts them;
//   - Expected: the highest sequence number seen, extended past the 16-bit
//     wrap, less the first one, plus one (RFC 3550 §6.4.1);
//   - Lost: expected packets that have not arrived, never below zero; a
//     packet that comes late is not lost, it is Late;
//   - Late: arrived after its place was played out (the jitter buffer had
//     moved past it); a late packet arrived out of order, so it is Reordered
//     too;
//   - Reordered: arrived after a packet with a higher sequence number;
//   - Duplicated: a copy of a sequence number that had arrived already;
//   - Jitter: RFC 3550's estimator, J += (|D| - J) / 16, where D is the
//     difference between two consecutively arrived packets' transit times,
//     each packet's RTP timestamp read in seconds on its own clock. Packets
//     of no sound clock (Rate 0) are counted but not in the jitter, and a
//     change of clock starts the differences over, keeping J.
//
// Duplicates are told only within the last Window sequence numbers; an
// older copy is counted as late.
package quality

import (
	"math"
	"time"
)

// Window is how far back a copy of a sequence number is told as a duplicate.
const Window = 4096

// Stats are a stream's figures so far.
type Stats struct {
	Received, Expected, Lost, Late, Reordered, Duplicated int64
	// JitterMS is the interarrival jitter, in milliseconds.
	JitterMS float64
	// First and Last are the arrivals of the first and the latest packet.
	First, Last time.Time
}

// Tracker is one stream's packets.
type Tracker struct {
	started  bool
	base     int64 // the first extended sequence number
	max      int64 // the highest one
	seen     map[int64]bool
	unique   int64
	st       Stats
	jitter   float64 // seconds
	havePrev bool
	prevArr  time.Time
	prevTS   uint32
	prevRate int
}

// New makes a tracker.
func New() *Tracker { return &Tracker{seen: map[int64]bool{}} }

// Packet takes one packet: its sequence number and timestamp, its payload
// type's clock (0 for none), when it arrived and whether its place had been
// played out by then.
func (t *Tracker) Packet(seq uint16, ts uint32, rate int, arrival time.Time, played bool) {
	t.st.Received++
	t.st.Last = arrival
	t.jitterOf(ts, rate, arrival)
	if !t.started {
		t.started = true
		t.base, t.max = int64(seq), int64(seq)
		t.st.First = arrival
		t.seen[t.base] = true
		t.unique = 1
		return
	}
	// extended past the wrap: the signed distance from the highest so far
	ext := t.max + int64(int16(seq-uint16(t.max)))
	if t.seen[ext] {
		t.st.Duplicated++
		return
	}
	if ext <= t.max-Window {
		// too old to tell from a duplicate: counted as what it most likely is
		t.unique++
		t.st.Late++
		t.st.Reordered++
		return
	}
	t.seen[ext] = true
	t.unique++
	if ext < t.max {
		t.st.Reordered++
		if played {
			t.st.Late++
		}
	} else {
		t.max = ext
	}
	if ext < t.base {
		t.base = ext // the first packet had come out of order itself
	}
	if len(t.seen) > 2*Window {
		for s := range t.seen {
			if s <= t.max-Window {
				delete(t.seen, s)
			}
		}
	}
}

// jitterOf is RFC 3550 §6.4.1 (A.8): D is the difference of two packets'
// transit times, the arrival interval less the RTP interval.
func (t *Tracker) jitterOf(ts uint32, rate int, arrival time.Time) {
	if rate <= 0 {
		return
	}
	if t.havePrev && rate == t.prevRate {
		rtpGap := float64(int32(ts-t.prevTS)) / float64(rate)
		d := arrival.Sub(t.prevArr).Seconds() - rtpGap
		t.jitter += (math.Abs(d) - t.jitter) / 16
	}
	t.havePrev, t.prevArr, t.prevTS, t.prevRate = true, arrival, ts, rate
}

// Stats is the figures so far.
func (t *Tracker) Stats() Stats {
	st := t.st
	if t.started {
		st.Expected = t.max - t.base + 1
		st.Lost = max(0, st.Expected-t.unique)
	}
	st.JitterMS = math.Round(t.jitter*1e6) / 1e3
	return st
}
