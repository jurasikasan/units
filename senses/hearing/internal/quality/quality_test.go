package quality

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func at(ms float64) time.Time { return t0.Add(time.Duration(ms * float64(time.Millisecond))) }

// RFC 3550's estimator against a case worked by hand: 20 ms packets at
// 8 kHz, the third one 5 ms late on the way.
//
//	arrivals 0, 20, 45, 60, 80 ms; RTP intervals 20 ms each
//	D = 0, 5, -5, 0 ms
//	J = 0
//	J = 0 + (5 - 0)/16                    = 0.3125
//	J = 0.3125 + (5 - 0.3125)/16          = 0.60546875
//	J = 0.60546875 + (0 - 0.60546875)/16  = 0.567626953125 ms
func TestJitterByHand(t *testing.T) {
	tr := New()
	for i, a := range []float64{0, 20, 45, 60, 80} {
		tr.Packet(uint16(100+i), uint32(1000+i*160), 8000, at(a), false)
	}
	st := tr.Stats()
	if st.JitterMS != 0.568 {
		t.Fatalf("jitter %v ms, want 0.568", st.JitterMS)
	}
	if st.Received != 5 || st.Expected != 5 || st.Lost != 0 || st.Late != 0 || st.Reordered != 0 || st.Duplicated != 0 {
		t.Fatalf("%+v", st)
	}
	if !st.First.Equal(at(0)) || !st.Last.Equal(at(80)) {
		t.Fatalf("first %v last %v", st.First, st.Last)
	}
}

// A steady stream has no jitter, on either clock, and across the wraps of
// the sequence number and the timestamp.
func TestSteadyStreamPastTheWraps(t *testing.T) {
	tr := New()
	for i := 0; i < 70000; i++ {
		tr.Packet(uint16(65000+i), uint32(4294967000)+uint32(i*960), 48000, at(float64(i)*20), false)
	}
	st := tr.Stats()
	if st.JitterMS != 0 || st.Expected != 70000 || st.Lost != 0 || st.Received != 70000 {
		t.Fatalf("%+v", st)
	}
}

// Dropped, late, duplicated and reordered packets, each counted as what it is.
func TestLossLateReorderDuplicate(t *testing.T) {
	tr := New()
	pkt := func(seq int, played bool) {
		tr.Packet(uint16(seq), uint32(seq*160), 8000, at(float64(seq)*20), played)
	}
	pkt(0, false)
	pkt(1, false)
	// 2 never comes
	pkt(4, false) // 3 and 4 swapped
	pkt(3, false)
	pkt(3, false) // and 3 twice
	pkt(5, false)
	// 6 comes after 7, its place already played
	pkt(7, false)
	pkt(6, true)
	pkt(8, false)
	st := tr.Stats()
	want := Stats{Received: 9, Expected: 9, Lost: 1, Late: 1, Reordered: 2, Duplicated: 1}
	if st.Received != want.Received || st.Expected != want.Expected || st.Lost != want.Lost ||
		st.Late != want.Late || st.Reordered != want.Reordered || st.Duplicated != want.Duplicated {
		t.Fatalf("%+v, want %+v", st, want)
	}
}

// Packets of no sound clock count, but not in the jitter; a change of clock
// starts the differences over.
func TestClocks(t *testing.T) {
	tr := New()
	tr.Packet(1, 0, 8000, at(0), false)
	tr.Packet(2, 0, 0, at(500), false) // a telephone-event, its timestamp the event's
	tr.Packet(3, 160, 8000, at(20), false)
	tr.Packet(4, 999999, 48000, at(40), false) // another clock: no difference across
	tr.Packet(5, 999999+960, 48000, at(60), false)
	st := tr.Stats()
	if st.JitterMS != 0 || st.Received != 5 || st.Lost != 0 {
		t.Fatalf("%+v", st)
	}
}
