package brain

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"
)

// UNIT-326: what the mind had no time for waits by how many newer ones there
// are, for minutes, with no policy too, and a flood stays bounded.

// asBuilt gives a rig the buffers a spec makes.
func asBuilt(t *testing.T, spec Spec) func(*Config) {
	t.Helper()
	spec.Senses = []string{"s"}
	b, err := NewHost(HostConfig{}, nil, slog.Default()).Build("a", spec)
	if err != nil {
		t.Fatal(err)
	}
	return func(c *Config) {
		c.Keep, c.KeepDefault, c.BufferMax, c.TellMissed = b.Cfg.Keep, b.Cfg.KeepDefault, b.Cfg.BufferMax, b.Cfg.TellMissed
		c.Quiet, c.Attention = b.Cfg.Quiet, b.Cfg.Attention
		c.Recall = 0 // a request holds what is new alone
		c.ModelTimeout = time.Minute
	}
}

// newLines are the texts of a request's messages but the first, in order.
func newLines(req map[string]any) (out []string) {
	for _, m := range req["messages"].([]any)[1:] {
		out = append(out, textOf(m.(map[string]any)))
	}
	return out
}

func (r *rig) asked(n int) {
	r.t.Helper()
	eventually(r.t, strconv.Itoa(n)+" requests held", func() bool { return r.model.held.Load() == int32(n) })
}

func (r *rig) buffers(n int) {
	r.t.Helper()
	eventually(r.t, strconv.Itoa(n)+" waiting", func() bool { return r.mind.Buffered() == n })
}

// Said twice while the model thinks for half a minute: both are thought about;
// with a term of its own, as the spec says.
func TestSaidWhileItThinksIsThoughtAbout(t *testing.T) {
	t.Parallel()
	for keep, want := range map[string]int{"": 2, "60s": 2, "hearing:5s": 1} {
		t.Run("keep "+keep, func(t *testing.T) {
			t.Parallel()
			r := newRigWith(t, asBuilt(t, Spec{Keep: keep}), func(r *rig) { r.model.hold = make(chan struct{}) })
			at := time.Now().UTC()
			say := func(text string, after time.Duration) { r.hear(text, text, at.Add(after), at.Add(after+time.Second)) }
			say("hello", 0)
			r.asked(1)
			say("where is the key", 5*time.Second)
			say("are you there", 29*time.Second)
			r.buffers(want)
			close(r.model.hold)
			eventually(t, "the next thought", func() bool { return len(r.model.got()) == 2 })
			got := strings.Join(newLines(r.model.got()[1]), "\n")
			if strings.Contains(got, "where is the key") != (want == 2) || !strings.Contains(got, "are you there") {
				t.Fatalf("thought about: %s", got)
			}
			if c := r.mind.Counts.Snapshot(); c["expired"] != int64(2-want) || c["overflow"] != 0 {
				t.Fatalf("counts: %v", c)
			}
		})
	}
}

// With no policy the same tail waits, written nowhere; a policy set is asked
// about it at once, nothing more having come, each percept with its own time.
func TestWhoeverTakesOverHasTheTail(t *testing.T) {
	t.Parallel()
	r := newRigWith(t, asBuilt(t, Spec{}), nil)
	pol := r.mind.Policy()
	r.mind.SetPolicy(nil)
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)
	line := func(i int) string {
		return "[" + at.Add(time.Duration(i)*time.Second).Format("15:04:05.000") + ` hearing] "word ` + strconv.Itoa(i) + `"`
	}
	r.startHearing("never ends", at)
	for i := range 40 {
		then := at.Add(time.Duration(i) * time.Second)
		r.hear(strconv.Itoa(i), "word "+strconv.Itoa(i), then, then)
	}
	eventually(t, "the older pushed out", func() bool { return r.mind.Counts.Overflow.Load() == 8 })
	r.buffers(32)
	if len(r.model.got()) != 0 || len(r.threads.all()) != 0 || r.mind.Counts.Unthought.Load() != 0 {
		t.Fatalf("with nobody to think: %d requests, memory %v", len(r.model.got()), r.threads.all())
	}
	r.mind.SetPolicy(pol)
	r.quiet(1)
	got := newLines(r.model.got()[0])
	if len(got) != 32 || got[0] != line(8) || got[31] != line(39) {
		t.Fatalf("%d lines: %q", len(got), got)
	}
}

// What starts no thought starts none for a new policy either; it goes with the
// next.
func TestAQuietTailStartsNothing(t *testing.T) {
	t.Parallel()
	r := newRigWith(t, asBuilt(t, Spec{Tick: "sight:no"}), nil)
	pol := r.mind.Policy()
	r.mind.SetPolicy(nil)
	r.see("s1", "a hall", time.Now().UTC(), "")
	r.signal("n1", "a rustle", "low")
	r.buffers(2)
	r.mind.SetPolicy(pol)
	r.quiet(0)
	r.signal("n2", "a siren", "high")
	r.quiet(1)
	if got := strings.Join(newLines(r.model.got()[0]), "\n"); !strings.Contains(got, "a hall") || !strings.Contains(got, "a rustle") || !strings.Contains(got, "a siren") {
		t.Fatalf("asked with: %s", got)
	}
}

