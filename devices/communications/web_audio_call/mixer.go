package main

import (
	"encoding/binary"
	"math"
	"sync"

	"github.com/pion/rtp"
)

// The mixer (CONTRACT §4): several senders on one audio_in, each its own
// SSRC, summed into the one track the browser gets. It is a timeline of
// samples taken off 20 ms at a time by the line's clock (Call.play); a packet
// is laid on it where its RTP timestamp says, from where its sender's sound
// began. A sender is known only while some of its sound waits to be played:
// one that runs dry is forgotten, and whatever it sends next, under this SSRC
// or another, begins anew.
const (
	// jitterSamples is how far ahead a sender's sound is laid when it begins:
	// a packet up to this late still finds its place.
	jitterSamples = 3 * samplesPerFrame
	// aheadSamples is the most of one sender that waits: more is dropped, so
	// a burst does not become a delay.
	aheadSamples = 15 * samplesPerFrame
	// maxSenders is how many are mixed at once; one over it is not heard.
	maxSenders = 16
)

type sender struct {
	buf [aheadSamples]int16 // a ring by position on the timeline; silence where nothing came
	end int64               // the position after the last sample laid
	ts  uint32              // a timestamp of it, and the position that one is at
	at  int64
}

type mixer struct {
	mu      sync.Mutex
	pos     int64 // the next sample to be played
	senders map[uint32]*sender
}

func newMixer() *mixer { return &mixer{senders: map[uint32]*sender{}} }

// put lays one L16 packet on the timeline. false: it was not taken — not
// whole samples, too late, too far ahead, or a sender too many.
func (m *mixer) put(pkt *rtp.Packet) bool {
	n := int64(len(pkt.Payload) / 2)
	if n == 0 || len(pkt.Payload)%2 != 0 || n > aheadSamples-jitterSamples {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.senders[pkt.SSRC]
	if s == nil {
		if len(m.senders) >= maxSenders {
			return false
		}
		s = &sender{ts: pkt.Timestamp, at: m.pos + jitterSamples}
		m.senders[pkt.SSRC] = s
	}
	at := s.at + int64(int32(pkt.Timestamp-s.ts))
	if at < m.pos || at+n > m.pos+aheadSamples {
		return false
	}
	for i := range n {
		s.buf[(at+i)%aheadSamples] = int16(binary.BigEndian.Uint16(pkt.Payload[2*i:]))
	}
	s.ts, s.at, s.end = pkt.Timestamp, at, max(s.end, at+n)
	return true
}

// next is the timeline's next 20 ms: the senders' sum, kept within 16 bits,
// silence where there is none.
func (m *mixer) next() []int16 {
	var sum [samplesPerFrame]int32
	m.mu.Lock()
	for ssrc, s := range m.senders {
		for i := range sum {
			p := &s.buf[(m.pos+int64(i))%aheadSamples]
			sum[i] += int32(*p)
			*p = 0
		}
		if s.end <= m.pos+samplesPerFrame {
			delete(m.senders, ssrc)
		}
	}
	m.pos += samplesPerFrame
	m.mu.Unlock()
	out := make([]int16, samplesPerFrame)
	for i, v := range sum {
		out[i] = int16(min(max(v, math.MinInt16), math.MaxInt16))
	}
	return out
}
