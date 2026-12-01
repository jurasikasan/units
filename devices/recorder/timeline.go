package recorder

import (
	"encoding/binary"

	"github.com/jurasikasan/units/devices/recorder/internal/g711"
)

// Rate is the sample rate of every track and of the mix: 16 kHz mono, 16-bit.
// A phone leg (G.711, 8 kHz) is interpolated up to it, speaking's L16 at 48 kHz
// averaged down to it — the same narrowing hearing does, so what is recorded is
// what hearing heard.
const Rate = 16000

// Resync is how far the RTP clock of a source may drift from the arrival clock
// before the source is placed anew at its arrival: a sender that stopped
// sending without moving its timestamp (a line between utterances), or jumped
// it, is put where it was heard, not where its clock says.
const Resync = Rate / 5 // 200 ms

// Payload types a leg takes (CONTRACT §3): what sip_phone's listen sends and
// what speaking sends. Anything else (RFC 2833 events, comfort noise) is dropped.
const (
	ptPCMU = 0
	ptPCMA = 8
	ptL16  = 96
)

// decode turns one RTP payload into samples at Rate and says the payload's own
// clock rate. ok is false for a payload type the recorder does not take.
func decode(pt uint8, payload []byte) (pcm []int16, clock int, ok bool) {
	switch pt {
	case ptPCMU, ptPCMA:
		dec := g711.Ulaw
		if pt == ptPCMA {
			dec = g711.Alaw
		}
		pcm = make([]int16, 2*len(payload))
		for i, c := range payload {
			s := dec(c)
			next := s
			if i+1 < len(payload) {
				next = dec(payload[i+1])
			}
			pcm[2*i] = s
			pcm[2*i+1] = int16((int32(s) + int32(next)) / 2)
		}
		return pcm, 8000, true
	case ptL16:
		n := len(payload) / 2 / 3
		pcm = make([]int16, n)
		for i := 0; i < n; i++ {
			var sum int32
			for k := 0; k < 3; k++ {
				sum += int32(int16(binary.BigEndian.Uint16(payload[(3*i+k)*2:])))
			}
			pcm[i] = int16(sum / 3)
		}
		return pcm, 48000, true
	}
	return nil, 0, false
}

// source is one SSRC on a leg: where on the session's timeline its packets go.
type source struct {
	clock int // the payload's own clock rate

	started bool
	lastSeq uint16
	seqExt  int64
	lastTS  uint32
	tsExt   int64

	anchorPos int64 // the timeline position (samples at Rate) of anchorTS
	anchorTS  int64 // an extended RTP timestamp

	seen [1024]int64 // extended sequence numbers + 1, by seq mod 1024: duplicates
}

// place says where on the timeline a packet goes: by its RTP timestamp, relative
// to the source's anchor, the anchor set at the first packet's arrival and set
// anew when the two clocks part by more than Resync. dup is true for a packet
// already placed (same extended sequence number).
func (s *source) place(seq uint16, ts uint32, arrival int64) (pos int64, dup bool) {
	if !s.started {
		s.started = true
		s.lastSeq, s.lastTS = seq, ts
		s.anchorPos, s.anchorTS = arrival, 0
		s.seen[0] = 1 // its extended sequence number is 0
		return arrival, false
	}
	seqExt := s.seqExt + int64(int16(seq-s.lastSeq))
	if int16(seq-s.lastSeq) > 0 {
		s.lastSeq, s.seqExt = seq, seqExt
	}
	slot := int(uint64(seqExt) % uint64(len(s.seen)))
	if s.seen[slot] == seqExt+1 {
		return 0, true
	}
	s.seen[slot] = seqExt + 1

	tsExt := s.tsExt + int64(int32(ts-s.lastTS))
	if int32(ts-s.lastTS) > 0 {
		s.lastTS, s.tsExt = ts, tsExt
	}
	pos = s.anchorPos + (tsExt-s.anchorTS)*Rate/int64(s.clock)
	if d := pos - arrival; d > Resync || d < -Resync {
		s.anchorPos, s.anchorTS = arrival, tsExt
		pos = arrival
	}
	if pos < 0 {
		pos = 0
	}
	return pos, false
}

// track is one leg's sound on the session's timeline, every source of the leg
// added into it, saturating.
type track struct {
	pcm []int16
	max int64 // samples at most; what would go past it is cut
}

func (t *track) add(pos int64, s []int16) {
	if pos >= t.max {
		return
	}
	if end := pos + int64(len(s)); end > t.max {
		s = s[:t.max-pos]
	}
	if need := pos + int64(len(s)); need > int64(len(t.pcm)) {
		if need > int64(cap(t.pcm)) {
			grown := make([]int16, need, need+need/2)
			copy(grown, t.pcm)
			t.pcm = grown
		} else {
			t.pcm = t.pcm[:need]
		}
	}
	for i, v := range s {
		t.pcm[pos+int64(i)] = sat(int32(t.pcm[pos+int64(i)]) + int32(v))
	}
}

func sat(v int32) int16 {
	if v > 32767 {
		return 32767
	}
	if v < -32768 {
		return -32768
	}
	return int16(v)
}

// mix adds tracks sample by sample, saturating, over n samples.
func mix(tracks [][]int16, n int) []int16 {
	out := make([]int16, n)
	for _, t := range tracks {
		for i, v := range t {
			out[i] = sat(int32(out[i]) + int32(v))
		}
	}
	return out
}

// padded is pcm lengthened with silence to n samples.
func padded(pcm []int16, n int) []int16 {
	if len(pcm) >= n {
		return pcm
	}
	out := make([]int16, n)
	copy(out, pcm)
	return out
}

// wav is pcm as a RIFF/WAVE file: PCM, mono, 16-bit, Rate.
func wav(pcm []int16) []byte {
	data := len(pcm) * 2
	b := make([]byte, 44+data)
	copy(b[0:], "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+data))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1) // PCM
	binary.LittleEndian.PutUint16(b[22:], 1) // mono
	binary.LittleEndian.PutUint32(b[24:], Rate)
	binary.LittleEndian.PutUint32(b[28:], Rate*2)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(data))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(b[44+2*i:], uint16(v))
	}
	return b
}
