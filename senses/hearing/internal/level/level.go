// Package level measures the level of 16 kHz mono audio and finds silence
// in it. It knows samples and times only: no session, no events, no I/O.
//
// The sound is read in blocks of 20 ms. A block whose RMS level is below
// Params.SilenceDBFS is silent; so is a stretch of the timeline with no
// samples at all (a sender that suppresses silence sends nothing). Silence
// begins at the first silent block after sound and is reported once it has
// lasted Params.MinSilence; it ends at the first block at or above the
// threshold, and is then reported with its level. A silence shorter than
// MinSilence is reported as nothing.
//
// Apart from silence, the level is summed over windows of Params.Interval on
// the timeline, the first one starting at the first sample heard: each window
// in which something was heard is reported with its RMS and peak level once
// the timeline has passed it, and the last, partial one at End. A window of
// the timeline with no samples in it is not reported: there is no level of
// nothing.
//
// Levels are dBFS: 0 is a full-scale square wave, a full-scale sine is -3.
// Digital silence has no level in decibels; it is reported as Floor.
package level

import (
	"math"
	"time"
)

// Rate is the sample rate the detector works at.
const Rate = 16000

// Block is one analysis block: 20 ms.
const Block = 320

const blockDur = Block * time.Second / Rate

// Floor is the lowest level reported, in dBFS: digital silence, and anything
// below one step of 16-bit audio.
const Floor = -96.0

// quietAfter is the least silence by the clock Quiet takes as one: a sender
// that sends every 20 ms is a few ms past its last packet at any moment.
const quietAfter = 100 * time.Millisecond

// Defaults of Params.
const (
	DefaultSilenceDBFS = -40.0
	DefaultMinSilence  = 2 * time.Second
	DefaultInterval    = time.Second
)

// Params are the detector's settings. Zero fields take the defaults.
type Params struct {
	SilenceDBFS float64       // a block below this is silent
	MinSilence  time.Duration // silence shorter than this is not reported
	Interval    time.Duration // the level is summed over windows this long
}

// Kind is what a Finding is.
type Kind int

const (
	// SilenceStarted: silence began at Start and has lasted MinSilence.
	SilenceStarted Kind = iota
	// SilenceEnded: the silence of Start to End is over; its level is given.
	SilenceEnded
	// Level: the level over the window of Start to End.
	Level
)

// Finding is one thing found, on the timeline of the samples pushed.
type Finding struct {
	Kind       Kind
	Start, End time.Time
	// LevelDBFS is the RMS level of the samples heard in the span, PeakDBFS
	// the level of the loudest one; both Floor for a span of no samples.
	LevelDBFS, PeakDBFS float64
}

// stats sums samples for a level.
type stats struct {
	sumSq float64
	n     int64
	peak  int32
}

func (s *stats) add(o stats) {
	s.sumSq += o.sumSq
	s.n += o.n
	if o.peak > s.peak {
		s.peak = o.peak
	}
}

func (s stats) levels() (rms, peak float64) {
	if s.n == 0 {
		return Floor, Floor
	}
	return dbfs(math.Sqrt(s.sumSq / float64(s.n))), dbfs(float64(s.peak))
}

// dbfs is an amplitude of 16-bit audio in dBFS, to 0.1 dB, at least Floor.
func dbfs(a float64) float64 {
	if a <= 0 {
		return Floor
	}
	v := 20 * math.Log10(a/32768)
	if v < Floor {
		return Floor
	}
	return math.Round(v*10) / 10
}

// Detector is the level and silence of one stream.
type Detector struct {
	p Params

	started bool
	now     time.Time // the end of the last sample heard

	blk      []int16
	blkStart time.Time

	// the silence open now: since runStart; reported once it is long enough
	inRun    bool
	reported bool
	runStart time.Time
	run      stats
	// quietTo is how far a sender that sent nothing has been silent by the
	// clock, past now (Quiet); zero when it has sent since
	quietTo time.Time

	winStart time.Time
	win      stats
}

// New makes a detector.
func New(p Params) *Detector {
	if p.SilenceDBFS == 0 {
		p.SilenceDBFS = DefaultSilenceDBFS
	}
	if p.MinSilence <= 0 {
		p.MinSilence = DefaultMinSilence
	}
	if p.Interval <= 0 {
		p.Interval = DefaultInterval
	}
	return &Detector{p: p, blk: make([]int16, 0, Block)}
}

// Now is the end of the last sample heard.
func (d *Detector) Now() time.Time { return d.now }

