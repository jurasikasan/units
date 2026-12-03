package tones

import (
	"math"
	"time"
)

// cand is one tone of the plan being followed through its cadence.
type cand struct {
	next       int // the step expected next
	ons        int // steps heard
	passes     int // times the whole cadence was heard
	start      time.Time
	lastEnd    time.Time
	recognised bool

	onSum, offSum []time.Duration
	onN, offN     []int
	hzSum         [][]float64
}

func newCand(t *Tone, s *segment) *cand {
	n := len(t.Steps)
	c := &cand{start: s.start, onSum: make([]time.Duration, n), offSum: make([]time.Duration, n),
		onN: make([]int, n), offN: make([]int, n), hzSum: make([][]float64, n)}
	for i, st := range t.Steps {
		c.hzSum[i] = make([]float64, len(st.Hz))
	}
	c.advance(t, s, -1)
	return c
}

// advance takes s as the step expected, gap the off before it (-1: none).
func (c *cand) advance(t *Tone, s *segment, gap time.Duration) {
	n := len(t.Steps)
	if gap >= 0 {
		prev := (c.next - 1 + n) % n
		c.offSum[prev] += gap
		c.offN[prev]++
	}
	for k, f := range s.hz() {
		c.hzSum[c.next][k] += f
	}
	c.onSum[c.next] += s.end.Sub(s.start)
	c.onN[c.next]++
	c.lastEnd = s.end
	c.ons++
	c.next++
	if c.next == n {
		c.next = 0
		c.passes++
	}
}

func (c *cand) began(p *Plan, i int) Change {
	c.recognised = true
	return Change{Tone: p.Tones[i].Name, Index: i, Start: c.start, End: c.lastEnd}
}

func (c *cand) ended(p *Plan, i int) Change {
	t := p.Tones[i]
	ch := Change{Tone: t.Name, Index: i, Start: c.start, End: c.lastEnd, Ended: true, Cycles: c.passes}
	for k := range t.Steps {
		var m Measure
		if c.onN[k] > 0 {
			m.On = c.onSum[k] / time.Duration(c.onN[k])
			for _, f := range c.hzSum[k] {
				m.Hz = append(m.Hz, f/float64(c.onN[k]))
			}
		}
		if c.offN[k] > 0 {
			m.Off, m.OffHeard = c.offSum[k]/time.Duration(c.offN[k]), true
		}
		ch.Cadence = append(ch.Cadence, m)
	}
	return ch
}

// fits says whether a segment of hz sounding on is step st of a tone with
// tolerance tol.
func fits(st *Step, tol float64, hz []float64, on time.Duration) bool {
	if len(hz) != len(st.Hz) || on < st.OnMin || st.OnMax != 0 && on > st.OnMax {
		return false
	}
	for k, f := range hz {
		if math.Abs(f-st.Hz[k]) > tol {
			return false
		}
	}
	return true
}

func offFits(st *Step, gap time.Duration) bool {
	return st.HasOff && gap >= st.OffMin && (st.OffMax == 0 || gap <= st.OffMax)
}

// tick moves the cadences on to now with nothing new ended: a continuous
// tone sounding long enough is recognised, a silence long enough completes
// a once tone, one too long ends a repeating tone.
func (d *Detector) tick(out []Change, now time.Time) []Change {
	for i := range d.plan.Tones {
		t := &d.plan.Tones[i]
		c := d.cands[i]
		if t.Continuous {
			if c == nil && d.seg != nil {
				st := &t.Steps[0]
				on := d.seg.end.Sub(d.seg.start)
				if on >= st.OnMin && fits(st, t.Tol, d.seg.hz(), on) {
					c = newCand(t, d.seg)
					d.cands[i] = c
					out = append(out, c.began(d.plan, i))
				}
			}
			continue
		}
		if c == nil {
			continue
		}
		// The silence since the last step: up to now, or up to the start
		// of what sounds now.
		until := now
		if d.seg != nil && !d.seg.start.Before(c.lastEnd) && d.seg.start.Before(until) {
			until = d.seg.start
		}
		gap := until.Sub(c.lastEnd)
		n := len(t.Steps)
		prev := &t.Steps[(c.next-1+n)%n]
		if t.Once && c.passes > 0 {
			if !prev.HasOff || gap >= prev.OffMin {
				if !c.recognised {
					out = append(out, c.began(d.plan, i))
				}
				out = append(out, c.ended(d.plan, i))
				d.cands[i] = nil
			}
			continue
		}
		if prev.OffMax != 0 && gap > prev.OffMax {
			if c.recognised {
				out = append(out, c.ended(d.plan, i))
			}
			d.cands[i] = nil
		}
	}
	return out
}

// segment matches a segment that has ended against every tone of the plan.
func (d *Detector) segment(out []Change, s *segment) []Change {
	hz, on := s.hz(), s.end.Sub(s.start)
	for i := range d.plan.Tones {
		t := &d.plan.Tones[i]
		c := d.cands[i]
		n := len(t.Steps)
		if t.Continuous {
			if c != nil && c.start.Equal(s.start) {
				c.onSum[0], c.onN[0], c.lastEnd = on, 1, s.end
				c.hzSum[0] = append(c.hzSum[0][:0], hz...)
				out = append(out, c.ended(d.plan, i))
				d.cands[i] = nil
			} else if c == nil && fits(&t.Steps[0], t.Tol, hz, on) {
				c = newCand(t, s)
				out = append(out, c.began(d.plan, i), c.ended(d.plan, i))
			}
			continue
		}
		if c != nil {
			gap := s.start.Sub(c.lastEnd)
			prev := &t.Steps[(c.next-1+n)%n]
			done := t.Once && c.passes > 0 // a once tone heard whole takes nothing more
			if !done && offFits(prev, gap) && fits(&t.Steps[c.next], t.Tol, hz, on) {
				c.advance(t, s, gap)
				// A repeating tone is its cadence heard and its first step again.
				if !t.Once && !c.recognised && c.ons > n {
					out = append(out, c.began(d.plan, i))
				}
				if t.Once && c.passes > 0 && !t.Steps[n-1].HasOff {
					out = append(out, c.began(d.plan, i), c.ended(d.plan, i))
					d.cands[i] = nil
				}
				continue
			}
			if c.recognised {
				out = append(out, c.ended(d.plan, i))
			}
			d.cands[i] = nil
		}
		if fits(&t.Steps[0], t.Tol, hz, on) {
			c = newCand(t, s)
			d.cands[i] = c
			if t.Once && n == 1 && !t.Steps[0].HasOff {
				out = append(out, c.began(d.plan, i), c.ended(d.plan, i))
				d.cands[i] = nil
			}
		}
	}
	return out
}
