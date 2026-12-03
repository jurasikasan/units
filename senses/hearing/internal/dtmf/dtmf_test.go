package dtmf

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/jurasikasan/units/senses/hearing/internal/g711"
	"github.com/jurasikasan/units/senses/hearing/internal/resample"
)

// Every signal here is made in the test: sines, noise, a pulse train
// through formants. No recording of anyone.

var t0 = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// gen writes signals at rate into a buffer of float samples.
type gen struct {
	rate float64
	x    []float64
}

func (g *gen) silence(d time.Duration) {
	g.x = append(g.x, make([]float64, int(d.Seconds()*g.rate))...)
}

// tone appends a dual tone, each sine at its own amplitude.
func (g *gen) tone(row, col, aRow, aCol float64, d time.Duration) {
	n := int(d.Seconds() * g.rate)
	base := len(g.x)
	for i := range n {
		t := float64(base+i) / g.rate
		g.x = append(g.x, aRow*math.Sin(2*math.Pi*row*t)+aCol*math.Sin(2*math.Pi*col*t))
	}
}

func (g *gen) key(t *testing.T, k byte, amp float64, d time.Duration) {
	t.Helper()
	r, c, ok := Freqs(k)
	if !ok {
		t.Fatalf("no key %q", k)
	}
	g.tone(r, c, amp, amp, d)
}

// noise adds white Gaussian noise of rms over everything so far.
func (g *gen) noise(rms float64, seed uint64) {
	rng := rand.New(rand.NewPCG(seed, 1))
	for i := range g.x {
		g.x[i] += rng.NormFloat64() * rms
	}
}

func (g *gen) pcm() []int16 {
	out := make([]int16, len(g.x))
	for i, v := range g.x {
		out[i] = int16(max(-32768, min(32767, math.Round(v))))
	}
	return out
}

// detect runs a 16 kHz signal through a detector in 20 ms packets, as hearing
// gives it, and returns the beginnings and the endings.
func detect(p Params, pcm []int16) (began, ended []Change) {
	d := New(p)
	at := t0
	collect := func(chs []Change) {
		for _, c := range chs {
			if c.Ended {
				ended = append(ended, c)
			} else {
				began = append(began, c)
			}
		}
	}
	for i := 0; i < len(pcm); i += 320 {
		j := min(len(pcm), i+320)
		collect(d.Push(pcm[i:j], at))
		at = at.Add(time.Duration(j-i) * time.Second / Rate)
	}
	collect(d.End())
	return began, ended
}

func digits(chs []Change) string {
	var b strings.Builder
	for _, c := range chs {
		b.WriteByte(c.Digit)
	}
	return b.String()
}

const allKeys = "123A456B789C*0#D"

// ulaw encodes one sample as G.711 µ-law, the line's way (ITU-T G.711).
func ulaw(s int16) byte {
	const bias, clip = 0x84, 32635
	v := int(s)
	sign := 0
	if v < 0 {
		v, sign = -v, 0x80
	}
	v = min(v, clip) + bias
	exp := 7
	for mask := 0x4000; v&mask == 0 && exp > 0; mask >>= 1 {
		exp--
	}
	mant := (v >> (exp + 3)) & 0x0F
	return ^byte(sign | exp<<4 | mant)
}

// overALine takes an 8 kHz signal through what a phone line and hearing do to
// it: µ-law out, µ-law in, up to 16 kHz.
func overALine(pcm8 []int16) []int16 {
	var r resample.Resampler
	r.SetRate(8000)
	dec := make([]int16, len(pcm8))
	for i, s := range pcm8 {
		dec[i] = g711.Ulaw(ulaw(s))
	}
	return r.Push(dec)
}