// An act's answer is not gone on from by a policy set later.
func TestARowEndsWithItsPolicy(t *testing.T) {
	t.Parallel()
	body := &handyBody{}
	var r *rig
	body.during = func(context.Context, string) { r.mind.SetPolicy(nil) }
	r = rowRig(t, 4, body, callsInTurn("look_around"), nil)
	pol := r.mind.Policy()
	r.hearNow("u1", "look")
	eventually(t, "it acted", func() bool { return len(r.log.lines("thought")) == 1 && len(r.threads.all()) >= 4 })
	r.startHearing("u2", time.Now()) // taken by the loop after the act's end
	eventually(t, "taken", func() bool { return len(r.events) == 0 })
	time.Sleep(50 * time.Millisecond)
	r.mind.SetPolicy(pol)
	r.quiet(1)
}

// A flood while it thinks: the next thought is of the last of each channel,
// also when each of them has the thought framed anew. What went is counted,
// logged in a line, and told when the spec says so.
func TestAFloodIsBounded(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		spec Spec
	}{
		{"waiting", Spec{}},
		{"told", Spec{TellMissed: true}},
		{"framed anew", Spec{TellMissed: true, Attention: "hearing:reframe"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			const n = 1000
			r := newRigWith(t, asBuilt(t, c.spec), func(r *rig) { r.model.hold = make(chan struct{}) })
			at := time.Now().UTC()
			r.hear("first", "first", at, at)
			r.asked(1)
			for i := range n {
				then := at.Add(time.Duration(i+1) * time.Millisecond)
				r.hear(strconv.Itoa(i), "word "+strconv.Itoa(i), then, then)
			}
			lost := func() int { return int(r.mind.Counts.Overflow.Load()) }
			want := n - DefaultBufferMax
			if c.spec.Attention != "" {
				want++ // the first is carried, and goes before the newer
			}
			eventually(t, "the older let go", func() bool { return lost() == want })
			close(r.model.hold)
			eventually(t, "a thought of the last", func() bool {
				got := r.model.got()
				return len(got) > 0 && strings.Contains(strings.Join(newLines(got[len(got)-1]), "\n"), "word 999")
			})
			reqs := r.model.got()
			got := newLines(reqs[len(reqs)-1])
			told := got[0] == MissedLine(want)
			if told {
				got = got[1:]
			}
			if told != c.spec.TellMissed || len(got) != DefaultBufferMax || !strings.Contains(got[0], "word 968") {
				t.Fatalf("told %v, %d lines, the first %q", told, len(got), got[0])
			}
			if l := r.log.lines("percepts let go unthought"); len(l) != 1 {
				t.Fatalf("logged: %v", l)
			}
			eventually(t, "remembered", func() bool { return len(r.log.lines("thought")) == len(reqs) })
			if l := r.log.lines("thought"); l[len(l)-1]["missed"] != float64(want) {
				t.Fatalf("the thought's line: %v", l[len(l)-1])
			}
			for _, k := range r.kept() {
				if strings.Contains(k, "not conscious") {
					t.Fatalf("remembered: %q", k)
				}
			}
			r.hearNow("after", "after") // told once
			eventually(t, "the next", func() bool { return len(r.model.got()) == len(reqs)+1 })
			if got := newLines(r.model.got()[len(reqs)]); len(got) != 1 || !strings.Contains(got[0], "after") {
				t.Fatalf("the next thought: %q", got)
			}
		})
	}
}

// A thought that had no answer told nobody: the next says it again.
func TestMissedIsToldByAThoughtThatWasAnswered(t *testing.T) {
	t.Parallel()
	r := newRigWith(t, asBuilt(t, Spec{TellMissed: true, BufferMax: 1}), func(r *rig) { r.model.hold = make(chan struct{}) })
	r.mind.SetPolicy(&Policy{Model: Model{URL: "http://127.0.0.1:1", Name: "nobody"}})
	pol := *r.mind.Policy()
	r.mind.SetPolicy(nil)
	r.hearNow("u1", "one")
	r.hearNow("u2", "two")
	eventually(t, "one let go", func() bool { return r.mind.Counts.Overflow.Load() == 1 })
	r.mind.SetPolicy(&pol)
	eventually(t, "the model did not answer", func() bool { return r.mind.Counts.ModelErrors.Load() == 1 })
	next := &fakeModel{}
	r.policyAt(next)
	r.hearNow("u3", "three")
	eventually(t, "asked", func() bool { return len(next.got()) == 1 })
	if got := newLines(next.got()[0]); len(got) != 2 || got[0] != "(1 thing happened before this that you were not conscious of)" {
		t.Fatalf("asked with: %q", got)
	}
}

// Asleep the tail of a body nobody plays goes, as any: whoever takes over has
// what woke it, and is told.
func TestTheTailGoesInSleep(t *testing.T) {
	t.Parallel()
	r := newRigWith(t, asBuilt(t, Spec{TellMissed: true}), nil)
	pol := r.mind.Policy()
	r.mind.SetPolicy(nil)
	r.hearNow("u1", "good night")
	r.hearNow("u2", "sleep well")
	r.buffers(2)
	r.fellAsleep()
	eventually(t, "let go", func() bool { return r.mind.Counts.Unthought.Load() == 2 })
	r.woken("You wake up")
	r.buffers(1)
	r.mind.SetPolicy(pol)
	r.quiet(1)
	if got := newLines(r.model.got()[0]); len(got) != 2 || got[0] != MissedLine(2) || !strings.Contains(got[1], "You wake up") {
		t.Fatalf("asked with: %q", got)
	}
}
