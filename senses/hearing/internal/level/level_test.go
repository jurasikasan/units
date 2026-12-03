package level

import (
	"math"
	"slices"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

// sine is dur of a 1 kHz sine at amp, 16 kHz.
func sine(amp float64, dur time.Duration) []int16 {
	n := int(dur * Rate / time.Second)
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(amp * math.Sin(2*math.Pi*1000*float64(i)/Rate))
	}
	return out
}

func zeros(dur time.Duration) []int16 { return make([]int16, int(dur*Rate/time.Second)) }

// feed pushes pcm in 20 ms frames from at, as rtpin would, and returns where
// it ended.
func feed(d *Detector, pcm []int16, at time.Time, out *[]Finding) time.Time {
	for i := 0; i < len(pcm); i += Block {
		j := min(len(pcm), i+Block)
		*out = append(*out, d.Push(pcm[i:j], at)...)
		at = at.Add(time.Duration(j-i) * time.Second / Rate)
	}
	return at
}

// near is a level within 0.15 dB of a hand-computed one: samples truncated
// to integers lose a little.
func near(got, want float64) bool { return math.Abs(got-want) <= 0.15 }

func ms(t time.Time) int64 { return t.Sub(t0).Milliseconds() }

func only(fs []Finding, k Kind) []Finding {
	var out []Finding
	for _, f := range fs {
		if f.Kind == k {
			out = append(out, f)
		}
	}
	return out
}

// Sound, a silence longer than the minimum, sound again: the silence is
// reported when it has lasted the minimum, and ended where the sound came
// back, with its own level; a silence shorter than the minimum is nothing.
func TestSilenceBetweenSound(t *testing.T) {
	d := New(Params{SilenceDBFS: -40, MinSilence: 500 * time.Millisecond, Interval: time.Hour})
	var out []Finding
	at := feed(d, sine(8000, time.Second), t0, &out)
	at = feed(d, sine(100, 300*time.Millisecond), at, &out) // -53 dBFS, but short
	at = feed(d, sine(8000, time.Second), at, &out)
	at = feed(d, sine(100, 1200*time.Millisecond), at, &out)
	feed(d, sine(8000, 500*time.Millisecond), at, &out)
	out = append(out, d.End()...)

	starts, ends := only(out, SilenceStarted), only(out, SilenceEnded)
	if len(starts) != 1 || len(ends) != 1 {
		t.Fatalf("starts %+v ends %+v, want one silence", starts, ends)
	}
	if ms(starts[0].Start) != 2300 || ms(starts[0].End) != 2800 {
		t.Fatalf("silence started %d, reported at %d; want 2300 and 2800", ms(starts[0].Start), ms(starts[0].End))
	}
	if ms(ends[0].Start) != 2300 || ms(ends[0].End) != 3500 {
		t.Fatalf("silence %d..%d, want 2300..3500", ms(ends[0].Start), ms(ends[0].End))
	}
	// a sine of amplitude 100: RMS 70.7, -53.3 dBFS (a little less, its
	// samples truncated to integers); peak 100, -50.3
	if !near(ends[0].LevelDBFS, -53.3) || ends[0].PeakDBFS != -50.3 {
		t.Fatalf("silence level %v peak %v, want -53.3 and -50.3", ends[0].LevelDBFS, ends[0].PeakDBFS)
	}
	// the order: the start before its end
	si, ei := -1, -1
	for i, f := range out {
		switch f.Kind {
		case SilenceStarted:
			si = i
		case SilenceEnded:
			ei = i
		}
	}
	if si > ei {
		t.Fatal("the silence ended before it started")
	}
}

// The threshold is the caller's: the same quiet passage is silence under
// one threshold and sound under another.
func TestTheThresholdIsTheCallers(t *testing.T) {
	for _, tc := range []struct {
		thr     float64
		silence bool
	}{{-40, true}, {-60, false}} {
		d := New(Params{SilenceDBFS: tc.thr, MinSilence: 500 * time.Millisecond})
		var out []Finding
		feed(d, sine(100, time.Second), t0, &out) // -53.3 dBFS
		out = append(out, d.End()...)
		if got := len(only(out, SilenceStarted)) == 1; got != tc.silence {
			t.Fatalf("threshold %v: silence %v, want %v (%+v)", tc.thr, got, tc.silence, out)
		}
	}
}

