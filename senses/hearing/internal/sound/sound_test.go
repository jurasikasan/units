package sound

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

func at(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }

func TestWindowsCutOnTheTimeline(t *testing.T) {
	w := NewWindows(time.Second)
	var got []Window
	// 2.5 s in 20 ms pushes: two whole windows, half a window waiting
	for i := 0; i < 125; i++ {
		got = append(got, w.Push(make([]int16, 320), at(20*i))...)
	}
	if len(got) != 2 || got[0].Start != at(0) || got[0].End != at(1000) || got[1].Start != at(1000) || len(got[1].Samples) != 16000 {
		t.Fatalf("windows %v", times(got))
	}
	// the rest is half a window: scored at flush
	if f := w.Flush(); len(f) != 1 || f[0].Start != at(2000) || f[0].End != at(2500) {
		t.Fatalf("flush %v", times(f))
	}
	if f := w.Flush(); f != nil {
		t.Fatalf("second flush %v", times(f))
	}
}

func TestWindowsGapEndsTheWindow(t *testing.T) {
	w := NewWindows(time.Second)
	var got []Window
	for i := 0; i < 30; i++ { // 600 ms
		got = append(got, w.Push(make([]int16, 320), at(20*i))...)
	}
	// nothing sent for 2 s, then sound again: the 600 ms is a window of its own
	got = append(got, w.Push(make([]int16, 320), at(2600))...)
	if len(got) != 1 || got[0].Start != at(0) || got[0].End != at(600) {
		t.Fatalf("windows %v", times(got))
	}
	for i := 1; i < 50; i++ {
		got = append(got, w.Push(make([]int16, 320), at(2600+20*i))...)
	}
	if len(got) != 2 || got[1].Start != at(2600) || got[1].End != at(3600) {
		t.Fatalf("windows %v", times(got))
	}
}

func TestWindowsShortRestIsDropped(t *testing.T) {
	w := NewWindows(time.Second)
	w.Push(make([]int16, 7000), at(0))
	if f := w.Flush(); f != nil {
		t.Fatalf("under half a window was scored: %v", times(f))
	}
}

func times(ws []Window) [][2]time.Duration {
	var out [][2]time.Duration
	for _, w := range ws {
		out = append(out, [2]time.Duration{w.Start.Sub(t0), w.End.Sub(t0)})
	}
	return out
}

func TestSpans(t *testing.T) {
	s := NewSpans(0.3, time.Second)
	win := func(i int, sc ...Score) []Finding { return s.Window(at(2000*i), at(2000*i+2000), sc) }
	// music starts, speech joins, music stops, speech goes on to the end
	f := win(0, Score{"Music", 0.7}, Score{"Speech", 0.2})
	if len(f) != 1 || f[0].Kind != Started || f[0].Class != "Music" || f[0].Score != 0.7 || f[0].Start != at(0) {
		t.Fatalf("window 0: %+v", f)
	}
	f = win(1, Score{"Music", 0.5}, Score{"Speech", 0.4})
	if len(f) != 1 || f[0].Class != "Speech" || f[0].Kind != Started || f[0].Start != at(2000) {
		t.Fatalf("window 1: %+v", f)
	}
	f = win(2, Score{"Speech", 0.6}, Score{"Music", 0.29})
	if len(f) != 1 || f[0].Kind != Ended || f[0].Class != "Music" || f[0].Start != at(0) || f[0].End != at(4000) ||
		f[0].Windows != 2 || f[0].Peak != 0.7 || f[0].Score < 0.599 || f[0].Score > 0.601 {
		t.Fatalf("window 2: %+v", f)
	}
	f = s.End()
	if len(f) != 1 || f[0].Class != "Speech" || f[0].End != at(6000) || f[0].Windows != 2 || f[0].Score != 0.5 {
		t.Fatalf("end: %+v", f)
	}
	if f := s.End(); len(f) != 0 {
		t.Fatalf("a second end: %+v", f)
	}
}

func TestSpansGapEndsThem(t *testing.T) {
	s := NewSpans(0.3, time.Second)
	s.Window(at(0), at(2000), []Score{{"Music", 0.8}})
	// next window 3 s later: the music span ended at 2 s, a new one begins
	f := s.Window(at(5000), at(7000), []Score{{"Music", 0.8}})
	if len(f) != 2 || f[0].Kind != Ended || f[0].End != at(2000) || f[1].Kind != Started || f[1].Start != at(5000) {
		t.Fatalf("%+v", f)
	}
}