func TestEveryKey(t *testing.T) {
	for _, k := range []byte(allKeys) {
		g := gen{rate: Rate}
		g.silence(100 * time.Millisecond)
		g.key(t, k, 6000, 60*time.Millisecond)
		g.silence(100 * time.Millisecond)
		began, ended := detect(Params{}, g.pcm())
		if digits(began) != string(k) || digits(ended) != string(k) {
			t.Fatalf("key %c: began %q ended %q", k, digits(began), digits(ended))
		}
		start := t0.Add(100 * time.Millisecond)
		if dt := began[0].Start.Sub(start); dt < -10*time.Millisecond || dt > 10*time.Millisecond {
			t.Fatalf("key %c started %v off its tone", k, dt)
		}
		end := start.Add(60 * time.Millisecond)
		if dt := ended[0].End.Sub(end); dt < -10*time.Millisecond || dt > 10*time.Millisecond {
			t.Fatalf("key %c ended %v off its tone", k, dt)
		}
	}
}

func TestEveryKeyOverALine(t *testing.T) {
	for _, k := range []byte(allKeys) {
		g := gen{rate: 8000}
		g.silence(80 * time.Millisecond)
		g.key(t, k, 4000, 50*time.Millisecond)
		g.silence(80 * time.Millisecond)
		g.noise(150, uint64(k))
		began, _ := detect(Params{}, overALine(g.pcm()))
		if digits(began) != string(k) {
			t.Fatalf("key %c over µ-law: %q", k, digits(began))
		}
	}
}

func TestEveryKeyInNoise(t *testing.T) {
	for _, k := range []byte(allKeys) {
		g := gen{rate: Rate}
		g.silence(100 * time.Millisecond)
		g.key(t, k, 3000, 60*time.Millisecond)
		g.silence(100 * time.Millisecond)
		// Each tone 3000 peak, noise 600 rms: 11 dB under the pair.
		g.noise(600, uint64(k))
		began, _ := detect(Params{}, g.pcm())
		if digits(began) != string(k) {
			t.Fatalf("key %c in noise: %q", k, digits(began))
		}
	}
}

func TestTwist(t *testing.T) {
	db := func(x float64) float64 { return math.Pow(10, x/20) }
	cases := []struct {
		name  string
		rowDB float64 // the row over the column
		heard bool
	}{
		{"level", 0, true},
		{"normal 6 dB", 6, true},
		{"reverse 3 dB", -3, true},
		{"normal 11 dB", 11, false},
		{"reverse 7 dB", -7, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range []byte(allKeys) {
				r, c, _ := Freqs(k)
				g := gen{rate: Rate}
				g.silence(50 * time.Millisecond)
				aCol := 3000.0
				g.tone(r, c, aCol*db(tc.rowDB), aCol, 60*time.Millisecond)
				g.silence(50 * time.Millisecond)
				began, _ := detect(Params{}, g.pcm())
				if got := digits(began) == string(k); got != tc.heard {
					t.Fatalf("key %c, row %+.0f dB: heard %q, want heard=%v", k, tc.rowDB, digits(began), tc.heard)
				}
			}
		})
	}
}

func TestOffFrequencyWithinTolerance(t *testing.T) {
	// Q.24: ±1.5% must be taken.
	for _, dev := range []float64{-0.015, 0.015} {
		for _, k := range []byte(allKeys) {
			r, c, _ := Freqs(k)
			g := gen{rate: Rate}
			g.silence(50 * time.Millisecond)
			g.tone(r*(1+dev), c*(1+dev), 4000, 4000, 60*time.Millisecond)
			g.silence(50 * time.Millisecond)
			if began, _ := detect(Params{}, g.pcm()); digits(began) != string(k) {
				t.Fatalf("key %c at %+.1f%%: %q", k, dev*100, digits(began))
			}
		}
	}
}

