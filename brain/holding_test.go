package brain

import (
	"strings"
	"testing"
	"time"
)

const (
	noThings = `{"things":[],"since":"2026-12-31T10:00:00Z"}`
	oneCup   = `{"things":[{"id":"coffee-1","description":"a cup of black coffee"}],"since":"2026-12-31T10:00:01Z"}`
	twoOf    = `{"things":[{"id":"coffee-1","description":"a cup of\nblack coffee"},{"id":"rock"}],"since":"2026-12-31T10:00:02Z"}`

	saysNone = "Your hands are empty now."
	saysCup  = "In your hands now: coffee-1 (a cup of black coffee)."
	saysTwo  = "In your hands now: coffee-1 (a cup of black coffee); rock."
)

// UNIT-274: each request ends with what the hands hold as it is made: true
// after they changed, told once however long it is so, and in no memory. All
// before it begins as the request before did.
func TestEachThoughtIsToldWhatTheHandsHold(t *testing.T) {
	body := &handyBody{}
	body.holds(noThings)
	r := rowRig(t, 1, body, callsInTurn("skip_turn"), nil)
	for i, c := range []struct{ holds, says string }{{noThings, saysNone}, {oneCup, saysCup}, {oneCup, saysCup}, {twoOf, saysTwo}, {noThings, saysNone}} {
		body.holds(c.holds)
		r.hearNow("u"+string(rune('0'+i)), "a coffee, please")
		r.quiet(i + 1)
		req := r.model.got()[i]
		if last := lastMessage(req); last["role"] != "user" || last["content"] != c.says {
			t.Fatalf("request %d ends with %v, want %q", i+1, last, c.says)
		}
		told := 0
		for _, m := range req["messages"].([]any) {
			if s, _ := m.(map[string]any)["content"].(string); strings.Contains(s, "hands") {
				told++
			}
		}
		if told != 1 {
			t.Fatalf("request %d tells of the hands %d times", i+1, told)
		}
	}
	if kept := strings.Join(r.kept(), "\n"); strings.Contains(kept, "hands") {
		t.Fatalf("remembered: %s", kept)
	}
	if l := r.log.lines("thought")[1]; l["hands"] != saysCup {
		t.Fatalf("log: %v", l)
	}
}

// Going on from an act's answer, the hands come after it.
func TestARowIsToldWhatTheHandsHold(t *testing.T) {
	body := &handyBody{}
	body.holds(oneCup)
	r := rowRig(t, 3, body, callsInTurn("look_around", "skip_turn"), nil)
	r.hearNow("u1", "what have you got?")
	r.quiet(2)
	msgs := r.model.got()[1]["messages"].([]any)
	before := msgs[len(msgs)-2].(map[string]any)
	if last := lastMessage(r.model.got()[1]); last["content"] != saysCup || before["role"] != "tool" {
		t.Fatalf("ends with %v, %v", before, last)
	}
}

// A body nobody told, one that has no such resource and one that is gone:
// nothing is said of hands, not that they are empty.
func TestHandsNobodyTellsAreNotSpokenOf(t *testing.T) {
	untold := &handyBody{}
	untold.holds("null")
	for name, body := range map[string]*handyBody{"untold": untold, "older": {}} {
		r := rowRig(t, 1, body, callsInTurn("skip_turn"), nil)
		r.hearNow("u1", "hello")
		r.quiet(1)
		if last := lastMessage(r.model.got()[0]); strings.Contains(textOf(last), "hands") || !strings.Contains(textOf(last), "hello") {
			t.Fatalf("%s: ends with %v", name, last)
		}
		if n := r.mind.Counts.Snapshot()["body_errors"]; n != 0 {
			t.Fatalf("%s: %d errors", name, n)
		}
	}
	r := newRigWith(t, nil, func(r *rig) { r.mind.Body = &Body{URL: "http://127.0.0.1:1/mcp"} })
	r.hearNow("u1", "hello")
	r.quiet(1)
	if last := lastMessage(r.model.got()[0]); strings.Contains(textOf(last), "hands") {
		t.Fatalf("gone: ends with %v", last)
	}
}

func textOf(m map[string]any) string {
	s, _ := m["content"].(string)
	parts, _ := m["content"].([]any)
	for _, p := range parts {
		w, _ := p.(map[string]any)["text"].(string)
		s += w
	}
	return s
}

// A turn that stands is made anew when the hands change, with nothing
// perceived: the telling last, under an id of its own until the next change.
func TestLiveHandsChange(t *testing.T) {
	body := &handyBody{}
	body.holds(noThings)
	r, door := liveRig(t, body, nil)
	first := r.turn(door, "empty hands", func(t *seatTurn) bool { return t.has(saysNone) })
	changed := func(now string) {
		body.holds(now)
		r.send("/bodies/a", "body.hands-changed", map[string]any{"hands": nil})
	}
	sent := time.Now()
	changed(oneCup)
	cup := r.turn(door, "the cup", func(t *seatTurn) bool { return t.has(saysCup) })
	if took := cup.at.Sub(sent); took > time.Second || cup.has(saysNone) {
		t.Fatalf("after %v: %q", took, cup.lines())
	}
	now := time.Now().UTC()
	r.hear("u1", "a coffee, please", now, now)
	heard := r.turn(door, "words", func(t *seatTurn) bool { return t.has("a coffee, please") })
	lines, id := heard.lines(), func(t *seatTurn) string { return t.ids[len(t.ids)-1] }
	if lines[len(lines)-1] != "user: "+saysCup || len(heard.ids) != len(lines)+1 {
		t.Fatalf("the hands are last: %q %q", lines, heard.ids)
	}
	if id(heard) != id(cup) || id(cup) == id(first) || id(cup) == "" {
		t.Fatalf("ids: %q %q %q", id(first), id(cup), id(heard))
	}
	eventually(t, "the words remembered", func() bool { return len(r.kept()) == 1 })
}

// A thought in its turn is not started by the hands: who gave the thing is seen.
func TestHandsStartNoThought(t *testing.T) {
	body := &handyBody{}
	body.holds(oneCup)
	r := rowRig(t, 3, body, callsInTurn("skip_turn"), nil)
	r.send("/bodies/a", "body.hands-changed", map[string]any{"hands": nil})
	r.quiet(0)
}
