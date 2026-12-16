package tones

import (
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jurasikasan/units/senses/hearing/internal/g711"
	"github.com/jurasikasan/units/senses/hearing/internal/resample"
)

// Every signal here is made in the test: sines, noise, a pulse train
// through formants. No recording of anyone.

var t0 = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// shipped reads a plan the unit ships (../../tone_plans).
func shipped(t testing.TB, name string) *Plan {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "tone_plans", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParsePlan(data)
	if err != nil {
		t.Fatalf("plan %s: %v", name, err)
	}
	return p
}

// gen writes signals at rate into a buffer of float samples.
type gen struct {
	rate float64
	x    []float64
}

func (g *gen) silence(d time.Duration) {
	g.x = append(g.x, make([]float64, int(d.Seconds()*g.rate))...)
}

// tone appends the frequencies sounding together, each at amp, the phase
// running on from the buffer's start as a generator's does.
func (g *gen) tone(hz []float64, amp float64, d time.Duration) {
	n := int(d.Seconds() * g.rate)
	base := len(g.x)
	for i := range n {
		t := float64(base+i) / g.rate
		var v float64
		for _, f := range hz {
			v += amp * math.Sin(2*math.Pi*f*t)
		}
		g.x = append(g.x, v)
	}
}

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

// overALine takes an 8 kHz signal through what a phone line and hearing do
// to it: µ-law out, µ-law in, up to 16 kHz in 20 ms packets.
func overALine(pcm8 []int16) []int16 {
	var r resample.Resampler
	r.SetRate(8000)
	var out []int16
	for i := 0; i < len(pcm8); i += 160 {
		j := min(len(pcm8), i+160)
		dec := make([]int16, j-i)
		for k, s := range pcm8[i:j] {
			dec[k] = g711.Ulaw(ulaw(s))
		}
		out = append(out, r.Push(dec)...)
	}
	return out
}

// detect runs a 16 kHz signal through a detector of plan in 20 ms packets,
// as hearing gives it, then ends the stream.
func detect(plan *Plan, pcm []int16) []Change {
	d := New(plan, Params{})
	var out []Change
	at := t0
	for i := 0; i < len(pcm); i += 320 {
		j := min(len(pcm), i+320)
		out = append(out, d.Push(pcm[i:j], at)...)
		at = at.Add(time.Duration(j-i) * time.Second / Rate)
	}
	return append(out, d.End()...)
}

func names(chs []Change) string {
	var s []string
	for _, c := range chs {
		if c.Ended {
			s = append(s, c.Tone+"]")
		} else {
			s = append(s, "["+c.Tone)
		}
	}
	return strings.Join(s, " ")
}

func mid(lo, hi time.Duration) time.Duration {
	if hi == 0 {
		return lo + 500*time.Millisecond
	}
	return (lo + hi) / 2
}

// play writes tone t of a plan at its nominal cadence: each on and off
// the middle of its range, the whole cadence cycles times (once for a once
// or continuous tone), with lead silence before and tail after.
func play(g *gen, t Tone, cycles int, amp float64, lead, tail time.Duration) {
	g.silence(lead)
	if t.Once || t.Continuous {
		cycles = 1
	}
	for c := range cycles {
		for k, s := range t.Steps {
			g.tone(s.Hz, amp, mid(s.OnMin, s.OnMax))
			last := c == cycles-1 && k == len(t.Steps)-1
			if s.HasOff && !last {
				g.silence(mid(s.OffMin, s.OffMax))
			}
		}
	}
	g.silence(tail)
}

// expectOne checks that chs are exactly tone name recognised and ended.
func expectOne(t *testing.T, chs []Change, name string) Change {
	t.Helper()
	if len(chs) != 2 || chs[0].Ended || !chs[1].Ended || chs[0].Tone != name || chs[1].Tone != name {
		t.Fatalf("heard %q, want [%s %s]", names(chs), name, name)
	}
	return chs[1]
}