func TestTooShortIsNoDigit(t *testing.T) {
	for _, d := range []time.Duration{10 * time.Millisecond, 20 * time.Millisecond} {
		for _, k := range []byte(allKeys) {
			// at every phase against the blocks
			for off := range 10 {
				g := gen{rate: Rate}
				g.silence(time.Duration(50+off) * time.Millisecond)
				g.key(t, k, 6000, d)
				g.silence(100 * time.Millisecond)
				if began, _ := detect(Params{}, g.pcm()); len(began) != 0 {
					t.Fatalf("a %v tone of %c (offset %d ms) was a digit: %q", d, k, off, digits(began))
				}
			}
		}
	}
	// and the shortest Q.24 says must be taken is
	for _, k := range []byte(allKeys) {
		for off := range 10 {
			g := gen{rate: Rate}
			g.silence(time.Duration(50+off) * time.Millisecond)
			g.key(t, k, 6000, 40*time.Millisecond)
			g.silence(100 * time.Millisecond)
			if began, _ := detect(Params{}, g.pcm()); digits(began) != string(k) {
				t.Fatalf("a 40 ms tone of %c (offset %d ms): %q", k, off, digits(began))
			}
		}
	}
}

func TestSequenceInOrder(t *testing.T) {
	g := gen{rate: Rate}
	g.silence(200 * time.Millisecond)
	for _, k := range []byte("1234#") {
		g.key(t, k, 5000, 70*time.Millisecond)
		g.silence(60 * time.Millisecond)
	}
	g.noise(200, 7)
	began, ended := detect(Params{}, g.pcm())
	if digits(began) != "1234#" || digits(ended) != "1234#" {
		t.Fatalf("began %q ended %q, want 1234#", digits(began), digits(ended))
	}
	for i := 1; i < len(began); i++ {
		if !began[i].Start.After(ended[i-1].End) {
			t.Fatalf("digit %d starts before the one before it ended", i)
		}
	}
}

func TestSameKeyTwiceNeedsAPause(t *testing.T) {
	press := func(off, gap time.Duration) string {
		g := gen{rate: Rate}
		g.silence(50*time.Millisecond + off)
		g.key(t, '5', 5000, 60*time.Millisecond)
		g.silence(gap)
		g.key(t, '5', 5000, 60*time.Millisecond)
		g.silence(50 * time.Millisecond)
		began, _ := detect(Params{}, g.pcm())
		return digits(began)
	}
	for i := range 10 {
		off := time.Duration(i) * time.Millisecond
		// A 40 ms pause parts two presses of one key...
		if got := press(off, 40*time.Millisecond); got != "55" {
			t.Fatalf("two presses 40 ms apart (offset %v): %q", off, got)
		}
		// ...a 20 ms dropout inside one press does not.
		if got := press(off, 20*time.Millisecond); got != "5" {
			t.Fatalf("one press with a 20 ms dropout (offset %v): %q", off, got)
		}
	}
}

func TestAGapInTimeEndsTheTone(t *testing.T) {
	// A sender that suppresses silence: the tone's packets, then nothing for
	// a while, then the next packet much later.
	g := gen{rate: Rate}
	g.key(t, '7', 5000, 80*time.Millisecond)
	d := New(Params{})
	began := d.Push(g.pcm(), t0)
	ended := d.Push(make([]int16, 320), t0.Add(2*time.Second))
	if digits(began) != "7" || len(ended) != 1 || !ended[0].Ended {
		t.Fatalf("began %+v ended %+v", began, ended)
	}
	if ended[0].End.After(t0.Add(90 * time.Millisecond)) {
		t.Fatalf("the tone ended at %v, after its last sample", ended[0].End.Sub(t0))
	}
}

