// Package tones finds call-progress and signalling tones (ringback, busy,
// special information, a beep, fax) in 16 kHz mono audio, by a plan given
// to it: what the tones are is data (plan.go), never this package's.
// It knows samples and times only: no session, no events, no I/O.
//
// Two stages:
//
//  1. Segments. Every 10 ms frame is labelled by the 64 ms Hann-windowed
//     block centred on it, run through a bank of Goertzel filters over the
//     plan's frequencies only: a grid every 7.8 Hz across each frequency's
//     tolerance (and a bin beyond it). A block holds a tone when one or two
//     peaks of the grid — true peaks, not a band's edge — each at least
//     MinAmplitude, within MaxTwist of each other and each within
//     tolerance of a plan frequency, hold ToneToTotal of the block's energy;
//     their frequencies are read between grid points (a parabola through
//     the log powers). The frame itself must carry sound (FrameShare of the
//     block's tone power), so edges are told to the frame. Frames with the
//     same frequencies (within JoinHz) make a segment; a dropout of up to
//     MaxDropout (a lost packet is 20 ms) does not part one, and other
//     frequencies take over only after Confirm frames, so a stray frame does
//     not either.
//
//  2. Cadence. Segments are matched against every tone of the plan at once:
//     each step's frequencies within the tone's tolerance, its on and the
//     off after it within their ranges. A repeating tone is recognised once
//     its whole cadence and the first step again have been heard (on, off,
//     on for a one-step tone): a cadence is what repeats, and a single burst
//     of a voice is not one. A once tone (SIT, a beep) is recognised when its
//     last step ends and the silence after it, if the plan asks for some, has
//     lasted. A continuous tone is recognised once it has sounded its
//     minimum. A recognised tone ends when the cadence breaks: a silence past
//     the off's max, a segment that does not fit, or the stream's end.
//
// What does not fit any tone of the plan is not reported: the detector looks
// only where the plan says, so it has no "unknown tone" to tell of.
package tones

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// Rate is the sample rate the detector works at.
const Rate = 16000

// Hop is one frame: 10 ms.
const Hop = 160

// Block is the analysis block: 64 ms, 15.6 Hz bins, so the North American
// pairs 40 Hz apart (440 and 480 Hz) are told apart.
const Block = 1024

const binHz = float64(Rate) / Block

// Params are the detector's guards. Zero fields take the defaults.
type Params struct {
	MinAmplitude float64       // each tone's peak amplitude, int16 scale; default 150 (≈ -47 dBFS)
	ToneToTotal  float64       // share of a block's energy the tones must hold; default 0.85
	MaxTwist     float64       // dB two tones of a pair may differ by; default 10
	Harmonic     float64       // dB an octave below and above a tone must be under it; default 10
	FrameShare   float64       // a frame's energy against its block's tones; default 0.2
	JoinHz       float64       // a frame within this of a segment continues it; default 25
	MaxDropout   time.Duration // a dropout this long does not part a segment; default 60 ms
	Confirm      int           // frames of other frequencies that end a segment; default 3
}

func (p Params) withDefaults() Params {
	def := func(v *float64, d float64) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&p.MinAmplitude, 150)
	def(&p.ToneToTotal, 0.85)
	def(&p.MaxTwist, 10)
	def(&p.Harmonic, 20)
	def(&p.FrameShare, 0.2)
	def(&p.JoinHz, 25)
	if p.MaxDropout <= 0 {
		p.MaxDropout = 60 * time.Millisecond
	}
	if p.Confirm <= 0 {
		p.Confirm = 3
	}
	return p
}

// Measure is what was measured of one step of a tone: its frequencies and
// its on and off, averaged over every time it was heard. Off is 0 with
// OffHeard false when no off of the step was measured (the tone ended there).
type Measure struct {
	Hz       []float64
	On, Off  time.Duration
	OffHeard bool
}

// Change is a tone recognised or ended.
type Change struct {
	Tone  string // the plan's name for it
	Index int    // its index in the plan
	// Start is when its first burst began; End when its last burst ended
	// (on a beginning, so far).
	Start, End time.Time
	Ended      bool
	// Cadence and Cycles are on an ending: each step measured, and how many
	// times the whole cadence was heard.
	Cadence []Measure
	Cycles  int
}