func near(a, b, tol time.Duration) bool { return a-b <= tol && b-a <= tol }

// Every tone of every shipped plan, made at its nominal cadence and sent
// over a µ-law line with a little noise, is heard as itself and nothing
// else, with its frequencies, cadence and times as made.
func TestEveryShippedTone(t *testing.T) {
	for _, pn := range []string{"eu", "na"} {
		plan := shipped(t, pn)
		for _, tone := range plan.Tones {
			t.Run(pn+"/"+tone.Name, func(t *testing.T) {
				const cycles = 3
				g := gen{rate: 8000}
				lead := 400 * time.Millisecond
				play(&g, tone, cycles, 3000, lead, time.Second)
				g.noise(30, 7)
				end := expectOne(t, detect(plan, overALine(g.pcm())), tone.Name)
				wantCycles := cycles
				if tone.Once || tone.Continuous {
					wantCycles = 1
				}
				if end.Cycles != wantCycles {
					t.Fatalf("cycles %d, want %d", end.Cycles, wantCycles)
				}
				if !near(end.Start.Sub(t0), lead, 20*time.Millisecond) {
					t.Fatalf("started %v in, want %v", end.Start.Sub(t0), lead)
				}
				total := time.Duration(0)
				for c := range wantCycles {
					for k, s := range tone.Steps {
						total += mid(s.OnMin, s.OnMax)
						if s.HasOff && (c < wantCycles-1 || k < len(tone.Steps)-1) {
							total += mid(s.OffMin, s.OffMax)
						}
					}
				}
				if !near(end.End.Sub(end.Start), total, 30*time.Millisecond) {
					t.Fatalf("lasted %v, want %v", end.End.Sub(end.Start), total)
				}
				for k, s := range tone.Steps {
					m := end.Cadence[k]
					for i, f := range s.Hz {
						if math.Abs(m.Hz[i]-f) > 3 {
							t.Fatalf("step %d heard at %v Hz, made at %v", k+1, m.Hz, s.Hz)
						}
					}
					if !near(m.On, mid(s.OnMin, s.OnMax), 25*time.Millisecond) {
						t.Fatalf("step %d on %v, made %v", k+1, m.On, mid(s.OnMin, s.OnMax))
					}
					offMade := s.HasOff && (wantCycles > 1 || k < len(tone.Steps)-1)
					if m.OffHeard != offMade {
						t.Fatalf("step %d off heard %v, made %v", k+1, m.OffHeard, offMade)
					}
					if offMade && !near(m.Off, mid(s.OffMin, s.OffMax), 25*time.Millisecond) {
						t.Fatalf("step %d off %v, made %v", k+1, m.Off, mid(s.OffMin, s.OffMax))
					}
				}
			})
		}
	}
}

// The same 425 Hz in three cadences is three different tones; the same
// 480+620 Hz in two, two.
func TestCadencesAreNotConfused(t *testing.T) {
	cases := []struct {
		plan    string
		hz      []float64
		on, off time.Duration
		want    string
	}{
		{"eu", []float64{425}, time.Second, 4 * time.Second, "ringback"},
		{"eu", []float64{425}, 500 * time.Millisecond, 500 * time.Millisecond, "busy"},
		{"eu", []float64{425}, 250 * time.Millisecond, 250 * time.Millisecond, "congestion"},
		{"eu", []float64{425}, 200 * time.Millisecond, 300 * time.Millisecond, "congestion"},
		{"eu", []float64{1100}, 500 * time.Millisecond, 3 * time.Second, "fax-cng"},
		{"na", []float64{440, 480}, 2 * time.Second, 4 * time.Second, "ringback"},
		{"na", []float64{480, 620}, 500 * time.Millisecond, 500 * time.Millisecond, "busy"},
		{"na", []float64{480, 620}, 250 * time.Millisecond, 250 * time.Millisecond, "reorder"},
	}
	for _, tc := range cases {
		g := gen{rate: 8000}
		g.silence(200 * time.Millisecond)
		for range 4 {
			g.tone(tc.hz, 3000, tc.on)
			g.silence(tc.off)
		}
		end := expectOne(t, detect(shipped(t, tc.plan), overALine(g.pcm())), tc.want)
		if end.Cycles != 4 {
			t.Fatalf("%s %v %v/%v: %d cycles", tc.plan, tc.hz, tc.on, tc.off, end.Cycles)
		}
	}
}