// Push takes the next samples, the first one at first, and says what they
// make. A first later than the end of the last samples is a gap with no
// samples: silent.
func (d *Detector) Push(pcm []int16, first time.Time) []Finding {
	var out []Finding
	if !d.started {
		d.started = true
		d.now, d.blkStart, d.winStart = first, first, first
	}
	if first.Sub(d.now) >= blockDur {
		out = d.flushBlock(out)
		out = d.span(out, d.now, first, false, stats{})
		d.now, d.blkStart = first, first
	}
	d.quietTo = time.Time{}
	for _, s := range pcm {
		if len(d.blk) == 0 {
			d.blkStart = d.now
		}
		d.blk = append(d.blk, s)
		d.now = d.now.Add(time.Second / Rate)
		if len(d.blk) == Block {
			out = d.flushBlock(out)
		}
	}
	return out
}

// Quiet says the sender has sent nothing for silent past the last samples
// heard: a silence by the clock, since there is no sound to measure. It
// reports a silence that has become long enough, and the level windows the
// clock has passed.
func (d *Detector) Quiet(silent time.Duration) []Finding {
	if !d.started || silent < quietAfter {
		return nil
	}
	var out []Finding
	out = d.flushBlock(out)
	to := d.now.Add(silent)
	if !d.inRun {
		d.inRun, d.reported, d.runStart, d.run = true, false, d.now, stats{}
	}
	d.quietTo = to
	if !d.reported && to.Sub(d.runStart) >= d.p.MinSilence {
		d.reported = true
		out = append(out, Finding{Kind: SilenceStarted, Start: d.runStart, End: to})
	}
	return d.windows(out, to)
}

// End reports what is open: the last level window, and a silence that was
// reported started, ending where the timeline (or the clock, if the sender
// fell silent) got to.
func (d *Detector) End() []Finding {
	if !d.started {
		return nil
	}
	var out []Finding
	out = d.flushBlock(out)
	end := d.now
	if d.quietTo.After(end) {
		end = d.quietTo
	}
	if d.inRun && d.reported {
		out = append(out, d.silenceEnded(end))
	}
	d.inRun = false
	if d.win.n > 0 {
		out = append(out, d.levelOf(d.winStart, d.now, d.win))
		d.win = stats{}
	}
	return out
}

func (d *Detector) flushBlock(out []Finding) []Finding {
	if len(d.blk) == 0 {
		return out
	}
	var st stats
	for _, s := range d.blk {
		v := int32(s)
		st.sumSq += float64(v * v)
		if v < 0 {
			v = -v
		}
		if v > st.peak {
			st.peak = v
		}
	}
	st.n = int64(len(d.blk))
	rms, _ := st.levels()
	start := d.blkStart
	end := start.Add(time.Duration(len(d.blk)) * time.Second / Rate)
	d.blk = d.blk[:0]
	return d.span(out, start, end, rms >= d.p.SilenceDBFS, st)
}

// span advances the silence and the level windows by one stretch of the
// timeline: a block, or a gap with no samples.
func (d *Detector) span(out []Finding, start, end time.Time, sound bool, st stats) []Finding {
	out = d.windows(out, start)
	d.win.add(st)
	if sound {
		if d.inRun && d.reported {
			out = append(out, d.silenceEnded(start))
		}
		d.inRun = false
		return out
	}
	if !d.inRun {
		d.inRun, d.reported, d.runStart, d.run = true, false, start, stats{}
	}
	d.run.add(st)
	if !d.reported && end.Sub(d.runStart) >= d.p.MinSilence {
		d.reported = true
		out = append(out, Finding{Kind: SilenceStarted, Start: d.runStart, End: end})
	}
	return out
}

// windows reports the level windows that end at or before t, and moves the
// open one to the window t falls in.
func (d *Detector) windows(out []Finding, t time.Time) []Finding {
	for !t.Before(d.winStart.Add(d.p.Interval)) {
		end := d.winStart.Add(d.p.Interval)
		if d.win.n > 0 {
			out = append(out, d.levelOf(d.winStart, end, d.win))
		}
		d.win = stats{}
		// skip the empty windows of a long gap at once
		skip := t.Sub(end) / d.p.Interval
		d.winStart = end.Add(skip * d.p.Interval)
	}
	return out
}

func (d *Detector) levelOf(start, end time.Time, st stats) Finding {
	rms, peak := st.levels()
	return Finding{Kind: Level, Start: start, End: end, LevelDBFS: rms, PeakDBFS: peak}
}

func (d *Detector) silenceEnded(end time.Time) Finding {
	rms, peak := d.run.levels()
	d.reported = false
	return Finding{Kind: SilenceEnded, Start: d.runStart, End: end, LevelDBFS: rms, PeakDBFS: peak}
}
