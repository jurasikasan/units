package main

import (
	"math"
	"slices"
	"testing"

	"github.com/pion/rtp"
)

// voice makes a sender's packets: 20 ms each, every sample v.
type voice struct {
	ssrc uint32
	seq  uint16
	ts   uint32
	v    int16
}

func flat(v int16) []int16 {
	f := make([]int16, samplesPerFrame)
	for i := range f {
		f[i] = v
	}
	return f
}

func (v *voice) next() *rtp.Packet {
	p := &rtp.Packet{Version: 2, PayloadType: l16PT, SSRC: v.ssrc, SequenceNumber: v.seq, Timestamp: v.ts, Payload: toBE(flat(v.v))}
	v.seq++
	v.ts += samplesPerFrame
	return p
}

// levels is n frames played, each by its one level; a frame that is not level
// fails the test.
func levels(t *testing.T, m *mixer, n int, each func(i int)) []int16 {
	t.Helper()
	var out []int16
	for i := range n {
		if each != nil {
			each(i)
		}
		f := m.next()
		if len(f) != samplesPerFrame || slices.Min(f) != slices.Max(f) {
			t.Fatalf("frame %d is not whole: %d samples, %d..%d", i, len(f), slices.Min(f), slices.Max(f))
		}
		out = append(out, f[0])
	}
	return out
}

func wantLevels(t *testing.T, got []int16, want ...int16) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("played %v, want %v", got, want)
	}
}

// One sender comes out sample for sample, after the jitter buffer; its
// timestamps may wrap.
func TestMixerOneSender(t *testing.T) {
	m := newMixer()
	frames := sineFrames(t, 10)
	for i := range 13 {
		if i < 10 {
			ts := uint32(math.MaxUint32-2*samplesPerFrame) + uint32(i)*samplesPerFrame
			if !m.put(&rtp.Packet{SSRC: 1, Timestamp: ts, Payload: toBE(frames[i])}) {
				t.Fatalf("packet %d not taken", i)
			}
		}
		want := flat(0)
		if i >= 3 {
			want = frames[i-3]
		}
		if got := m.next(); !slices.Equal(got, want) {
			t.Fatalf("frame %d is not what was sent", i)
		}
	}
	if len(m.senders) != 0 {
		t.Fatal("a sender run dry is kept")
	}
}

// Two together: summed, each from when it came; one going leaves the other
// as it was, and it may come back as another SSRC.
func TestMixerSendersComeAndGo(t *testing.T) {
	m := newMixer()
	a, b, b2 := &voice{ssrc: 1, v: 100}, &voice{ssrc: 2, ts: 12345, v: 10}, &voice{ssrc: 3, ts: 99, v: 7}
	got := levels(t, m, 14, func(i int) {
		m.put(a.next())
		if i >= 2 && i < 5 {
			m.put(b.next())
		}
		if i >= 8 {
			m.put(b2.next())
		}
	})
	wantLevels(t, got, 0, 0, 0, 100, 100, 110, 110, 110, 100, 100, 100, 107, 107, 107)
}

// Late within the buffer, out of order, twice: each in its place. Lost: a
// gap, the rest in its place.
func TestMixerJitterAndLoss(t *testing.T) {
	m := newMixer()
	v := &voice{ssrc: 1}
	var p []*rtp.Packet
	for i := range 8 {
		v.v = int16(i + 1)
		p = append(p, v.next())
	}
	at := map[int][]int{0: {0}, 2: {2, 1, 1}, 3: {3}, 4: {5}, 5: {6, 7}} // the fifth never comes
	got := levels(t, m, 12, func(i int) {
		for _, k := range at[i] {
			if !m.put(p[k]) {
				t.Errorf("packet %d not taken", k)
			}
		}
		if i == 6 && m.put(p[0]) {
			t.Error("a packet long played was taken")
		}
	})
	wantLevels(t, got, 0, 0, 0, 1, 2, 3, 4, 0, 6, 7, 8, 0)
}

// A sender that stops and goes on with no gap in its timestamps, or with a
// jump, is heard again from when it came.
func TestMixerASenderAgain(t *testing.T) {
	m := newMixer()
	v := &voice{ssrc: 1, v: 5}
	m.put(v.next())
	wantLevels(t, levels(t, m, 6, nil), 0, 0, 0, 5, 0, 0)
	m.put(v.next())
	wantLevels(t, levels(t, m, 6, nil), 0, 0, 0, 5, 0, 0)
	v.ts += 1 << 30
	m.put(v.next())
	wantLevels(t, levels(t, m, 5, nil), 0, 0, 0, 5, 0)
}

// A burst is kept to the buffer; no more senders than it mixes; the sum
// stays in range; what is not L16 is not taken.
func TestMixerBounds(t *testing.T) {
	m := newMixer()
	v, taken := &voice{ssrc: 1, v: 1}, 0
	for range 50 {
		if m.put(v.next()) {
			taken++
		}
	}
	if taken != (aheadSamples-jitterSamples)/samplesPerFrame {
		t.Fatalf("a burst of 50: %d taken", taken)
	}
	m = newMixer()
	for i := range maxSenders + 1 {
		if ok := m.put((&voice{ssrc: uint32(i), v: math.MaxInt16}).next()); ok != (i < maxSenders) {
			t.Fatalf("sender %d: taken %v", i, ok)
		}
	}
	wantLevels(t, levels(t, m, 4, nil), 0, 0, 0, math.MaxInt16)
	for _, raw := range [][]byte{nil, make([]byte, 3), make([]byte, 2*aheadSamples)} {
		if m.put(&rtp.Packet{SSRC: 9, Payload: raw}) {
			t.Fatalf("%d bytes taken", len(raw))
		}
	}
	if len(m.senders) != 0 {
		t.Fatal("a refused packet left a sender")
	}
}