// The level is reported per window of the interval, on the timeline, with
// its RMS and peak; the last partial window at End.
func TestLevelWindows(t *testing.T) {
	d := New(Params{Interval: 500 * time.Millisecond})
	var out []Finding
	at := feed(d, sine(8000, time.Second), t0, &out)    // -15.2 dBFS RMS, -12.2 peak
	feed(d, sine(1000, 700*time.Millisecond), at, &out) // -33.3, -30.3
	out = append(out, d.End()...)
	lv := only(out, Level)
	want := []struct {
		from, to  int64
		rms, peak float64
	}{{0, 500, -15.2, -12.2}, {500, 1000, -15.2, -12.2}, {1000, 1500, -33.3, -30.3}, {1500, 1700, -33.3, -30.3}}
	if len(lv) != len(want) {
		t.Fatalf("level windows %+v, want %d", lv, len(want))
	}
	for i, w := range want {
		if ms(lv[i].Start) != w.from || ms(lv[i].End) != w.to || !near(lv[i].LevelDBFS, w.rms) || !near(lv[i].PeakDBFS, w.peak) {
			t.Fatalf("window %d: %d..%d %v/%v, want %+v", i, ms(lv[i].Start), ms(lv[i].End), lv[i].LevelDBFS, lv[i].PeakDBFS, w)
		}
	}
	if d := New(Params{}); d.p.SilenceDBFS != DefaultSilenceDBFS || d.p.MinSilence != DefaultMinSilence || d.p.Interval != DefaultInterval {
		t.Fatalf("defaults %+v", d.p)
	}
}

// Digital silence is the floor, not minus infinity.
func TestDigitalSilenceIsTheFloor(t *testing.T) {
	d := New(Params{MinSilence: 100 * time.Millisecond, Interval: time.Hour})
	var out []Finding
	feed(d, zeros(300*time.Millisecond), t0, &out)
	out = append(out, d.End()...)
	ends := only(out, SilenceEnded)
	if len(ends) != 1 || ends[0].LevelDBFS != Floor || ends[0].PeakDBFS != Floor || ms(ends[0].Start) != 0 || ms(ends[0].End) != 300 {
		t.Fatalf("%+v", out)
	}
}

// A sender that suppresses silence sends nothing: a gap on the timeline is
// silence, and no level window is reported for a stretch where nothing at
// all was heard.
func TestAGapIsSilence(t *testing.T) {
	d := New(Params{MinSilence: time.Second, Interval: 500 * time.Millisecond})
	var out []Finding
	at := feed(d, sine(8000, 400*time.Millisecond), t0, &out)
	feed(d, sine(8000, 400*time.Millisecond), at.Add(3*time.Second), &out)
	out = append(out, d.End()...)
	starts, ends := only(out, SilenceStarted), only(out, SilenceEnded)
	if len(starts) != 1 || len(ends) != 1 || ms(ends[0].Start) != 400 || ms(ends[0].End) != 3400 || ends[0].LevelDBFS != Floor {
		t.Fatalf("starts %+v ends %+v", starts, ends)
	}
	// 0..500 heard 400 ms; 500..3000 nothing; 3000..3500 heard the last 100 ms
	var got []int64
	for _, f := range only(out, Level) {
		got = append(got, ms(f.Start), ms(f.End))
	}
	if want := []int64{0, 500, 3000, 3500, 3500, 3800}; !slices.Equal(got, want) {
		t.Fatalf("level windows %v, want %v", got, want)
	}
}

// A sender that stops sending: by the clock, past the minimum, the silence is
// reported; End closes it where the clock got to.
func TestQuietByTheClock(t *testing.T) {
	d := New(Params{MinSilence: time.Second, Interval: time.Hour})
	var out []Finding
	feed(d, sine(8000, 400*time.Millisecond), t0, &out)
	if f := d.Quiet(50 * time.Millisecond); len(f) != 0 {
		t.Fatalf("a sender a few ms past its packet is not quiet: %+v", f)
	}
	if f := d.Quiet(600 * time.Millisecond); len(f) != 0 {
		t.Fatalf("under the minimum: %+v", f)
	}
	f := d.Quiet(1200 * time.Millisecond)
	if len(f) != 1 || f[0].Kind != SilenceStarted || ms(f[0].Start) != 400 {
		t.Fatalf("%+v", f)
	}
	if f := d.Quiet(1400 * time.Millisecond); len(f) != 0 {
		t.Fatalf("reported twice: %+v", f)
	}
	out = d.End()
	ends := only(out, SilenceEnded)
	if len(ends) != 1 || ms(ends[0].End) != 1800 {
		t.Fatalf("%+v", out)
	}
}

// Nothing heard, nothing found.
func TestNothingHeard(t *testing.T) {
	d := New(Params{})
	if f := append(d.Quiet(time.Hour), d.End()...); len(f) != 0 {
		t.Fatalf("%+v", f)
	}
}