// Detector finds the tones of one plan in one stream. It is not safe for
// concurrent use.
type Detector struct {
	p    Params
	plan *Plan

	bands  []band
	window [Block]float64
	sumW2  float64
	minPow float64
	twist  float64
	harm   float64
	pairs  [][2]planHz // the pairs of frequencies the plan has
	x      [Block]float64

	buf      []int16
	bufStart time.Time // the time of buf[0]
	pos      int       // the next frame to label starts at buf[pos]
	next     time.Time // the time after the last sample pushed
	heard    time.Time // the end of the last frame labelled
	started  bool

	seg      *segment  // sounding now
	lastEnd  time.Time // the end of the segment before
	loudFrom time.Time // the start of the frames carrying sound up to now; zero for none
	pending  *segment  // other frequencies, not yet confirmed

	cands []*cand // per tone of the plan
}

// band is a stretch of the spectrum the plan asks about, probed on a grid.
type band struct {
	hz    []float64 // the grid
	coef  []float64
	plan  []planHz // the plan's frequencies inside it
	power []float64
}

type planHz struct{ hz, tol float64 }

type peak struct{ hz, pow float64 }

// segment is a run of frames with the same frequencies. A pair whose
// weaker tone hovers near MaxTwist is labelled now the pair, now its
// stronger tone alone: a frame of one frequency of the segment's pair, or of
// a pair one of whose frequencies is the segment's one, continues it, so
// such a burst stays one. Each frequency is averaged over the frames that
// had it; the segment is the pair once Confirm of its frames were, or all.
type segment struct {
	sum        [2]float64 // per frequency, ascending
	cnt        [2]int     // frames that had it
	k          int        // frequencies seen: 1 or 2
	n, pairs   int        // frames, and those that were the pair
	confirm    int
	efSum      float64   // the labelled frames' energy
	start, end time.Time // first sounding frame's start, last one's end
	heard      time.Time // the last labelled frame's end
}

func (s *segment) mean(i int) float64 { return s.sum[i] / float64(s.cnt[i]) }

func (s *segment) hz() []float64 {
	if s.k == 2 && (s.pairs >= s.confirm || s.pairs == s.n) {
		return []float64{s.mean(0), s.mean(1)}
	}
	i := 0
	if s.k == 2 && s.cnt[1] > s.cnt[0] {
		i = 1
	}
	return []float64{s.mean(i)}
}

// match says which of the segment's frequencies each of hz is (-1: none).
func (s *segment) match(hz []float64, join float64) (m [2]int) {
	for j, f := range hz {
		m[j] = -1
		for i := range s.k {
			if math.Abs(f-s.mean(i)) <= join {
				m[j] = i
			}
		}
	}
	return m
}

func (s *segment) fits(hz []float64, join float64) bool {
	m := s.match(hz, join)
	switch {
	case len(hz) == 1:
		return m[0] >= 0
	case s.k == 2:
		return m[0] == 0 && m[1] == 1
	default: // a pair over one frequency: one of them is it
		return (m[0] == 0) != (m[1] == 0)
	}
}

// add takes a frame of hz, which fits the segment (or starts it).
func (s *segment) add(hz []float64, ef float64, end time.Time, join float64) {
	if s.n == 0 {
		s.k = len(hz)
		copy(s.sum[:], hz)
		for i := range hz {
			s.cnt[i] = 1
		}
	} else {
		m := s.match(hz, join)
		if len(hz) == 2 && s.k == 1 {
			// The pair's other frequency joins. hz is ascending: when the
			// segment's frequency is the pair's higher one, the other goes
			// below it.
			if m[1] == 0 {
				s.sum[1], s.cnt[1] = s.sum[0], s.cnt[0]
				s.sum[0], s.cnt[0] = 0, 0
			}
			s.k, m = 2, [2]int{0, 1}
		}
		for j, f := range hz {
			s.sum[m[j]] += f
			s.cnt[m[j]]++
		}
	}
	if len(hz) == 2 {
		s.pairs++
	}
	s.n++
	s.efSum += ef
	s.end, s.heard = end, end
}

func (s *segment) level() float64 { return s.efSum / float64(s.n) }