// A repeating tone is its cadence heard: one burst is not, two are.
func TestOneBurstIsNoCadence(t *testing.T) {
	plan := shipped(t, "eu")
	g := gen{rate: Rate}
	g.silence(100 * time.Millisecond)
	g.tone([]float64{425}, 3000, 500*time.Millisecond)
	g.silence(2 * time.Second)
	if chs := detect(plan, g.pcm()); len(chs) != 0 {
		t.Fatalf("one burst heard as %q", names(chs))
	}
	g.tone([]float64{425}, 3000, 500*time.Millisecond)
	g.silence(500 * time.Millisecond)
	g.tone([]float64{425}, 3000, 500*time.Millisecond)
	expectOne(t, detect(plan, g.pcm()), "busy")
}

// SIT in its ITU-T and its North American frequencies, steps back to back
// or with a short gap, is sit in both shipped plans, and none of its
// steps passes for a beep.
func TestSIT(t *testing.T) {
	variants := []struct {
		hz   [3]float64
		step time.Duration
		gap  time.Duration
	}{
		{[3]float64{950, 1400, 1800}, 330 * time.Millisecond, 0},
		{[3]float64{913.8, 1370.6, 1776.7}, 330 * time.Millisecond, 0},
		{[3]float64{913.8, 1370.6, 1776.7}, 274 * time.Millisecond, 20 * time.Millisecond},
		{[3]float64{985.2, 1428.5, 1776.7}, 380 * time.Millisecond, 0},
	}
	for _, pn := range []string{"eu", "na"} {
		for _, v := range variants {
			if pn == "eu" && v.hz[0] == 985.2 {
				continue // 985.2 Hz is outside ITU-T's 950 ± 50
			}
			g := gen{rate: 8000}
			g.silence(300 * time.Millisecond)
			for _, f := range v.hz {
				g.tone([]float64{f}, 3000, v.step)
				g.silence(v.gap)
			}
			g.silence(time.Second)
			end := expectOne(t, detect(shipped(t, pn), overALine(g.pcm())), "sit")
			for k, f := range v.hz {
				if math.Abs(end.Cadence[k].Hz[0]-f) > 3 {
					t.Fatalf("%s %v: step %d at %v", pn, v.hz, k+1, end.Cadence[k].Hz)
				}
			}
		}
	}
}

// A beep is followed by silence: a beep that runs into another tone is no
// beep.
func TestBeepNeedsSilenceAfter(t *testing.T) {
	plan := shipped(t, "eu")
	g := gen{rate: Rate}
	g.silence(200 * time.Millisecond)
	g.tone([]float64{1000}, 3000, 400*time.Millisecond)
	g.silence(100 * time.Millisecond)
	g.tone([]float64{1400}, 3000, 400*time.Millisecond)
	g.silence(time.Second)
	if chs := detect(plan, g.pcm()); len(chs) != 0 {
		t.Fatalf("heard %q", names(chs))
	}
}

