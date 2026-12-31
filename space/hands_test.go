package space

import (
	"context"
	"net/http"
	"testing"
)

// UNIT-274: a holder's body is told all its hands hold, a cup with no server
// too, by id and in the words of its appearance, each time that changes and
// only then: picked up, given, dropped, put, described anew, removed.
func TestHandsAreToldWhatTheyHold(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "a tall woman", true)
	r.bodies.make("b", "a short man", true)
	r.put("a", "tavern")
	r.put("b", "tavern")
	same(t, "come in, their hands are told empty", r.bodies.handsTold(), []string{"a: ", "b: "})

	r.do(http.MethodPut, "/things/coffee-1", map[string]any{"location": "tavern", "appearance": []any{
		map[string]any{"type": "text", "text": "a cup of\n black coffee"},
		map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/png;base64,iVBORw0KGgo="}},
		map[string]any{"type": "text", "text": "steaming"}}})
	r.do(http.MethodPut, "/things/phone", phone(map[string]any{"location": "tavern"}))
	same(t, "lying there, they are in nobody's", r.bodies.handsTold(), []string(nil))

	r.act("a", "pick_up", map[string]string{"thing": "coffee-1"})
	r.act("a", "pick_up", map[string]string{"thing": "phone"})
	const cup, tel = "coffee-1 (a cup of black coffee steaming)", "phone (a black phone with a cracked screen)"
	same(t, "picked up: all it holds each time", r.bodies.handsTold(), []string{"a: " + cup, "a: " + cup + ", " + tel})
	r.act("a", "pick_up", map[string]string{"thing": "phone"})
	r.world.Reconcile(context.Background())
	r.put("a", "square")
	r.put("a", "tavern")
	same(t, "refused, reconciled, walked with: nothing new", r.bodies.handsTold(), []string(nil))

	r.act("a", "give", map[string]string{"thing": "coffee-1", "to": "b"})
	same(t, "given: both are told", r.bodies.handsTold(), []string{"a: " + tel, "b: " + cup})
	r.act("a", "drop", map[string]string{"thing": "phone"})
	same(t, "dropped", r.bodies.handsTold(), []string{"a: "})

	p := phone(map[string]any{"held_by": "b", "state": "broken"})
	r.do(http.MethodPut, "/things/phone", p)
	same(t, "put into b's by the world, broken: told, not mounted", []any{r.bodies.handsTold(), len(r.bodies.held("b"))},
		[]any{[]string{"b: " + cup + ", " + tel}, 0})
	r.do(http.MethodPut, "/things/coffee-1", map[string]any{"description": "an empty cup", "held_by": "b"})
	same(t, "drunk: described anew", r.bodies.handsTold(), []string{"b: coffee-1 (an empty cup), " + tel})
	r.do(http.MethodDelete, "/things/phone", nil)
	same(t, "removed", r.bodies.handsTold(), []string{"b: coffee-1 (an empty cup)"})

	r.do(http.MethodDelete, "/occupants/b", nil)
	same(t, "out of the world: nobody tells", r.bodies.handsTold(), []string{"b: untold"})
	r.put("b", "tavern")
	same(t, "back: it holds it still", r.bodies.handsTold(), []string{"b: coffee-1 (an empty cup)"})
	made := r.bodies.make("b", "a short man", true)
	r.event("b", "body.made", map[string]any{"body": made})
	same(t, "made anew: told again", r.bodies.handsTold(), []string{"b: coffee-1 (an empty cup)"})

	r.bodies.mu.Lock()
	r.bodies.self["b"].Hands = nil
	r.bodies.mu.Unlock()
	r.world.Reconcile(context.Background())
	same(t, "a telling missed is made good by a reconcile", r.bodies.handsTold(), []string{"b: coffee-1 (an empty cup)"})
}

// A body host of before is not told, and nothing is wrong with that.
func TestAnOlderBodyHostIsNotTold(t *testing.T) {
	r := newRig(t)
	r.bodies.older = true
	r.bodies.make("a", "a tall woman", true)
	r.put("a", "tavern")
	r.do(http.MethodPut, "/things/cup", map[string]any{"description": "a cup", "held_by": "a"})
	r.world.Reconcile(context.Background())
	same(t, "told nothing, no error counted", []any{r.bodies.handsTold(), r.world.Counts.Errors.Load()}, []any{[]string(nil), int64(0)})
}
