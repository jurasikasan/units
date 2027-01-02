package brain

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A policy changed while a thought is held ends that thought at once: its
// request is withdrawn (the model sees its caller go), nothing of it is
// remembered, its percepts go back to their buffers — those past their
// channel's lifetime dropped and counted — and the next thought goes to the
// new policy. The same policy put again is no change.
func TestAPolicyChangeWithdrawsTheThoughtInFlight(t *testing.T) {
	t.Parallel()
	r := newRigWith(t, func(c *Config) {
		c.Keep = map[string]time.Duration{"hearing": time.Second}
		c.ModelTimeout = 30 * time.Second
	}, func(r *rig) { r.model.hold = make(chan struct{}) })
	next := &fakeModel{}
	ns := httptest.NewServer(next)
	t.Cleanup(ns.Close)

	now := time.Now().UTC().Truncate(time.Millisecond)
	r.see("look-1", "a person at the door", now.Add(-800*time.Millisecond), "")
	r.hear("utt-1", "knock knock", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "the thought held", func() bool { return r.model.held.Load() == 1 })

	same := *r.mind.Policy()
	r.mind.SetPolicy(&same)
	time.Sleep(100 * time.Millisecond)
	if r.model.withdrawn.Load() != 0 || r.mind.Counts.Withdrawn.Load() != 0 {
		t.Fatal("the same policy again withdrew the thought")
	}

	// Heard while the thought is held: hearing's clock moves past utt-1's
	// lifetime, so utt-1, given back, is dropped; the sight is kept.
	r.hear("utt-2", "it is me", now.Add(2*time.Second), now.Add(2500*time.Millisecond))
	eventually(t, "utt-2 buffered", func() bool { return r.mind.Buffered() == 1 })

	asked := time.Now()
	r.mind.SetPolicy(&Policy{Model: Model{URL: ns.URL + "/v1", Name: "next"}})
	eventually(t, "the request withdrawn", func() bool { return r.model.withdrawn.Load() == 1 })
	if took := time.Since(asked); took > time.Second {
		t.Fatalf("withdrawn after %v", took)
	}
	eventually(t, "the next policy's thought", func() bool { return len(next.got()) == 1 })
	var texts []string // every moment the next thought was given
	for _, m := range next.got()[0]["messages"].([]any) {
		if parts, ok := m.(map[string]any)["content"].([]any); ok && m.(map[string]any)["role"] == "user" {
			for _, p := range parts {
				texts = append(texts, p.(map[string]any)["text"].(string))
			}
		}
	}
	joined := strings.Join(texts, "\n")
	if !strings.Contains(joined, "a person at the door") || !strings.Contains(joined, `"it is me"`) || strings.Contains(joined, "knock knock") {
		t.Fatalf("the next thought's moment: %v", texts)
	}
	if next.got()[0]["model"] != "next" || len(r.model.got()) != 0 {
		t.Fatalf("the old policy answered: %v", r.model.got())
	}

	// Memory holds the next thought only: what it perceived, once, and the
	// percept dropped nowhere.
	eventually(t, "remembered", func() bool {
		for _, e := range r.threads.all() {
			if e["sender"] == self.String() && e["kind"] == "create" {
				return true
			}
		}
		return false
	})
	var lines []string
	for _, e := range r.threads.all() {
		content, _ := e["content"].([]any)
		for _, b := range content {
			if tx, _ := b.(map[string]any)["text"].(string); tx != "" {
				lines = append(lines, tx)
			}
		}
	}
	all := strings.Join(lines, "\n")
	if strings.Contains(all, "knock knock") || strings.Count(all, "a person at the door") != 1 {
		t.Fatalf("memory: %v", lines)
	}
	c := r.mind.Counts.Snapshot()
	if c["withdrawn"] != 1 || c["expired"] != 1 || c["thoughts"] != 1 || c["model_errors"] != 0 || c["memory_errors"] != 0 {
		t.Fatalf("counts: %v", c)
	}
	if back := r.log.lines("percepts given back"); len(back) != 1 || back[0]["percepts"] != float64(2) || back[0]["dropped"] != float64(1) {
		t.Fatalf("given back: %v", back)
	}
}

