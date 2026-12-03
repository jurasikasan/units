package hearing

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/jurasikasan/units/senses/hearing/internal/tones"
)

// The tone plans hearing ships (C5 §3, Tones): a session names one in
// tones_plan, or passes its own.
//
//go:embed tone_plans/*.json
var tonePlanFiles embed.FS

// TonePlans is the names of the plans hearing ships.
func TonePlans() []string {
	ents, _ := tonePlanFiles.ReadDir("tone_plans")
	var out []string
	for _, e := range ents {
		out = append(out, strings.TrimSuffix(e.Name(), ".json"))
	}
	slices.Sort(out)
	return out
}

// ShippedTonePlan is the plan hearing ships under name.
func ShippedTonePlan(name string) (*tones.Plan, error) {
	data, err := tonePlanFiles.ReadFile(path.Join("tone_plans", name+".json"))
	if strings.ContainsAny(name, "/.") || err != nil {
		return nil, fmt.Errorf("no tone plan %q (hearing ships %s)", name, strings.Join(TonePlans(), ", "))
	}
	return tones.ParsePlan(data)
}

// planTones sets the tone plan of a session that asked for tones: its own
// (raw), or the deployment's (shipped). Tones without a plan, or a plan
// without tones, is bad_argument: a detector knows no tones of its own.
func (w *recognizers) planTones(raw json.RawMessage, shipped string) error {
	given := len(bytes.TrimSpace(raw)) > 0 && string(bytes.TrimSpace(raw)) != "null"
	if !w.tones {
		if given {
			return fmt.Errorf("bad_argument: tones_plan given, but recognize does not ask for tones")
		}
		return nil
	}
	var err error
	switch {
	case given:
		w.tonesPlan, err = tonePlan(raw)
	case shipped != "":
		w.tonesPlan, err = ShippedTonePlan(shipped)
	default:
		return fmt.Errorf("bad_argument: tones asks for a tones_plan (a plan, or one of %s), and the deployment sets none",
			strings.Join(TonePlans(), ", "))
	}
	if err != nil {
		return fmt.Errorf("bad_argument: %v", err)
	}
	return nil
}

// maxTonePlan is the largest plan an open may pass.
const maxTonePlan = 64 << 10

// tonePlan reads open's tones_plan: a JSON string names a shipped plan, a
// JSON object is the plan itself.
func tonePlan(raw json.RawMessage) (*tones.Plan, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) > maxTonePlan {
		return nil, fmt.Errorf("tones_plan is over %d bytes", maxTonePlan)
	}
	if len(raw) > 0 && raw[0] == '"' {
		var name string
		if err := json.Unmarshal(raw, &name); err != nil {
			return nil, fmt.Errorf("tones_plan: %v", err)
		}
		return ShippedTonePlan(name)
	}
	if len(raw) == 0 || raw[0] != '{' {
		return nil, fmt.Errorf("tones_plan is a shipped plan's name or a plan object")
	}
	p, err := tones.ParsePlan(raw)
	if err != nil {
		return nil, fmt.Errorf("tones_plan: %v", err)
	}
	return p, nil
}

// tonesQuietAfter is how long a sender must have sent nothing before its
// silence is timed by the clock: past the jitter buffer and a packet or two.
const tonesQuietAfter = 200 * time.Millisecond

// tonesRecog is the tones recognizer of one source (resource tonerecog):
// it finds the tones of the session's plan in the source's 16 kHz sound by
// their frequencies and cadence. A tone is reported once its cadence has
// been heard (tonerecog.start-of-input, naming it, started_at its first
// burst) and again when it ends (tonerecog.recognition-complete, with what
// was measured): its cadence breaks, its silence runs past the plan's, the
// source leaves or the session ends.
//
// What finds the tones is internal/tones, which knows samples and times
// only; this is what makes them events.
type tonesRecog struct {
	se   *session
	name string
	det  *tones.Detector
	out  chan func()
	ids  map[int]string // the request id of each tone heard now, by its index in the plan
}

func newTonesRecog(se *session, name string) *tonesRecog {
	return &tonesRecog{se: se, name: name, det: tones.New(se.want.tonesPlan, tones.Params{}),
		out: se.emitter(), ids: map[int]string{}}
}

func (r *tonesRecog) hear(ctx context.Context, pcm []int16, first time.Time) {
	r.take(ctx, r.det.Push(pcm, first))
}

// quiet: a sender that stopped sending gives no audio to time the silence
// by; the clock times it, from the last sample heard.
func (r *tonesRecog) quiet(ctx context.Context, silent time.Duration) {
	if silent < tonesQuietAfter {
		return
	}
	now := r.det.Now()
	if silent < time.Duration(math.MaxInt64)-time.Hour {
		now = now.Add(silent)
	} else {
		now = now.Add(time.Hour) // gone for good: past any off
	}
	r.take(ctx, r.det.Quiet(now))
}

func (r *tonesRecog) end(ctx context.Context) {
	r.take(ctx, r.det.End())
	close(r.out)
}

func (r *tonesRecog) release() {}

func (r *tonesRecog) take(ctx context.Context, changes []tones.Change) {
	for _, c := range changes {
		if !c.Ended {
			id := newID("tone")
			r.ids[c.Index] = id
			r.queue(ctx, TypeTonesStartOfInput, map[string]any{
				"request_id": id,
				"input_type": RecognizerTones,
				"tone":       c.Tone,
				"started_at": stamp(c.Start),
			})
			continue
		}
		id, ok := r.ids[c.Index]
		if !ok {
			continue // the detector ends only what it began
		}
		delete(r.ids, c.Index)
		cadence := make([]map[string]any, 0, len(c.Cadence))
		for _, m := range c.Cadence {
			hz := make([]float64, len(m.Hz))
			for i, f := range m.Hz {
				hz[i] = math.Round(f*10) / 10
			}
			step := map[string]any{"hz": hz, "on_ms": m.On.Milliseconds()}
			if m.OffHeard {
				step["off_ms"] = m.Off.Milliseconds()
			}
			cadence = append(cadence, step)
		}
		r.queue(ctx, TypeTonesRecognitionComplete, map[string]any{
			"request_id":       id,
			"input_type":       RecognizerTones,
			"completion_cause": CauseSuccess,
			"tone":             c.Tone,
			"cadence":          cadence,
			"cycles":           c.Cycles,
			"started_at":       stamp(c.Start),
			"ended_at":         stamp(c.End),
		})
	}
}

func (r *tonesRecog) queue(ctx context.Context, typ string, data map[string]any) {
	se := r.se
	data["session_id"] = se.id
	data["source"] = r.name
	r.out <- func() {
		se.cfg.Sink.Emit(ctx, Event{Type: typ, Subject: se.id, Data: data, Traceparent: se.traceparent})
	}
}
