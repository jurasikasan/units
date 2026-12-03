package tones

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// A plan is the tones a detector knows, as data: each tone a name, its
// frequencies and its cadence. The detector has no plan of its own.
//
//	{"plan": "eu", "hz_tolerance": 15, "tones": [
//	  {"name": "busy", "cadence": [{"hz": [425], "on_ms": [350, 650], "off_ms": [350, 650]}]},
//	  {"name": "sit", "once": true, "hz_tolerance": 50, "cadence": [
//	    {"hz": [950], "on_ms": [250, 420], "off_ms": [0, 100]},
//	    {"hz": [1400], "on_ms": [250, 420], "off_ms": [0, 100]},
//	    {"hz": [1800], "on_ms": [250, 420]}]}]}
//
// A tone's cadence is its steps in order: each step one frequency or two
// sounding together (hz), sounding for on_ms, then silent for off_ms, both
// [min, max] in milliseconds. The steps repeat, unless the tone is once.
// A max of 0 is no bound: it is allowed for the on of a continuous tone (one
// step, no off_ms: heard once it has sounded on_ms[0]) and for the off after
// a once tone's last step (only its min counts: silence that long must
// follow). hz_tolerance (Hz either side) is the tone's, or the plan's.

// Plan is a parsed, checked plan.
type Plan struct {
	Name  string
	Tones []Tone
}

// Tone is one tone of a plan.
type Tone struct {
	Name  string
	Steps []Step
	// Once: the steps are heard once, not repeated (SIT, a beep).
	Once bool
	// Continuous: one step that sounds on, with no bound (a dial tone).
	Continuous bool
	Tol        float64 // Hz either side of each frequency
}

// Step is one step of a cadence.
type Step struct {
	Hz             []float64 // one, or two sounding together, ascending
	OnMin, OnMax   time.Duration
	HasOff         bool
	OffMin, OffMax time.Duration // OffMax 0: no bound
}

type planJSON struct {
	Plan  string     `json:"plan"`
	Tol   float64    `json:"hz_tolerance"`
	Tones []toneJSON `json:"tones"`
	About string     `json:"about"`
}

type toneJSON struct {
	Name    string     `json:"name"`
	Once    bool       `json:"once"`
	Tol     float64    `json:"hz_tolerance"`
	Cadence []stepJSON `json:"cadence"`
	About   string     `json:"about"`
}

type stepJSON struct {
	Hz  []float64 `json:"hz"`
	On  *[2]int   `json:"on_ms"`
	Off *[2]int   `json:"off_ms"`
}

// Limits of a plan.
const (
	MaxTones = 64
	MaxSteps = 8
	MinHz    = 100
	MaxHz    = 3900 // under 4 kHz: a G.711 line carries nothing above
	MaxTol   = 200
	MinOn    = 40 * time.Millisecond // a segment shorter than this is not heard
)

// ParsePlan reads and checks a plan. Unknown fields are refused, so a
// misspelt one does not pass for a plan that says something else.
func ParsePlan(data []byte) (*Plan, error) {
	var pj planJSON
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&pj); err != nil {
		return nil, fmt.Errorf("not a tone plan: %v", err)
	}
	if len(pj.Tones) == 0 {
		return nil, fmt.Errorf("the plan has no tones")
	}
	if len(pj.Tones) > MaxTones {
		return nil, fmt.Errorf("the plan has %d tones, at most %d", len(pj.Tones), MaxTones)
	}
	p := &Plan{Name: pj.Plan}
	seen := map[string]bool{}
	for i, tj := range pj.Tones {
		t, err := tj.tone(pj.Tol)
		if err != nil {
			name := tj.Name
			if name == "" {
				name = fmt.Sprintf("#%d", i+1)
			}
			return nil, fmt.Errorf("tone %s: %v", name, err)
		}
		if seen[t.Name] {
			return nil, fmt.Errorf("tone %s: named twice", t.Name)
		}
		seen[t.Name] = true
		p.Tones = append(p.Tones, t)
	}
	return p, nil
}

func (tj toneJSON) tone(planTol float64) (Tone, error) {
	t := Tone{Name: tj.Name, Once: tj.Once, Tol: tj.Tol}
	if t.Name == "" {
		return t, fmt.Errorf("no name")
	}
	if t.Tol == 0 {
		t.Tol = planTol
	}
	if t.Tol <= 0 || t.Tol > MaxTol {
		return t, fmt.Errorf("hz_tolerance %v: give one above 0 and at most %d, on the tone or the plan", t.Tol, MaxTol)
	}
	n := len(tj.Cadence)
	if n == 0 || n > MaxSteps {
		return t, fmt.Errorf("a cadence of %d steps: 1 to %d", n, MaxSteps)
	}
	ms := func(v int) time.Duration { return time.Duration(v) * time.Millisecond }
	for i, sj := range tj.Cadence {
		// the last step of a once tone may end in no off, or an unbounded one
		onceLast := t.Once && i == n-1
		var s Step
		if len(sj.Hz) < 1 || len(sj.Hz) > 2 {
			return t, fmt.Errorf("step %d: hz has %d frequencies, 1 or 2", i+1, len(sj.Hz))
		}
		s.Hz = slices.Clone(sj.Hz)
		slices.Sort(s.Hz)
		for _, f := range s.Hz {
			if f < MinHz || f > MaxHz {
				return t, fmt.Errorf("step %d: %v Hz is outside %d-%d", i+1, f, MinHz, MaxHz)
			}
		}
		if len(s.Hz) == 2 && s.Hz[1]-s.Hz[0] <= 2*t.Tol {
			return t, fmt.Errorf("step %d: %v and %v Hz overlap within the tolerance", i+1, s.Hz[0], s.Hz[1])
		}
		if sj.On == nil {
			return t, fmt.Errorf("step %d: no on_ms", i+1)
		}
		s.OnMin, s.OnMax = ms(sj.On[0]), ms(sj.On[1])
		if s.OnMin < MinOn {
			return t, fmt.Errorf("step %d: on_ms min %v is under %v", i+1, s.OnMin, MinOn)
		}
		if s.OnMax != 0 && s.OnMax < s.OnMin {
			return t, fmt.Errorf("step %d: on_ms max under min", i+1)
		}
		if sj.Off != nil {
			s.HasOff = true
			s.OffMin, s.OffMax = ms(sj.Off[0]), ms(sj.Off[1])
			if s.OffMin < 0 || s.OffMax < 0 {
				return t, fmt.Errorf("step %d: off_ms below zero", i+1)
			}
			if s.OffMax == 0 && !onceLast {
				return t, fmt.Errorf("step %d: off_ms needs a max (0, no bound, only after a once tone's last step)", i+1)
			}
			if s.OffMax != 0 && s.OffMax < s.OffMin {
				return t, fmt.Errorf("step %d: off_ms max under min", i+1)
			}
		}
		if s.OnMax == 0 {
			if n != 1 || s.HasOff {
				return t, fmt.Errorf("step %d: an unbounded on (max 0) is a continuous tone: one step, no off_ms", i+1)
			}
			t.Continuous = true
		}
		if !s.HasOff && !t.Continuous && !onceLast {
			return t, fmt.Errorf("step %d: no off_ms (only a once tone's last step may have none)", i+1)
		}
		t.Steps = append(t.Steps, s)
	}
	return t, nil
}
