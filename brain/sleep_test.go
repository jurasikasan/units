package brain

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// UNIT-319: a body that sleeps. Its one tool asleep is wake_up, and the model
// here calls it whenever it is offered: asked too early, she wakes at once.

func sleepyBody() *handyBody {
	return &handyBody{only: []string{"speak_aloud", "fall_asleep", "pick_up"}}
}

func (f *handyBody) setTools(names ...string) {
	f.srv.RemoveTools("speak_aloud", "fall_asleep", "pick_up", "wake_up")
	f.gets(names...)
}

func (r *rig) fellAsleep() {
	r.send("/bodies/ann", "body.fell-asleep", map[string]any{"since": stamp(time.Now()), "by": "itself"})
}

// woken is the telling a body gives on waking.
func (r *rig) woken(text string) {
	now := stamp(time.Now())
	r.send("/bodies/ann/proprioception", "propriorecog.recognition-complete", map[string]any{"request_id": text,
		"input_type": "description", "source": "urn:body:ann:", "text": text, "started_at": now, "ended_at": now})
}

// The thought after fall_asleep is not asked, whether the word of it comes
// while the act is done or once it was answered; what she heard before is let
// go; what wakes her, and the telling of it, start a thought.
func TestFallingAsleepEndsTheRow(t *testing.T) {
	t.Parallel()
	for _, late := range []bool{false, true} {
		t.Run(fmt.Sprint("late ", late), func(t *testing.T) {
			body := sleepyBody()
			var r *rig
			body.during = func(_ context.Context, tool string) {
				if tool != "fall_asleep" {
					return
				}
				body.setTools("wake_up")
				if late {
					time.AfterFunc(60*time.Millisecond, r.fellAsleep)
					return
				}
				r.hearNow("u2", "one more thing")
				r.room(1, "a lamp")
				r.fellAsleep()
			}
			r = rowRig(t, 4, body, callsInTurn("fall_asleep", "wake_up"), func(c *Config) { c.Settle = 150 * time.Millisecond })
			r.hearNow("u1", "good night")
			r.quiet(1)
			if got := body.did(); got != "fall_asleep" {
				t.Fatalf("done: %s", got)
			}
			if r.mind.Buffered() != 0 {
				t.Fatalf("%d wait", r.mind.Buffered())
			}
			if n := r.mind.Counts.Unthought.Load(); !late && n != 2 || late && n != 0 {
				t.Fatalf("unthought: %d", n)
			}
			r.hearNow("u3", "Ann, wake up")
			r.woken("You wake up")
			eventually(t, "a thought on waking", func() bool { return body.did() == "fall_asleep wake_up" })
			all := strings.Join(messagesOf(r.model.got()[1]), "\n")
			if !strings.Contains(all, "Ann, wake up") || !strings.Contains(all, "You wake up") || strings.Contains(all, "one more thing") {
				t.Fatalf("asked with: %s", all)
			}
		})
	}
}

// What wakes her while the thought she fell asleep in still ends is kept.
func TestWokenBeforeTheThoughtEnded(t *testing.T) {
	t.Parallel()
	body := sleepyBody()
	var r *rig
	body.during = func(_ context.Context, tool string) {
		if tool == "fall_asleep" {
			r.fellAsleep()
			r.hearNow("u2", "Ann!")
			eventually(t, "heard", func() bool { return r.mind.Buffered() == 1 })
		}
	}
	r = rowRig(t, 4, body, callsInTurn("fall_asleep", "pick_up", "none"), nil)
	r.hearNow("u1", "good night")
	eventually(t, "a thought of it", func() bool { return len(r.model.got()) >= 2 })
	if all := strings.Join(messagesOf(r.model.got()[1]), "\n"); !strings.Contains(all, "Ann!") {
		t.Fatalf("asked with: %s", all)
	}
}

// Put to sleep while the model thinks: the thought is withdrawn and not made
// again; a state it held is told again on waking.
func TestPutToSleepMidThought(t *testing.T) {
	t.Parallel()
	r := newRigWith(t, nil, func(r *rig) { r.model.hold = make(chan struct{}) })
	r.room(1, "a lamp")
	eventually(t, "the model asked", func() bool { return r.model.held.Load() == 1 })
	r.fellAsleep()
	eventually(t, "withdrawn", func() bool { return r.model.withdrawn.Load() == 1 && r.mind.Counts.Withdrawn.Load() == 1 })
	time.Sleep(300 * time.Millisecond)
	if n := r.model.held.Load(); n != 1 {
		t.Fatalf("asked %d times", n)
	}
	close(r.model.hold)
	r.room(2, "a lamp")
	r.quiet(1)
	if all := strings.Join(messagesOf(r.model.got()[0]), "\n"); !strings.Contains(all, "a lamp") {
		t.Fatalf("asked with: %s", all)
	}
}

// An answer in and held is not acted once she sleeps, and what held it, its
// end never heard, does not hold the thought on waking.
func TestPutToSleepHeld(t *testing.T) {
	t.Parallel()
	body := sleepyBody()
	r := rowRig(t, 4, body, callsInTurn("pick_up"), func(c *Config) {
		c.Attention = map[string]Level{"hearing": Reframe}
		c.MaxWait = 5 * time.Second
	})
	r.model.delay = 150 * time.Millisecond
	r.room(1, "a lamp")
	eventually(t, "the model asked", func() bool { return r.model.inFlight.Load() == 1 })
	r.startHearing("u1", time.Now())
	r.quiet(1)
	r.fellAsleep()
	eventually(t, "withdrawn", func() bool { return r.mind.Counts.Withdrawn.Load() == 1 })
	if c := r.mind.Counts.Snapshot(); body.did() != "" || c["reframed"] != 0 {
		t.Fatalf("done: %q, %v", body.did(), c)
	}
	r.woken("You wake up")
	began := time.Now()
	eventually(t, "a thought on waking", func() bool { return len(r.model.got()) >= 2 })
	if d := time.Since(began); d > 2*time.Second {
		t.Fatalf("held for %s", d)
	}
}

// Somebody else's act that put her to sleep is no news to her asleep.
func TestPutToSleepThroughHerBody(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	r.fellAsleep()
	r.send("/bodies/ann", "body.act-complete", map[string]any{"tool": "fall_asleep", "started_at": stamp(time.Now()), "ended_at": stamp(time.Now())})
	r.quiet(0)
	r.woken("You wake up")
	r.quiet(1)
	r.send("/bodies/ann", "body.act-complete", map[string]any{"tool": "pick_up", "started_at": stamp(time.Now()), "ended_at": stamp(time.Now())})
	r.quiet(2)
}

// A realtime seat keeps its turn, with waking up in it, and what was perceived.
func TestAsleepAtARealtimeSeat(t *testing.T) {
	t.Parallel()
	body := sleepyBody()
	r, door := liveRig(t, body, nil)
	r.hearNow("u1", "good night")
	r.turn(door, "a turn", func(s *seatTurn) bool { return strings.Contains(toolNames(s.req), "fall_asleep") })
	body.setTools("wake_up")
	r.fellAsleep()
	got := r.turn(door, "a turn asleep", func(s *seatTurn) bool { return toolNames(s.req) == "wake_up" })
	if all := strings.Join(messagesOf(got.req), "\n"); !strings.Contains(all, "good night") {
		t.Fatalf("the turn: %s", all)
	}
	if c := r.mind.Counts.Snapshot(); c["unthought"] != 0 || c["withdrawn"] != 0 {
		t.Fatalf("counts: %v", c)
	}
}
