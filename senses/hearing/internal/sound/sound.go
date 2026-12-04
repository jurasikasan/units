// Package sound finds what kinds of sound a stream of 16 kHz mono audio
// holds, as spans of classes over windows. It cuts the stream into windows
// on its timeline (Windows) and turns the scores of each window into spans
// (Spans); what scores a window is the caller's (an engine, Classify). It
// knows samples, times and scores only: no session, no events.
package sound

import (
	"time"
)

// Rate is the sample rate the windows are cut at.
const Rate = 16000

const sampleDur = time.Second / Rate

// gapTolerance is how far a push may start from where the last one ended
// and still continue the window: the RTP placement of a packet moves by a
// few ms.
const gapTolerance = 60 * time.Millisecond

// Window is a stretch of the stream to score: its samples and where they lie
// on the timeline.
type Window struct {
	Samples    []int16
	Start, End time.Time
}

// Windows cuts a stream into windows of a fixed length on its timeline. A
// stretch with no samples (a sender that suppresses silence) ends the window
// being filled; a window cut short — by a gap, by a sender gone quiet, by
// the end — is scored if it holds at least half a window, and dropped
// otherwise: too little to say what it was.
type Windows struct {
	size  int
	cur   []int16
	start time.Time // of cur's first sample
}

// NewWindows cuts windows of length d (at least one sample).
func NewWindows(d time.Duration) *Windows {
	return &Windows{size: max(1, int(d/sampleDur))}
}

// Push takes the next samples, the first at first, and returns the windows
// they complete.
func (w *Windows) Push(pcm []int16, first time.Time) []Window {
	var out []Window
	if len(w.cur) > 0 {
		next := w.start.Add(time.Duration(len(w.cur)) * sampleDur)
		if d := first.Sub(next); d > gapTolerance || d < -gapTolerance {
			out = append(out, w.Flush()...)
		}
	}
	for i := 0; i < len(pcm); {
		if len(w.cur) == 0 {
			w.start = first.Add(time.Duration(i) * sampleDur)
		}
		n := min(w.size-len(w.cur), len(pcm)-i)
		w.cur = append(w.cur, pcm[i:i+n]...)
		i += n
		if len(w.cur) == w.size {
			out = append(out, w.take())
		}
	}
	return out
}

// Flush ends the window being filled: it is returned if it holds at least
// half a window, and dropped otherwise.
func (w *Windows) Flush() []Window {
	if len(w.cur)*2 < w.size {
		w.cur = w.cur[:0]
		return nil
	}
	return []Window{w.take()}
}

func (w *Windows) take() Window {
	win := Window{Samples: append([]int16(nil), w.cur...), Start: w.start,
		End: w.start.Add(time.Duration(len(w.cur)) * sampleDur)}
	w.cur = w.cur[:0]
	return win
}

// Kind is what a Finding is.
type Kind int

const (
	// Started: a class came over the threshold in a window.
	Started Kind = iota
	// Ended: a class that was over the threshold is not in the next window,
	// or the stream ended.
	Ended
)

// Finding is a span of one class, begun or ended.
type Finding struct {
	Kind  Kind
	Class string
	// Start is the span's first window's start; End (Ended only) its last
	// window's end.
	Start, End time.Time
	// Score is the first window's score on Started; on Ended the mean over
	// the span's windows, Peak their highest, Windows how many.
	Score, Peak float64
	Windows     int
}

type span struct {
	start, end time.Time
	sum, peak  float64
	n          int
}

// Spans turns windows' scores into spans of classes: a class at or over
// MinScore in consecutive windows is one span. Spans of different classes
// overlap freely: a window may be speech and music both. Windows more than
// maxGap apart are not consecutive: a span does not reach over a stretch
// nobody scored.
type Spans struct {
	min    float64
	maxGap time.Duration
	last   time.Time // the end of the last window taken
	open   map[string]*span
	// order is the classes in the order their spans opened, so findings
	// come in a stable order.
	order []string
}

// NewSpans reports classes scoring at least minScore; windows more than
// maxGap apart end every span.
func NewSpans(minScore float64, maxGap time.Duration) *Spans {
	return &Spans{min: minScore, maxGap: maxGap, open: map[string]*span{}}
}

// Window takes one window's scores, best first, and returns what ended and
// began at it: first the spans whose class is not in it (or all, after a
// gap), then the ones it begins, best first.
func (s *Spans) Window(start, end time.Time, scores []Score) []Finding {
	var out []Finding
	if !s.last.IsZero() && start.Sub(s.last) > s.maxGap {
		out = append(out, s.End()...)
	}
	s.last = end
	var in []Score
	seen := map[string]bool{}
	for _, sc := range scores {
		if sc.Score >= s.min && !seen[sc.Class] {
			seen[sc.Class] = true
			in = append(in, sc)
		}
	}
	kept := s.order[:0:0]
	for _, c := range s.order {
		if seen[c] {
			kept = append(kept, c)
		} else {
			out = append(out, s.close(c))
		}
	}
	s.order = kept
	for _, sc := range in {
		if sp := s.open[sc.Class]; sp != nil {
			sp.end, sp.sum, sp.n, sp.peak = end, sp.sum+sc.Score, sp.n+1, max(sp.peak, sc.Score)
			continue
		}
		s.open[sc.Class] = &span{start: start, end: end, sum: sc.Score, peak: sc.Score, n: 1}
		s.order = append(s.order, sc.Class)
		out = append(out, Finding{Kind: Started, Class: sc.Class, Start: start, Score: sc.Score})
	}
	return out
}

// End closes every open span, in the order they opened.
func (s *Spans) End() []Finding {
	var out []Finding
	for _, c := range s.order {
		out = append(out, s.close(c))
	}
	s.order = nil
	return out
}

func (s *Spans) close(c string) Finding {
	sp := s.open[c]
	delete(s.open, c)
	return Finding{Kind: Ended, Class: c, Start: sp.start, End: sp.end,
		Score: sp.sum / float64(sp.n), Peak: sp.peak, Windows: sp.n}
}

// Score is one class's score in a window.
type Score struct {
	Class string
	Score float64
}
