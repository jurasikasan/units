package brain

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// UNIT-282: a repeat is one only to a mind that has the telling before it.

func (r *rig) room(n int, texts ...string) {
	now := time.Now().UTC()
	for i, text := range texts {
		r.send("/senses/sight", "sightrecog.recognition-complete", map[string]any{
			"request_id": fmt.Sprint("room", n, "-", i), "input_type": "description", "is_state": true, "visit": "v1",
			"source": fmt.Sprint("urn:space:flat:", i, ":"), "text": text, "started_at": stamp(now), "ended_at": stamp(now)})
	}
}

// Told once and long out of the recall, the kitchen reaches the model again on
// a look around; still recalled, it is a repeat.
func TestAStateOutOfTheRecallIsToldAgain(t *testing.T) {
	t.Parallel()
	for _, low := range []int{0, 3} {
		r := newRig(t, func(c *Config) { c.Recall, c.RecallLow = 6, low })
		thoughts := func(n int) {
			t.Helper()
			eventually(t, fmt.Sprint(n, " thoughts"), func() bool { return len(r.log.lines("thought")) == n })
			time.Sleep(50 * time.Millisecond) // remembered
		}
		r.room(1, "a kitchen")
		thoughts(1)
		r.hearNow("u1", "hello")
		thoughts(2) // join, kitchen, thought, hello, thought: 5 entries
		r.room(2, "a kitchen")
		eventually(t, "a repeat", func() bool { return r.mind.Counts.Repeats.Load() == 1 })
		r.quiet(2)
		r.hearNow("u2", "and again") // 7: a sliding window begins at the kitchen, a standing one after it
		thoughts(3)
		r.room(3, "a kitchen")
		n := 3
		if low == 0 {
			eventually(t, "a repeat at the edge", func() bool { return r.mind.Counts.Repeats.Load() == 2 })
			r.hearNow("u3", "where are you?")
			thoughts(4)
			if all := strings.Join(messagesOf(r.model.got()[3]), ""); strings.Count(all, "a kitchen") != 1 {
				t.Fatalf("a repeat, and not before it: %s", all)
			}
			r.room(4, "a kitchen")
			n = 4
		}
		thoughts(n + 1)
		req := r.model.got()[n]
		if all := strings.Join(messagesOf(req), ""); strings.Count(all, "a kitchen") != 1 || !strings.Contains(userParts(t, req)[0]["text"].(string), "a kitchen") {
			t.Fatalf("low %d: %s", low, all)
		}
		// Told again it is in the recall again.
		repeats := r.mind.Counts.Repeats.Load()
		r.room(5, "a kitchen")
		eventually(t, "a repeat again", func() bool { return r.mind.Counts.Repeats.Load() == repeats+1 })
		r.quiet(n + 1)
		if c := r.mind.Counts.Snapshot(); c["told_again"] != 1 {
			t.Fatalf("counts: %v", c)
		}
	}
}

// Looking around again and again in an unchanged room ends, though the recall
// is smaller than the room.
func TestLookingAroundMakesNoLoop(t *testing.T) {
	t.Parallel()
	for _, acts := range []int{1, 4} {
		body := &handyBody{}
		var r *rig
		looks := 1
		body.during = func(context.Context, string) {
			looks++
			n := looks
			// Space answers a look once the act is done.
			time.AfterFunc(40*time.Millisecond, func() { r.room(n, "a table", "a window", "a stove", "a cat") })
		}
		r = rowRig(t, acts, body, callsInTurn("look_around"), func(c *Config) { c.Recall = 3 })
		r.room(1, "a table", "a window", "a stove", "a cat")
		eventually(t, "a second look", func() bool { return len(r.model.got()) >= 2 })
		time.Sleep(time.Second)
		before := len(r.model.got())
		time.Sleep(700 * time.Millisecond)
		if n := len(r.model.got()); n != before || n > 6 || r.mind.Counts.ToldAgain.Load() == 0 {
			t.Fatalf("acts %d: %d requests, then %d: %v", acts, before, n, r.mind.Counts.Snapshot())
		}
		// Something happens, and the room is told again, once.
		r.hearNow("u1", "hm")
		eventually(t, "a thought", func() bool { return len(r.model.got()) > before })
		time.Sleep(time.Second)
		before = len(r.model.got())
		time.Sleep(500 * time.Millisecond)
		if n := len(r.model.got()); n != before {
			t.Fatalf("acts %d: it goes on, %d then %d", acts, before, n)
		}
	}
}

// A state let go before any thought took it was told to nobody: the body fell
// asleep, or it was pushed out of its buffer. One that waits, or is being thought about, is
// a repeat.
func TestAStateNobodyWasToldIsNew(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	pol := r.mind.Policy()
	r.mind.SetPolicy(nil)
	r.room(1, "a kitchen")
	r.fellAsleep()
	eventually(t, "let go", func() bool { return r.mind.Counts.Unthought.Load() == 1 })
	r.mind.SetPolicy(pol)
	r.room(2, "a kitchen")
	r.quiet(1)

	r = newRigWith(t, nil, func(r *rig) { r.model.delay = 400 * time.Millisecond })
	r.room(1, "a kitchen")
	r.room(2, "a kitchen") // waits
	eventually(t, "asked", func() bool { return r.model.inFlight.Load() == 1 })
	r.room(3, "a kitchen") // being thought about
	r.quiet(1)
	if c := r.mind.Counts.Snapshot(); c["repeats"] != 2 || c["told_again"] != 0 {
		t.Fatalf("counts: %v", c)
	}
}

// The buffers tell a telling that its percept was dropped.
func TestADroppedStateIsLost(t *testing.T) {
	t.Parallel()
	b := &Buffers{KeepDefault: time.Second, Max: 1, Counts: &Counts{}}
	at := time.Now()
	add := func(after time.Duration) *telling {
		tl := &telling{waiting: true}
		b.Add(Percept{Channel: "sight", Started: at.Add(after), Ended: at.Add(after), telling: tl})
		return tl
	}
	over, old := add(0), add(100*time.Millisecond)
	last := add(5 * time.Second)
	if !over.unseen || !old.unseen || last.unseen || !last.waiting || b.Counts.Overflow.Load() != 1 || b.Counts.Expired.Load() != 1 {
		t.Fatalf("%+v %+v %+v", over, old, last)
	}
}
