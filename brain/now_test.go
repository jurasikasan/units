package brain

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// states is what body://now reads: one sense's word, since second n.
func states(text string, n int) string {
	raw, _ := json.Marshal([]State{{Channel: "within", Text: text, Since: time.Date(2026, 12, 31, 10, 0, n, 0, time.UTC)}})
	return string(raw)
}

const (
	saysDry = "You are dry now."
	saysWet = "You are wet through now."
)

// Each request ends with what is so as it is made: true after it changed,
// told once however long it is so, and in no memory.
func TestEachThoughtIsToldWhatIsSoNow(t *testing.T) {
	t.Parallel()
	body := &handyBody{}
	body.says("[]")
	r := rowRig(t, 1, body, callsInTurn("skip_turn"), nil)
	for i, says := range []string{saysDry, saysWet, saysWet, saysDry} {
		body.says(states(says, i))
		r.hearNow("u"+string(rune('0'+i)), "a coffee, please")
		r.quiet(i + 1)
		req := r.model.got()[i]
		if last := lastMessage(req); last["role"] != "user" || last["content"] != says {
			t.Fatalf("request %d ends with %v, want %q", i+1, last, says)
		}
		told := 0
		for _, m := range req["messages"].([]any) {
			if strings.HasPrefix(textOf(m.(map[string]any)), "You are ") && strings.HasSuffix(textOf(m.(map[string]any)), " now.") {
				told++
			}
		}
		if told != 1 {
			t.Fatalf("request %d tells it %d times", i+1, told)
		}
	}
	if kept := strings.Join(r.kept(), "\n"); strings.Contains(kept, "You are dry") || strings.Contains(kept, "You are wet") {
		t.Fatalf("remembered: %s", kept)
	}
	if l := r.log.lines("thought")[1]; l["now"] != saysWet {
		t.Fatalf("log: %v", l)
	}
}

// Several senses say it each in a message of its own, a gated one none; going
// on from an act's answer, they come after it.
func TestSeveralSensesSayWhatIsSoNow(t *testing.T) {
	t.Parallel()
	body := &handyBody{}
	body.says(`[{"channel": "within", "text": "You are dry now."}, {"channel": "smell", "text": "It smells of smoke."}, {"channel": "touch", "text": "The floor is cold."}, {"channel": "sight", "text": " "}]`)
	r := rowRig(t, 3, body, callsInTurn("look_around", "skip_turn"), func(c *Config) { c.Closed = map[string]bool{"smell": true} })
	r.hearNow("u1", "how are you?")
	r.quiet(2)
	msgs := r.model.got()[1]["messages"].([]any)
	var last []string
	for _, m := range msgs[len(msgs)-3:] {
		last = append(last, m.(map[string]any)["role"].(string)+": "+textOf(m.(map[string]any)))
	}
	if !strings.HasPrefix(last[0], "tool: ") || last[1] != "user: "+saysDry || last[2] != "user: The floor is cold." {
		t.Fatalf("ends with %q", last)
	}
}

// A body whose senses say nothing, one that has no such resource and one that
// is gone: nothing is said.
func TestNothingIsSaidOfNow(t *testing.T) {
	t.Parallel()
	none, null := &handyBody{}, &handyBody{}
	none.says("[]")
	null.says("null")
	for name, body := range map[string]*handyBody{"none": none, "null": null, "older": {}} {
		r := rowRig(t, 1, body, callsInTurn("skip_turn"), nil)
		r.hearNow("u1", "hello")
		r.quiet(1)
		if last := lastMessage(r.model.got()[0]); !strings.Contains(textOf(last), "hello") {
			t.Fatalf("%s: ends with %v", name, last)
		}
		if n := r.mind.Counts.Snapshot()["body_errors"]; n != 0 {
			t.Fatalf("%s: %d errors", name, n)
		}
	}
	r := newRigWith(t, nil, func(r *rig) { r.mind.Body = &Body{URL: "http://127.0.0.1:1/mcp"} })
	r.hearNow("u1", "hello")
	r.quiet(1)
	if last := lastMessage(r.model.got()[0]); !strings.Contains(textOf(last), "hello") {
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

// A turn that stands is made anew when what is so changes, with nothing
// perceived: the telling last, under an id of its own until the next change.
func TestLiveWhatIsSoNowChanges(t *testing.T) {
	t.Parallel()
	body := &handyBody{}
	body.says(states(saysDry, 0))
	r, door := liveRig(t, body, nil)
	first := r.turn(door, "dry", func(t *seatTurn) bool { return t.has(saysDry) })
	body.says(states(saysWet, 1))
	sent := time.Now()
	r.send("/bodies/a/within", "withinrecog.current-state", map[string]any{"text": saysWet})
	wet := r.turn(door, "wet", func(t *seatTurn) bool { return t.has(saysWet) })
	if took := wet.at.Sub(sent); took > time.Second || wet.has(saysDry) {
		t.Fatalf("after %v: %q", took, wet.lines())
	}
	now := time.Now().UTC()
	r.hear("u1", "a coffee, please", now, now)
	heard := r.turn(door, "words", func(t *seatTurn) bool { return t.has("a coffee, please") })
	lines, id := heard.lines(), func(t *seatTurn) string { return t.ids[len(t.ids)-1] }
	if lines[len(lines)-1] != "user: "+saysWet || len(heard.ids) != len(lines)+1 {
		t.Fatalf("it is last: %q %q", lines, heard.ids)
	}
	if id(heard) != id(wet) || id(wet) == id(first) || !strings.HasPrefix(id(wet), "now-within-") {
		t.Fatalf("ids: %q %q %q", id(first), id(wet), id(heard))
	}
	eventually(t, "the words remembered", func() bool { return len(r.kept()) == 1 })
}

// It starts no thought by itself.
func TestWhatIsSoNowStartsNoThought(t *testing.T) {
	t.Parallel()
	body := &handyBody{}
	body.says(states(saysWet, 0))
	r := rowRig(t, 3, body, callsInTurn("skip_turn"), nil)
	r.send("/bodies/a/within", "withinrecog.current-state", map[string]any{"text": saysWet})
	r.quiet(0)
}