// Every on and off off its nominal length by up to ±60 ms (±150 ms for
// ringback), at random: the cadence is still heard, every cycle of it.
func TestTimingJitter(t *testing.T) {
	plan := shipped(t, "eu")
	rng := rand.New(rand.NewPCG(3, 4))
	jit := func(d, by time.Duration) time.Duration {
		return d + time.Duration((rng.Float64()*2-1)*float64(by))
	}
	cases := []struct {
		name    string
		on, off time.Duration
		by      time.Duration
	}{
		{"busy", 500 * time.Millisecond, 500 * time.Millisecond, 60 * time.Millisecond},
		{"congestion", 250 * time.Millisecond, 250 * time.Millisecond, 40 * time.Millisecond},
		{"ringback", time.Second, 4 * time.Second, 150 * time.Millisecond},
	}
	for _, tc := range cases {
		for seed := range 5 {
			g := gen{rate: 8000}
			g.silence(jit(300*time.Millisecond, 100*time.Millisecond))
			for range 5 {
				g.tone([]float64{425}, 3000, jit(tc.on, tc.by))
				g.silence(jit(tc.off, tc.by))
			}
			end := expectOne(t, detect(plan, overALine(g.pcm())), tc.name)
			if end.Cycles != 5 {
				t.Fatalf("%s #%d: %d cycles", tc.name, seed, end.Cycles)
			}
		}
	}
}

// A packet lost inside a burst is 20 ms of silence (what hearing makes of
// it) or a jump in time: either way the burst is one, the cadence goes on.
func TestALostPacket(t *testing.T) {
	plan := shipped(t, "eu")
	g := gen{rate: Rate}
	g.silence(200 * time.Millisecond)
	for range 4 {
		g.tone([]float64{425}, 3000, 500*time.Millisecond)
		g.silence(500 * time.Millisecond)
	}
	pcm := g.pcm()
	// 20 ms of silence 200 ms into the second burst
	at := int((200*time.Millisecond + time.Second + 200*time.Millisecond).Seconds() * Rate)
	clear(pcm[at : at+320])
	end := expectOne(t, detect(plan, pcm), "busy")
	if end.Cycles != 4 || !near(end.Cadence[0].On, 500*time.Millisecond, 20*time.Millisecond) {
		t.Fatalf("with silence: %d cycles, on %v", end.Cycles, end.Cadence[0].On)
	}

	// the same packet missing from the stream: time jumps 20 ms
	d := New(plan, Params{})
	var chs []Change
	tm := t0
	for i := 0; i < len(pcm); i += 320 {
		j := min(len(pcm), i+320)
		if i == at {
			tm = tm.Add(20 * time.Millisecond)
			continue
		}
		chs = append(chs, d.Push(pcm[i:j], tm)...)
		tm = tm.Add(time.Duration(j-i) * time.Second / Rate)
	}
	chs = append(chs, d.End()...)
	end = expectOne(t, chs, "busy")
	if end.Cycles != 4 {
		t.Fatalf("with a jump: %d cycles", end.Cycles)
	}
}

// A sender that stops sending: the silence is timed by Quiet, and a tone
// whose off has run past its max ends.
func TestQuietEndsATone(t *testing.T) {
	plan := shipped(t, "eu")
	g := gen{rate: Rate}
	for range 3 {
		g.tone([]float64{425}, 3000, 250*time.Millisecond)
		g.silence(250 * time.Millisecond)
	}
	pcm := g.pcm()[:int(1.25*Rate)] // the stream stops as the last burst ends
	d := New(plan, Params{})
	var chs []Change
	for i := 0; i < len(pcm); i += 320 {
		chs = append(chs, d.Push(pcm[i:min(len(pcm), i+320)], t0.Add(time.Duration(i)*time.Second/Rate))...)
	}
	chs = append(chs, d.Quiet(d.Now().Add(100*time.Millisecond))...)
	if names(chs) != "[congestion" {
		t.Fatalf("before the off's max: %q", names(chs))
	}
	chs = append(chs, d.Quiet(d.Now().Add(time.Second))...)
	end := expectOne(t, chs, "congestion")
	if end.Cycles != 3 {
		t.Fatalf("%d cycles", end.Cycles)
	}
}