// heldThenHeard holds the first thought at a seat-like model, hears again
// while it is held, then lets the model answer; it gives the texts of each
// answered request's user messages.
func heldThenHeard(t *testing.T, reframe bool) (*rig, [][]string) {
	r := newRigWith(t, func(c *Config) {
		c.Keep = map[string]time.Duration{"hearing": time.Second}
		c.ModelTimeout = 30 * time.Second
	}, func(r *rig) {
		r.model.hold = make(chan struct{})
		p := *r.mind.Policy()
		p.Reframe = reframe
		r.mind.SetPolicy(&p)
	})
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.hear("utt-1", "anybody here?", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "the thought held", func() bool { return r.model.held.Load() == 1 })
	// Heard while it is held, past utt-1's lifetime on hearing's clock.
	r.hear("utt-2", "I am here.", now.Add(2*time.Second), now.Add(2500*time.Millisecond))
	if reframe {
		eventually(t, "the thought framed anew", func() bool { return r.model.held.Load() == 2 })
	} else {
		time.Sleep(300 * time.Millisecond)
	}
	close(r.model.hold)
	want := 1
	if !reframe {
		want = 2
	}
	eventually(t, "answered", func() bool { return len(r.model.got()) == want })
	var out [][]string
	for _, req := range r.model.got() {
		var texts []string
		msgs := req["messages"].([]any)
		for _, m := range msgs {
			if parts, ok := m.(map[string]any)["content"].([]any); ok {
				for _, p := range parts {
					texts = append(texts, p.(map[string]any)["text"].(string))
				}
			}
		}
		out = append(out, texts)
	}
	return r, out
}

// UNIT-136: under a policy that reframes, new percepts withdraw the thought
// in flight (the seat sees its caller go) and the next request carries the
// old percepts and the new — the old ones whatever their channel's lifetime.
func TestReframeWithdrawsAndCarries(t *testing.T) {
	t.Parallel()
	r, reqs := heldThenHeard(t, true)
	if r.model.withdrawn.Load() != 1 {
		t.Fatalf("withdrawn at the model: %d", r.model.withdrawn.Load())
	}
	if len(reqs) != 1 || len(reqs[0]) != 2 || !strings.HasSuffix(reqs[0][0], `"anybody here?"`) || !strings.HasSuffix(reqs[0][1], `"I am here."`) {
		t.Fatalf("the reframed request: %q", reqs)
	}
	eventually(t, "remembered", func() bool { return len(r.threads.all()) >= 3 })
	c := r.mind.Counts.Snapshot()
	if c["reframed"] != 1 || c["withdrawn"] != 0 || c["thoughts"] != 1 || c["expired"] != 0 {
		t.Fatalf("counts: %v", c)
	}
	if l := r.log.lines("no thought: new percepts, the thought withdrawn to be framed anew"); len(l) != 1 {
		t.Fatalf("log: %v", l)
	}
	if l := r.log.lines("percepts carried into the next thought"); len(l) != 1 || l[0]["percepts"] != float64(1) {
		t.Fatalf("log: %v", l)
	}
}

// Without the knob nothing changes: the held thought is answered as it
// was framed, and what came meanwhile is the next thought.
func TestNoReframeWithoutTheKnob(t *testing.T) {
	t.Parallel()
	r, reqs := heldThenHeard(t, false)
	if r.model.withdrawn.Load() != 0 {
		t.Fatal("a thought withdrawn without the knob")
	}
	if len(reqs[0]) != 1 || !strings.HasSuffix(reqs[0][0], `"anybody here?"`) || !strings.HasSuffix(reqs[1][len(reqs[1])-1], `"I am here."`) {
		t.Fatalf("requests: %q", reqs)
	}
	eventually(t, "both answers taken", func() bool { return r.mind.Counts.Thoughts.Load() >= 2 })
	if c := r.mind.Counts.Snapshot(); c["reframed"] != 0 || c["thoughts"] != 2 {
		t.Fatalf("counts: %v", c)
	}
}