// New makes a detector of plan's tones with p's guards.
func New(plan *Plan, p Params) *Detector {
	p = p.withDefaults()
	d := &Detector{p: p, plan: plan, cands: make([]*cand, len(plan.Tones))}
	for i := range Block {
		w := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/Block)
		d.window[i] = w
		d.sumW2 += w * w
	}
	d.minPow = p.MinAmplitude * p.MinAmplitude / 2 // a sine's mean square
	d.twist = math.Pow(10, p.MaxTwist/10)
	d.harm = math.Pow(10, p.Harmonic/10)
	for _, t := range plan.Tones {
		for _, s := range t.Steps {
			if len(s.Hz) == 2 {
				d.pairs = append(d.pairs, [2]planHz{{s.Hz[0], t.Tol}, {s.Hz[1], t.Tol}})
			}
		}
	}
	// One band per plan frequency, a bin beyond its tolerance either side so
	// a tone at the very edge is still a peak; overlapping bands merge.
	type span struct {
		lo, hi float64
		plan   []planHz
	}
	var spans []span
	for _, t := range plan.Tones {
		for _, s := range t.Steps {
			for _, f := range s.Hz {
				sp := span{f - t.Tol - binHz, f + t.Tol + binHz, []planHz{{f, t.Tol}}}
				for i := 0; i < len(spans); {
					o := spans[i]
					if o.hi < sp.lo || sp.hi < o.lo {
						i++
						continue
					}
					sp.lo, sp.hi = min(sp.lo, o.lo), max(sp.hi, o.hi)
					sp.plan = append(sp.plan, o.plan...)
					spans = append(spans[:i], spans[i+1:]...)
				}
				spans = append(spans, sp)
			}
		}
	}
	step := binHz / 2
	for _, sp := range spans {
		b := band{plan: sp.plan}
		for f := sp.lo; f <= sp.hi+step/2; f += step {
			b.hz = append(b.hz, f)
			b.coef = append(b.coef, 2*math.Cos(2*math.Pi*f/Rate))
		}
		b.power = make([]float64, len(b.hz))
		d.bands = append(d.bands, b)
	}
	return d
}

// frameDur is one frame's length.
const frameDur = time.Second * Hop / Rate

// lead is how far a frame's block reaches before the frame: the block is
// centred on it.
const lead = Block/2 - Hop/2

// maxPad is the longest jump forward in time read as silence; a longer one
// (a sender that suppressed silence) ends what was sounding at once.
const maxPad = time.Second

// Push takes samples whose first one is at first and returns the tones
// recognised or ended in them, in order.
func (d *Detector) Push(pcm []int16, first time.Time) []Change {
	var out []Change
	if d.started {
		if gap := first.Sub(d.next); gap > frameDur {
			if gap <= maxPad {
				d.buf = append(d.buf, make([]int16, int(gap*Rate/time.Second))...)
				out = d.frames(out)
			} else {
				out = d.flush(out)
				out = d.tick(out, first)
			}
		}
	}
	if !d.started || len(d.buf) == 0 {
		d.bufStart = first.Add(-time.Duration(len(d.buf)) * time.Second / Rate)
		d.started = true
	}
	d.buf = append(d.buf, pcm...)
	d.next = first.Add(time.Duration(len(pcm)) * time.Second / Rate)
	out = d.frames(out)
	return d.tick(out, d.heard)
}

// Now is the time just after the last sample pushed.
func (d *Detector) Now() time.Time { return d.next }

// Quiet says the stream has had no audio from Now up to now: what was
// sounding has stopped, and the silence after it is timed by now.
func (d *Detector) Quiet(now time.Time) []Change {
	out := d.flush(nil)
	return d.tick(out, now)
}

// End ends the stream: what was sounding stops, a recognised tone ends.
func (d *Detector) End() []Change {
	out := d.flush(nil)
	out = d.tick(out, d.next)
	for i, c := range d.cands {
		if c != nil && c.recognised {
			out = append(out, c.ended(d.plan, i))
		}
		d.cands[i] = nil
	}
	return out
}

// flush labels what is left with silence after it, closes the segment and
// empties the buffer.
func (d *Detector) flush(out []Change) []Change {
	if len(d.buf) > d.pos {
		d.buf = append(d.buf, make([]int16, Block)...)
		out = d.frames(out)
	}
	out = d.closeSeg(out)
	d.pending = nil
	d.buf = d.buf[:0]
	d.pos = 0
	d.started = false
	return out
}