// voice makes a steady vowel: a pulse train at f0 (every harmonic up to
// 3.6 kHz) through three formant resonances, with a slight vibrato.
func voice(rate, f0 float64, formants [3]float64, amp float64, d time.Duration, seed uint64) []float64 {
	rng := rand.New(rand.NewPCG(seed, 2))
	bw := [3]float64{80, 100, 140}
	gain := func(f float64) float64 {
		g := 1.0
		for i, F := range formants {
			g *= F * F / math.Sqrt((F*F-f*f)*(F*F-f*f)+(bw[i]*f)*(bw[i]*f))
		}
		return g / math.Sqrt(f)
	}
	var hs, amps, phases []float64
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
		jit := 1 + 0.004*math.Sin(2*math.Pi*5*t)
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
	// a first formant on the tones themselves
	"425": {425, 1100, 2400},
	"480": {480, 1000, 2400},
}

// Steady vowels in the cadence of busy and congestion — at every pitch whose
// harmonic falls on a tone of either plan, and every 10 Hz from a deep man's
// to a child's — are no tone. Two bursts and the silence between are a
// cadence heard, so two are enough to be wrongly heard.
func TestVoiceIsNoTone(t *testing.T) {
	var pitches []float64
	for f := 80.0; f <= 320; f += 10 {
		pitches = append(pitches, f)
	}
	for _, f := range []float64{350, 425, 440, 480, 620, 950, 1000, 1100, 1400} {
		for k := 1.0; k <= 8; k++ {
			if f0 := f / k; f0 >= 70 && f0 <= 350 {
				pitches = append(pitches, f0)
			}
		}
	}
	for _, pn := range []string{"eu", "na"} {
		t.Run(pn, func(t *testing.T) {
			t.Parallel()
			plan := shipped(t, pn)
			for name, fm := range vowels {
				for i, f0 := range pitches {
					for _, on := range []time.Duration{300 * time.Millisecond, 500 * time.Millisecond} {
						g := gen{rate: Rate}
						v := voice(Rate, f0, fm, 12000, on, uint64(i))
						g.x = append(g.x, v...)
						g.silence(on)
						g.x = append(g.x, v...)
						g.silence(on)
						if chs := detect(plan, g.pcm()); len(chs) != 0 {
							t.Fatalf("vowel %s at %.2f Hz, %v on/off, heard as %q", name, f0, on, names(chs))
						}
					}
				}
			}
		})
	}
}

// DTMF keys, in runs and one key at a time in the cadence of busy, are no
// call-progress tone.
func TestDTMFIsNoTone(t *testing.T) {
	rows := [4]float64{697, 770, 852, 941}
	cols := [4]float64{1209, 1336, 1477, 1633}
	for _, pn := range []string{"eu", "na"} {
		plan := shipped(t, pn)
		for _, r := range rows {
			for _, c := range cols {
				for _, on := range []time.Duration{80 * time.Millisecond, 250 * time.Millisecond, 500 * time.Millisecond} {
					g := gen{rate: 8000}
					for range 4 {
						g.tone([]float64{r, c}, 4000, on)
						g.silence(on)
					}
					if chs := detect(plan, overALine(g.pcm())); len(chs) != 0 {
						t.Fatalf("%s: key %v+%v, %v on/off, heard as %q", pn, r, c, on, names(chs))
					}
				}
			}
		}
	}
}

func TestNoiseAndSilenceAreNoTone(t *testing.T) {
	plan := shipped(t, "eu")
	for seed := range uint64(3) {
		g := gen{rate: Rate}
		g.silence(6 * time.Second)
		g.noise(3000, seed)
		if chs := detect(plan, g.pcm()); len(chs) != 0 {
			t.Fatalf("noise heard as %q", names(chs))
		}
	}
	g := gen{rate: Rate}
	g.silence(3 * time.Second)
	if chs := detect(plan, g.pcm()); len(chs) != 0 {
		t.Fatalf("silence heard as %q", names(chs))
	}
}

