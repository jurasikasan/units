package space

import (
	"context"
	"net/http"
	"testing"
)

// A holder's body is told what it holds by what is not its own act, one thing
// at a time; and all of it, whole, when it comes in, is made anew or has it
// otherwise.
func TestAHolderIsToldWhatItHolds(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "a tall woman", true)
	r.bodies.make("b", "a short man", true)
	r.put("a", "tavern")
	r.put("b", "tavern")
	same(t, "come in, they are told of nothing held", r.bodies.heldTold(), []string{"a =", "b ="})

	r.do(http.MethodPut, "/things/coffee-1", map[string]any{"location": "tavern", "appearance": []any{
		map[string]any{"type": "text", "text": "a cup of\n black coffee"},
		map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/png;base64,iVBORw0KGgo="}},
		map[string]any{"type": "text", "text": "steaming"}}})
	r.do(http.MethodPut, "/things/phone", phone(map[string]any{"location": "tavern"}))
	same(t, "lying there, they are nobody's", r.bodies.heldTold(), []string(nil))

	r.act("a", "pick_up", map[string]string{"thing": "coffee-1"})
	r.act("a", "pick_up", map[string]string{"thing": "phone"})
	const cup, tel = "coffee-1 (a cup of black coffee steaming)", "phone (a black phone with a cracked screen) @http://phone:8080/mcp"
	same(t, "picked up with no server too: the act's answer", inShort(r.bodies.held("a")["coffee-1"]), cup)
	r.world.Reconcile(context.Background())
	r.put("a", "square")
	r.put("a", "tavern")
	same(t, "reconciled, walked with: it knows already", r.bodies.heldTold(), []string(nil))

	r.act("a", "give", map[string]string{"thing": "coffee-1", "to": "b"})
	same(t, "given: who takes it is asked, by whom", r.bodies.heldTold(), []string{"b +" + cup + " by a"})
	r.do(http.MethodPut, "/things/phone", phone(map[string]any{"held_by": "b"}))
	same(t, "moved by the world from one to the other", r.bodies.heldTold(), []string{"a -phone", "b +" + tel})
	r.do(http.MethodPut, "/things/coffee-1", map[string]any{"description": "an empty cup", "held_by": "b"})
	same(t, "drunk: described anew", r.bodies.heldTold(), []string{"b +coffee-1 (an empty cup)"})
	r.do(http.MethodDelete, "/things/phone", nil)
	same(t, "removed", r.bodies.heldTold(), []string{"b -phone"})

	r.do(http.MethodDelete, "/occupants/b", nil)
	same(t, "out of the world: nobody tells", r.bodies.heldTold(), []string{"b untold"})
	r.do(http.MethodPut, "/things/coffee-1", map[string]any{"description": "a broken cup", "held_by": "b"})
	same(t, "nor while it is out", r.bodies.heldTold(), []string(nil))
	r.put("b", "tavern")
	same(t, "back: it holds it still", r.bodies.heldTold(), []string{"b =coffee-1 (a broken cup)"})
	made := r.bodies.make("b", "a short man", true)
	r.event("b", "body.made", map[string]any{"body": made})
	same(t, "made anew: told again", r.bodies.heldTold(), []string{"b =coffee-1 (a broken cup)"})
	r.bodies.acted("b", "drop", ToHolder{ID: "coffee-1"})
	r.world.Reconcile(context.Background())
	same(t, "a word missed is made good by a reconcile", r.bodies.heldTold(), []string{"b =coffee-1 (a broken cup)"})
	same(t, "no error in any of it", r.world.Counts.Errors.Load(), int64(0))
}