// frames labels every frame whose block is in the buffer.
func (d *Detector) frames(out []Change) []Change {
	if d.pos < lead {
		d.pos = lead
	}
	for d.pos+Hop+lead <= len(d.buf) {
		at := d.bufStart.Add(time.Duration(d.pos) * time.Second / Rate)
		hz, ef := d.label(d.buf[d.pos-lead:d.pos-lead+Block], d.buf[d.pos:d.pos+Hop])
		out = d.frame(out, hz, ef, at, at.Add(frameDur))
		d.pos += Hop
		d.heard = at.Add(frameDur)
	}
	if drop := d.pos - lead; drop > 0 {
		d.buf = append(d.buf[:0], d.buf[drop:]...)
		d.bufStart = d.bufStart.Add(time.Duration(drop) * time.Second / Rate)
		d.pos -= drop
	}
	return out
}

// edge is how far a segment reaches past its labelled frames into frames
// that only carry sound. A block that holds the edge of a burst is smeared
// by it and fails the spectral tests; the frames' energy tells the edge.
const edge = 40 * time.Millisecond

// frame advances the segments by one frame's label (nil: no tone) and
// energy.
func (d *Detector) frame(out []Change, hz []float64, ef float64, start, end time.Time) []Change {
	loud := ef >= d.minPow*d.p.FrameShare
	if !loud {
		d.loudFrom = time.Time{}
	} else if d.loudFrom.IsZero() {
		d.loudFrom = start
	}
	if d.seg != nil && hz != nil && d.seg.fits(hz, d.p.JoinHz) {
		d.seg.add(hz, ef, end, d.p.JoinHz)
		d.pending = nil
		return out
	}
	if d.seg != nil && hz == nil && loud && start.Equal(d.seg.end) && end.Sub(d.seg.heard) <= edge &&
		ef >= d.p.FrameShare*d.seg.level() {
		d.seg.end = end
		return out
	}
	if d.seg != nil && start.Sub(d.seg.end) >= d.p.MaxDropout {
		out = d.closeSeg(out)
	}
	if hz == nil {
		return out
	}
	if d.seg == nil {
		if d.pending != nil && d.pending.fits(hz, d.p.JoinHz) {
			d.seg = d.pending
			d.seg.add(hz, ef, end, d.p.JoinHz)
		} else {
			d.seg = d.newSeg(hz, ef, start, end)
		}
		d.pending = nil
		return out
	}
	// Other frequencies while a segment sounds: they take over once confirmed.
	if d.pending == nil || !d.pending.fits(hz, d.p.JoinHz) {
		d.pending = d.newSeg(hz, ef, start, end)
	} else {
		d.pending.add(hz, ef, end, d.p.JoinHz)
	}
	if d.pending.n >= d.p.Confirm {
		out = d.closeSeg(out)
		d.seg, d.pending = d.pending, nil
		if d.seg.start.Before(d.lastEnd) {
			d.seg.start = d.lastEnd
		}
	}
	return out
}

// newSeg starts a segment at a labelled frame, reaching back over the loud
// frames just before it, never into the segment before.
func (d *Detector) newSeg(hz []float64, ef float64, start, end time.Time) *segment {
	s := &segment{confirm: d.p.Confirm, start: start}
	s.add(hz, ef, end, d.p.JoinHz)
	if !d.loudFrom.IsZero() && d.loudFrom.Before(start) {
		s.start = d.loudFrom
		if s.start.Before(start.Add(-edge)) {
			s.start = start.Add(-edge)
		}
	}
	if s.start.Before(d.lastEnd) {
		s.start = d.lastEnd
	}
	return s
}

func (d *Detector) closeSeg(out []Change) []Change {
	s := d.seg
	d.seg = nil
	if s != nil {
		d.lastEnd = s.end
	}
	if s == nil || s.end.Sub(s.start) < MinOn {
		return out
	}
	out = d.tick(out, s.start)
	return d.segment(out, s)
}