// A tone off its frequency by more than the plan's tolerance is not it; by
// less, it is, and the frequency heard is the one sent.
func TestFrequencyTolerance(t *testing.T) {
	plan := shipped(t, "eu")
	for _, tc := range []struct {
		hz    float64
		heard bool
	}{{425, true}, {412, true}, {438, true}, {395, false}, {460, false}} {
		g := gen{rate: Rate}
		for range 3 {
			g.tone([]float64{tc.hz}, 3000, 500*time.Millisecond)
			g.silence(500 * time.Millisecond)
		}
		chs := detect(plan, g.pcm())
		if (len(chs) > 0) != tc.heard {
			t.Fatalf("%v Hz: heard %q", tc.hz, names(chs))
		}
		if tc.heard && math.Abs(chs[1].Cadence[0].Hz[0]-tc.hz) > 2 {
			t.Fatalf("%v Hz heard at %v", tc.hz, chs[1].Cadence[0].Hz)
		}
	}
}

// A plan may be anything a session needs, and a bad one is refused with a
// reason.
func TestParsePlan(t *testing.T) {
	good := `{"plan": "x", "hz_tolerance": 10, "tones": [
	  {"name": "warble", "cadence": [{"hz": [700], "on_ms": [80, 120], "off_ms": [0, 40]},
	                                 {"hz": [900], "on_ms": [80, 120], "off_ms": [0, 40]}]}]}`
	plan, err := ParsePlan([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	g := gen{rate: Rate}
	for range 4 {
		g.tone([]float64{700}, 3000, 100*time.Millisecond)
		g.tone([]float64{900}, 3000, 100*time.Millisecond)
	}
	g.silence(time.Second)
	if end := expectOne(t, detect(plan, g.pcm()), "warble"); end.Cycles != 4 {
		t.Fatalf("warble: %d cycles", end.Cycles)
	}

	bad := map[string]string{
		"not json":           `{`,
		"no tones":           `{"tones": []}`,
		"unknown field":      `{"tones": [{"name": "a", "hz_tolerance": 10, "cadance": []}]}`,
		"no name":            `{"hz_tolerance": 10, "tones": [{"cadence": [{"hz": [425], "on_ms": [100, 200], "off_ms": [100, 200]}]}]}`,
		"no tolerance":       `{"tones": [{"name": "a", "cadence": [{"hz": [425], "on_ms": [100, 200], "off_ms": [100, 200]}]}]}`,
		"three frequencies":  `{"hz_tolerance": 10, "tones": [{"name": "a", "cadence": [{"hz": [425, 600, 800], "on_ms": [100, 200], "off_ms": [100, 200]}]}]}`,
		"no frequency":       `{"hz_tolerance": 10, "tones": [{"name": "a", "cadence": [{"hz": [], "on_ms": [100, 200], "off_ms": [100, 200]}]}]}`,
		"out of band":        `{"hz_tolerance": 10, "tones": [{"name": "a", "cadence": [{"hz": [5000], "on_ms": [100, 200], "off_ms": [100, 200]}]}]}`,
		"pair too close":     `{"hz_tolerance": 30, "tones": [{"name": "a", "cadence": [{"hz": [440, 480], "on_ms": [100, 200], "off_ms": [100, 200]}]}]}`,
		"no on":              `{"hz_tolerance": 10, "tones": [{"name": "a", "cadence": [{"hz": [425], "off_ms": [100, 200]}]}]}`,
		"on too short":       `{"hz_tolerance": 10, "tones": [{"name": "a", "cadence": [{"hz": [425], "on_ms": [10, 200], "off_ms": [100, 200]}]}]}`,
		"repeating, no off":  `{"hz_tolerance": 10, "tones": [{"name": "a", "cadence": [{"hz": [425], "on_ms": [100, 200]}]}]}`,
		"off unbounded":      `{"hz_tolerance": 10, "tones": [{"name": "a", "cadence": [{"hz": [425], "on_ms": [100, 200], "off_ms": [100, 0]}]}]}`,
		"continuous, steps":  `{"hz_tolerance": 10, "tones": [{"name": "a", "cadence": [{"hz": [425], "on_ms": [100, 0]}, {"hz": [500], "on_ms": [100, 200]}]}]}`,
		"max under min":      `{"hz_tolerance": 10, "tones": [{"name": "a", "cadence": [{"hz": [425], "on_ms": [300, 200], "off_ms": [100, 200]}]}]}`,
		"named twice":        `{"hz_tolerance": 10, "tones": [{"name": "a", "cadence": [{"hz": [425], "on_ms": [100, 200], "off_ms": [100, 200]}]}, {"name": "a", "cadence": [{"hz": [425], "on_ms": [100, 200], "off_ms": [100, 200]}]}]}`,
		"tolerance too wide": `{"hz_tolerance": 500, "tones": [{"name": "a", "cadence": [{"hz": [425], "on_ms": [100, 200], "off_ms": [100, 200]}]}]}`,
	}
	for name, js := range bad {
		if _, err := ParsePlan([]byte(js)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// How long a second of audio takes, so a slow bank shows in the test log.
func BenchmarkSecondOfBusy(b *testing.B) {
	plan := shipped(b, "eu")
	g := gen{rate: Rate}
	for range 2 {
		g.tone([]float64{425}, 3000, 500*time.Millisecond)
		g.silence(500 * time.Millisecond)
	}
	pcm := g.pcm()[:Rate]
	d := New(plan, Params{})
	b.ResetTimer()
	for i := range b.N {
		at := t0.Add(time.Duration(i) * time.Second)
		for j := 0; j < len(pcm); j += 320 {
			d.Push(pcm[j:j+320], at.Add(time.Duration(j)*time.Second/Rate))
		}
	}
}

// A far end's 440+480 Hz whose 480 Hz hovers near MaxTwist, at -9 ± 2 dB
// under the 440, flips frame by frame between the pair and 440 alone. A
// burst of it is still one burst: the same tones are recognised as when
// the 480 Hz sits steadily at -3 dB.
func TestTwistHoveringNearMaxTwist(t *testing.T) {
	na, err := os.ReadFile(filepath.Join("..", "..", "tone_plans", "na.json"))
	if err != nil {
		t.Fatal(err)
	}
	pair := `{"name": "answered", "once": true, "hz_tolerance": 12,
	  "cadence": [{"hz": [440, 480], "on_ms": [650, 2600], "off_ms": [300, 0]}]}`
	src := strings.Replace(string(na), `"tones": [`, `"tones": [`+pair+",", 1)
	plan, err := ParsePlan([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	signal := func(twist func(sec float64) float64) []int16 {
		bursts := []struct {
			on bool
			d  time.Duration
		}{
			{false, 300 * time.Millisecond},
			{true, 1070 * time.Millisecond}, {false, 350 * time.Millisecond},
			{true, 2310 * time.Millisecond}, {false, 340 * time.Millisecond},
			{true, 1220 * time.Millisecond}, {false, 500 * time.Millisecond},
		}
		g := &gen{rate: Rate}
		for _, b := range bursts {
			n := int(b.d.Seconds() * Rate)
			for range n {
				sec := float64(len(g.x)) / Rate
				var v float64
				if b.on {
					v = 6000*math.Sin(2*math.Pi*440*sec) +
						6000*math.Pow(10, twist(sec)/20)*math.Sin(2*math.Pi*480*sec)
				}
				g.x = append(g.x, v)
			}
		}
		g.noise(30, 234)
		return g.pcm()
	}
	steady := detect(plan, signal(func(float64) float64 { return -3 }))
	hover := detect(plan, signal(func(sec float64) float64 { return -9 + 2*math.Sin(2*math.Pi*1.3*sec) }))
	if got, want := names(hover), names(steady); got != want {
		t.Errorf("at -9 ± 2 dB heard %q, at -3 dB %q", got, want)
	}
	if !strings.HasPrefix(names(steady), "[answered answered] [answered answered]") {
		t.Errorf("at -3 dB heard %q, want the first two bursts as answered", names(steady))
	}
}