// voice makes a steady vowel: a pulse train at f0 (every harmonic up to
// 3.6 kHz) through three formant resonances, with some jitter and shimmer.
// It is the talk-off case: a voice whose harmonics may sit on a row and a
// column at once.
func voice(rate, f0 float64, formants [3]float64, amp float64, d time.Duration, seed uint64) []float64 {
	rng := rand.New(rand.NewPCG(seed, 2))
	bw := [3]float64{80, 100, 140}
	gain := func(f float64) float64 {
		g := 1.0
		for i, F := range formants {
			g *= F * F / math.Sqrt((F*F-f*f)*(F*F-f*f)+(bw[i]*f)*(bw[i]*f))
		}
		return g / math.Sqrt(f) // the glottal source falls with frequency
	}
	var hs []float64
	var amps, phases []float64
	for f := f0; f < 3600; f += f0 {
		hs = append(hs, f)
		amps = append(amps, gain(f))
		phases = append(phases, rng.Float64()*2*math.Pi)
	}
	var peak float64
	for _, a := range amps {
		peak += a
	}
	n := int(d.Seconds() * rate)
	out := make([]float64, n)
	for i := range n {
		t := float64(i) / rate
		jit := 1 + 0.004*math.Sin(2*math.Pi*5*t) // vibrato
		var v float64
		for k, f := range hs {
			v += amps[k] * math.Sin(2*math.Pi*f*jit*t+phases[k])
		}
		out[i] = amp * v / peak
	}
	return out
}

var vowels = map[string][3]float64{
	"a": {730, 1090, 2440},
	"e": {530, 1840, 2480},
	"i": {270, 2290, 3010},
	"o": {570, 840, 2410},
	"u": {300, 870, 2240},
}

func TestVoiceIsNoDigit(t *testing.T) {
	// Every 2 Hz of pitch from a deep man's to a child's, every vowel, plus
	// pitches whose harmonics fall on a row and a column at once (174.25 Hz:
	// the 4th on 697, the 7th by 1209, the key '1').
	var pitches []float64
	for f := 80.0; f <= 320; f += 2 {
		pitches = append(pitches, f)
	}
	for _, r := range Rows {
		for _, c := range Cols {
			for k := 2.0; k <= 8; k++ {
				if f0 := r / k; f0 >= 70 && f0 <= 350 {
					pitches = append(pitches, f0)
				}
				if f0 := c / k; f0 >= 70 && f0 <= 350 {
					pitches = append(pitches, f0)
				}
			}
		}
	}
	for name, fm := range vowels {
		for i, f0 := range pitches {
			g := gen{rate: Rate, x: voice(Rate, f0, fm, 12000, 300*time.Millisecond, uint64(i))}
			if began, _ := detect(Params{}, g.pcm()); len(began) != 0 {
				t.Fatalf("vowel %s at %.2f Hz read as %q", name, f0, digits(began))
			}
		}
	}
}

func TestVoiceOverALineIsNoDigit(t *testing.T) {
	for name, fm := range vowels {
		for i, f0 := range []float64{100, 120, 174.25, 201.5, 232.33, 241.8} {
			g := gen{rate: 8000, x: voice(8000, f0, fm, 12000, 300*time.Millisecond, uint64(i))}
			if began, _ := detect(Params{}, overALine(g.pcm())); len(began) != 0 {
				t.Fatalf("vowel %s at %.2f Hz over µ-law read as %q", name, f0, digits(began))
			}
		}
	}
}

func TestNoiseAndSilenceAreNoDigit(t *testing.T) {
	for seed := range uint64(5) {
		g := gen{rate: Rate}
		g.silence(2 * time.Second)
		g.noise(3000, seed)
		if began, _ := detect(Params{}, g.pcm()); len(began) != 0 {
			t.Fatalf("noise read as %q", digits(began))
		}
	}
	g := gen{rate: Rate}
	g.silence(time.Second)
	if began, _ := detect(Params{}, g.pcm()); len(began) != 0 {
		t.Fatalf("silence read as %q", digits(began))
	}
}

func TestQuietToneIsNoDigit(t *testing.T) {
	g := gen{rate: Rate}
	g.silence(50 * time.Millisecond)
	g.key(t, '9', 200, 80*time.Millisecond) // under MinAmplitude
	g.silence(50 * time.Millisecond)
	if began, _ := detect(Params{}, g.pcm()); len(began) != 0 {
		t.Fatalf("a tone at -44 dBFS read as %q", digits(began))
	}
}
