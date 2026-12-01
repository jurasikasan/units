package recorder

import (
	"encoding/binary"
	"testing"
)

func TestDecode(t *testing.T) {
	pcm, clock, ok := decode(ptPCMU, make([]byte, 160))
	if !ok || clock != 8000 || len(pcm) != 320 {
		t.Fatalf("PCMU: ok=%v clock=%d len=%d, want 320 samples at 16 kHz of an 8 kHz payload", ok, clock, len(pcm))
	}
	if _, _, ok := decode(ptPCMA, make([]byte, 160)); !ok {
		t.Fatal("PCMA refused")
	}
	l16 := make([]byte, 1920)
	for i := 0; i < 960; i++ {
		binary.BigEndian.PutUint16(l16[2*i:], uint16(int16(300*(i%3)))) // 0, 300, 600 → 300
	}
	pcm, clock, ok = decode(ptL16, l16)
	if !ok || clock != 48000 || len(pcm) != 320 || pcm[0] != 300 {
		t.Fatalf("L16: ok=%v clock=%d len=%d first=%d, want 320 samples averaging to 300", ok, clock, len(pcm), pcm[0])
	}
	for _, pt := range []uint8{13, 101, 111} {
		if _, _, ok := decode(pt, []byte{1, 2, 3, 4}); ok {
			t.Errorf("payload type %d taken, want dropped", pt)
		}
	}
}

func TestPlaceByTimestamp(t *testing.T) {
	s := &source{clock: 8000}
	// 20 ms packets, arriving on time: 320 samples apart at 16 kHz.
	for i, want := range []int64{1000, 1320, 1640} {
		pos, dup := s.place(uint16(10+i), uint32(5000+160*i), int64(1000+320*i))
		if dup || pos != want {
			t.Fatalf("packet %d: pos %d dup %v, want %d", i, pos, dup, want)
		}
	}
	// One lost (seq 13), the next placed by its timestamp: the gap stays silence.
	if pos, _ := s.place(14, 5000+160*4, 1000+320*4+40); pos != 1000+320*4 {
		t.Fatalf("after a loss: pos %d, want %d", pos, 1000+320*4)
	}
	// The lost one arrives late, within the resync window: it goes in its place.
	if pos, dup := s.place(13, 5000+160*3, 1000+320*5); dup || pos != 1000+320*3 {
		t.Fatalf("late packet: pos %d dup %v, want %d", pos, dup, 1000+320*3)
	}
	// A duplicate is dropped.
	if _, dup := s.place(13, 5000+160*3, 1000+320*5); !dup {
		t.Fatal("duplicate not dropped")
	}
}

// A sender that stops without moving its timestamp (a line between utterances)
// is placed again where it is heard.
func TestPlaceResyncsOnPause(t *testing.T) {
	s := &source{clock: 8000}
	s.place(1, 0, 0)
	s.place(2, 160, 320)
	// Two seconds of nothing, the timestamp continuing as if no time passed.
	pos, _ := s.place(3, 320, 2*Rate+640)
	if pos != 2*Rate+640 {
		t.Fatalf("after a pause: pos %d, want the arrival %d", pos, 2*Rate+640)
	}
	// From the new anchor, the clock rules again.
	if pos, _ := s.place(4, 480, 2*Rate+640+330); pos != 2*Rate+640+320 {
		t.Fatalf("after the resync: pos %d, want %d", pos, 2*Rate+640+320)
	}
}

func TestPlaceAcrossWraps(t *testing.T) {
	s := &source{clock: 8000}
	seq, ts := uint16(65534), uint32(0xFFFFFF60) // both a packet from their wrap
	for i := 0; i < 4; i++ {
		pos, dup := s.place(seq, ts, int64(320*i))
		if dup || pos != int64(320*i) {
			t.Fatalf("packet %d (seq %d ts %d): pos %d dup %v, want %d", i, seq, ts, pos, dup, 320*i)
		}
		seq++
		ts += 160
	}
}

func TestTrack(t *testing.T) {
	tr := track{max: 10}
	tr.add(2, []int16{30000, 1})
	tr.add(2, []int16{30000, 1}) // two sources at once add, saturating
	tr.add(8, []int16{5, 5, 5, 5})
	if len(tr.pcm) != 10 || tr.pcm[2] != 32767 || tr.pcm[3] != 2 || tr.pcm[0] != 0 || tr.pcm[9] != 5 {
		t.Fatalf("track %v", tr.pcm)
	}
	tr.add(12, []int16{1}) // past the longest: cut
	if len(tr.pcm) != 10 {
		t.Fatalf("track grew past its max: %d", len(tr.pcm))
	}
	m := mix([][]int16{{1, 2}, {10, 20, 30}}, 4)
	if m[0] != 11 || m[1] != 22 || m[2] != 30 || m[3] != 0 {
		t.Fatalf("mix %v", m)
	}
}

func TestWAV(t *testing.T) {
	b := wav([]int16{1, -1})
	if string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" || len(b) != 48 {
		t.Fatalf("header %q, len %d", b[:12], len(b))
	}
	if binary.LittleEndian.Uint32(b[24:]) != Rate || binary.LittleEndian.Uint16(b[22:]) != 1 {
		t.Fatal("not 16 kHz mono")
	}
	if int16(binary.LittleEndian.Uint16(b[46:])) != -1 {
		t.Fatal("samples not little-endian")
	}
}