// label says which plan frequencies one block holds, ascending; nil for
// none. frame is the 10 ms the label is for, inside the block; its mean
// square comes back too.
func (d *Detector) label(block, frame []int16) ([]float64, float64) {
	var ef float64
	for _, v := range frame {
		ef += float64(v) * float64(v)
	}
	ef /= float64(len(frame))
	if ef < d.minPow*d.p.FrameShare {
		return nil, ef
	}
	// A gentle low-pass ([1 2 1]/4) first: what a G.711 stream becomes at
	// 16 kHz carries an image of each tone above 4 kHz, which is the
	// resampler's, not sound on the line, and must not count against it.
	var total float64
	for i := range block {
		l, r := block[max(i-1, 0)], block[min(i+1, Block-1)]
		x := (float64(l) + 2*float64(block[i]) + float64(r)) / 4 * d.window[i]
		d.x[i] = x
		total += x * x
	}
	total /= d.sumW2 // a sine's mean square, as a sine's power below is
	if total < d.minPow {
		return nil, ef
	}
	var peaks []peak
	for bi := range d.bands {
		b := &d.bands[bi]
		for j, c := range b.coef {
			b.power[j] = goertzel(d.x[:], c)
		}
		for j := 1; j+1 < len(b.power); j++ {
			pw := b.power[j]
			if pw < d.minPow*lowpass(b.hz[j]) || pw <= b.power[j-1] || pw < b.power[j+1] {
				continue
			}
			// A parabola through the log powers finds the peak between
			// grid points.
			a, m, c := math.Log(b.power[j-1]+1e-9), math.Log(pw), math.Log(b.power[j+1]+1e-9)
			off := 0.0
			if den := a - 2*m + c; den < 0 {
				off = 0.5 * (a - c) / den
			}
			hz := b.hz[j] + off*(b.hz[1]-b.hz[0])
			pw = math.Exp(m - 0.25*(a-c)*off)
			for _, ph := range b.plan {
				if math.Abs(hz-ph.hz) <= ph.tol {
					peaks = append(peaks, peak{hz, pw})
					break
				}
			}
		}
	}
	slices.SortFunc(peaks, func(a, b peak) int { return cmp.Compare(b.pow, a.pow) })
	np := len(peaks)
	if np == 0 {
		return nil, ef
	}
	n := 1
	if np > 1 && peaks[1].pow*d.twist >= peaks[0].pow {
		n = 2
		if np > 2 && peaks[2].pow*d.twist >= peaks[0].pow {
			return nil, ef // three tones: not one of ours
		}
	}
	tonePow := 0.0
	for i := range n {
		tonePow += peaks[i].pow
	}
	if tonePow < d.p.ToneToTotal*total || ef < d.p.FrameShare*tonePow/lowpass(peaks[0].hz) {
		return nil, ef
	}
	// A tone is a sine: nothing an octave below it or above it. A voice is
	// a pulse train, and a harmonic of it on a plan frequency has its
	// neighbours there.
	for _, pk := range peaks[:n] {
		for _, f := range []float64{pk.hz / 2, pk.hz * 2} {
			if f < Rate/2 && goertzel(d.x[:], 2*math.Cos(2*math.Pi*f/Rate))*d.harm > pk.pow {
				return nil, ef
			}
		}
	}
	if n == 1 {
		return []float64{peaks[0].hz}, ef
	}
	lo, hi := peaks[0].hz, peaks[1].hz
	if lo > hi {
		lo, hi = hi, lo
	}
	// Two tones together are heard only as a pair the plan has: two tones
	// in one block are otherwise a change from one to the next.
	for _, pr := range d.pairs {
		if math.Abs(lo-pr[0].hz) <= pr[0].tol && math.Abs(hi-pr[1].hz) <= pr[1].tol {
			return []float64{lo, hi}, ef
		}
	}
	return nil, ef
}

// lowpass is the [1 2 1]/4 filter's power gain at f.
func lowpass(f float64) float64 {
	c := math.Cos(math.Pi * f / Rate)
	return c * c * c * c
}

// goertzel is the mean square of the sine at the frequency of coef in the
// Hann-windowed block x: a sine of amplitude A gives A²/2.
func goertzel(x []float64, coef float64) float64 {
	var s1, s2 float64
	for _, v := range x {
		s1, s2 = v+coef*s1-s2, s1
	}
	p := s1*s1 + s2*s2 - coef*s1*s2
	// |X| = A·N/4 under a Hann window; A²/2 = 8|X|²/N².
	return 8 * p / (Block * Block)
}
