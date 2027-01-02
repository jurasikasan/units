package space

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"
)

// doing is a body's state changed: on its host, and told on its stream.
func (r *rig) doing(name, text string) {
	r.t.Helper()
	r.bodies.mu.Lock()
	s := r.bodies.self[name]
	was := s.State
	s.State = nil
	if text != "" {
		s.State = &Doing{Text: text}
	}
	now := s.State
	r.bodies.mu.Unlock()
	r.event(name, "body.state-changed", map[string]any{"state": now, "was": was})
}

func (r *rig) looks(name string) []packet {
	r.t.Helper()
	r.bodies.taken()
	r.event(name, "body.act-complete", map[string]any{"tool": "look_around", "args": map[string]any{"organs": []string{"eye"}}})
	return r.bodies.taken()
}

// UNIT-318: what a body does is seen by the others there once, as it changes,
// and by whoever looks around in the location's own record: its appearance,
// with the picture, is the same record before and after.
func TestWhatOthersAreDoing(t *testing.T) {
	r := newRig(t)
	pic := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg)
	for name, words := range map[string]string{"a": "a tall woman", "b": "a small man", "c": "a dog", "ghost": ""} {
		r.bodies.make(name, words, true)
	}
	r.bodies.looks("a", json.RawMessage(`[{"type":"text","text":"a girl in a blue dress"},{"type":"image_url","image_url":{"url":"`+pic+`"}}]`))
	r.put("a", "square")
	r.put("b", "square")
	r.put("ghost", "square")
	r.put("c", "tavern")
	before := r.looks("b")
	same(t, "a body doing nothing in particular is as ever", told(before), []string{
		"b eye: urn:body:a: *a girl in a blue dress", "b eye: urn:body:a: *"})

	r.doing("a", "asleep, her head on the desk")
	same(t, "b sees it change, once, an occurrence; nobody else, and no picture", told(r.bodies.taken()), []string{
		"b eye: urn:body:a: is now: asleep, her head on the desk",
		"ghost eye: urn:body:a: is now: asleep, her head on the desk"})
	after := r.looks("b")
	same(t, "on a look around it is in the place's own record, a state", told(after)[0],
		"b eye: urn:space:square: *This is Square. a: asleep, her head on the desk.")
	same(t, "and how a looks is what it was, to the last field", after[0].Pack[1:], before[0].Pack)
	same(t, "looked at again, all is the same", r.looks("b"), after)
	same(t, "a is not told what a does", len(told(r.looks("a"))), 1)

	r.doing("ghost", "humming")
	same(t, "one nobody sees does it unseen", told(r.bodies.taken()), []string(nil))
	same(t, "on a look around too", r.looks("b"), after)

	r.doing("b", "reading")
	r.bodies.taken()
	r.put("c", "square")
	c := told(r.bodies.taken())
	same(t, "one who comes in sees who is doing what", c[0], "c eye: urn:space:square: *This is Square. a: asleep, her head on the desk. b: reading.")

	r.put("b", "tavern")
	r.bodies.taken()
	r.put("b", "square")
	var toC []string
	for _, l := range told(r.bodies.taken()) {
		if l[0] == 'c' {
			toC = append(toC, l)
		}
	}
	same(t, "one put in a place doing something is seen so", toC, []string{"c eye: urn:body:b: *a small man",
		"c eye: urn:space:square: *This is Square. a: asleep, her head on the desk. b: reading."})

	r.doing("a", "")
	same(t, "it ends", told(r.bodies.taken())[0], "b eye: urn:body:a: is no longer: asleep, her head on the desk")
	same(t, "b, back, has nothing more of it", told(r.looks("b"))[0], "b eye: urn:body:a: *a girl in a blue dress")

	// A start of space tells what is there as states only, nobody's doing as news.
	r.restart()
	if err := r.world.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range told(r.bodies.taken()) {
		if l == "c eye: urn:space:square: *This is Square. b: reading." {
			n++
		}
	}
	same(t, "after a restart", n, 1)
}

// One who gets up and leaves is seen to get up where it was, and is seen doing
// nothing where it comes.
func TestGetsUpAndGoes(t *testing.T) {
	r := newRig(t)
	r.doorAndGate()
	for name, looks := range map[string]string{"a": "a tall woman", "b": "a short man", "c": "a dog"} {
		r.bodies.make(name, looks, true)
	}
	r.put("a", "inn")
	r.put("b", "inn")
	r.put("c", "street")
	r.doing("a", "sitting at a table")
	r.bodies.taken()
	same(t, "a place with exits is told once", told(r.looks("b"))[0], "b eye: urn:space:inn: *This is The Inn. a: sitting at a table.")
	r.goes("a", "inn", "gate")
	same(t, "refused, it sits there still", told(r.looks("b"))[0], "b eye: urn:space:inn: *This is The Inn. a: sitting at a table.")
	r.bodies.taken()
	r.act("a", "go", map[string]string{"exit": "door"})
	r.doing("a", "") // the body's own, once it has its answer
	var others []string
	for _, l := range told(r.bodies.taken()) {
		if l[0] != 'a' {
			others = append(others, l)
		}
	}
	same(t, "seen", others, []string{
		"b eye: urn:body:a: is no longer: sitting at a table", "b eye: urn:body:a: leaves by door",
		"c eye: urn:body:a: comes in by gate", "c eye: urn:body:a: *a tall woman"})
}

// UNIT-319: one who wakes is told what is there now, by ear and by eye, as on
// a look around of both; what came while it slept is there, what left is not.
func TestWakes(t *testing.T) {
	r := newRig(t)
	for name, looks := range map[string]string{"a": "a tall woman", "b": "a short man", "c": "a dog"} {
		r.bodies.make(name, looks, true)
	}
	r.put("a", "tavern")
	r.put("b", "tavern")
	r.doing("a", "asleep")
	r.event("a", "body.fell-asleep", map[string]any{"by": "itself"})
	r.put("b", "square")
	r.put("c", "tavern")
	r.doing("a", "")
	r.bodies.taken()
	r.event("a", "body.woke", map[string]any{"by": "words", "source": "urn:body:c:", "text": "You wake up"})
	woke := r.bodies.taken()
	r.event("a", "body.act-complete", map[string]any{"tool": "look_around", "args": map[string]any{"organs": []string{"ear", "eye"}}})
	same(t, "as on a look around", woke, r.bodies.taken())
	organs, seen := map[string]bool{}, map[string]bool{}
	for _, p := range woke {
		same(t, "the sleeper only", p.Body, "a")
		organs[p.Organ] = true
		for _, rec := range p.Pack {
			seen[rec.BaseName] = true
		}
	}
	same(t, "both organs", organs, map[string]bool{"ear": true, "eye": true})
	same(t, "c came, b is gone", []bool{seen["urn:body:c:"], seen["urn:body:b:"]}, []bool{true, false})
}
