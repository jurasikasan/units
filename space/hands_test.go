package space

import (
	"context"
	"net/http"
	"testing"
)

// UNIT-329: what a body holds is asked of space, and is told whole. The body is
// told only that it is another now, by what is not its own act; whatever word
// is lost, whoever is made or started anew, who asks is answered what is so.
func TestABodyAsksWhatItHolds(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "a tall woman", true)
	r.bodies.make("b", "a short man", true)
	r.put("a", "tavern")
	r.put("b", "tavern")
	same(t, "come in, they ask", r.bodies.heldTold(), []string{"a =", "b ="})

	r.do(http.MethodPut, "/things/coffee-1", map[string]any{"location": "tavern", "appearance": []any{
		map[string]any{"type": "text", "text": "a cup of\n black coffee"},
		map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/png;base64,iVBORw0KGgo="}},
		map[string]any{"type": "text", "text": "steaming"}}})
	r.do(http.MethodPut, "/things/phone", phone(map[string]any{"location": "tavern"}))
	same(t, "lying there, they are nobody's", r.bodies.heldTold(), []string(nil))

	code, _ := r.do(http.MethodPost, "/things/coffee-1/take", map[string]string{"by": "a"})
	same(t, "picked up: the one who acts is answered, not told", []any{code, r.bodies.heldTold()}, []any{204, []string(nil)})
	r.act("a", "pick_up", map[string]string{"thing": "phone"})
	const cup, tel = "coffee-1 (a cup of black coffee steaming)", "phone (a black phone with a cracked screen) @http://phone:8080/mcp"
	same(t, "what it holds, with no server too", r.bodies.heldTold(), []string{"a =" + cup + ", " + tel})
	was := r.bodies.held("a")["phone"].Since
	r.world.Reconcile(context.Background())
	r.put("a", "square")
	r.put("a", "tavern")
	same(t, "reconciled, walked with: nothing is another", r.bodies.heldTold(), []string(nil))

	r.act("a", "give", map[string]string{"thing": "coffee-1", "to": "b"})
	same(t, "given: who has it now is told, and learns by whom", r.bodies.heldTold(), []string{"b =" + cup + " by a", "a =" + tel})
	r.act("a", "give", map[string]string{"thing": "phone", "to": "b"})
	r.act("b", "give", map[string]string{"thing": "phone", "to": "a"})
	same(t, "given back: held since another time", r.bodies.held("a")["phone"].Since.After(was), true)
	r.bodies.heldTold()
	r.do(http.MethodPut, "/things/phone", phone(map[string]any{"held_by": "b"}))
	same(t, "moved by the world from one to the other, given by nobody", r.bodies.heldTold(), []string{"a =", "b =" + cup + " by a, " + tel})
	since := r.bodies.held("b")["coffee-1"].Since
	r.do(http.MethodPut, "/things/coffee-1", map[string]any{"description": "an empty cup", "held_by": "b"})
	same(t, "drunk: described anew, held as it was", []any{r.bodies.heldTold(), r.bodies.held("b")["coffee-1"].Since},
		[]any{[]string{"b =coffee-1 (an empty cup) by a, " + tel}, since})
	r.do(http.MethodDelete, "/things/phone", nil)
	same(t, "removed", r.bodies.heldTold(), []string{"b =coffee-1 (an empty cup) by a"})

	r.do(http.MethodDelete, "/occupants/b", nil)
	same(t, "out of the world: nobody says", r.bodies.heldTold(), []string{"b in no world"})
	r.do(http.MethodPut, "/things/coffee-1", map[string]any{"description": "a broken cup", "held_by": "b"})
	same(t, "nor while it is out", r.bodies.heldTold(), []string(nil))
	r.put("b", "tavern")
	same(t, "back: it holds it still", r.bodies.heldTold(), []string{"b =coffee-1 (a broken cup) by a"})
	r.restart()
	r.bodies.asks("b")
	same(t, "space started anew: the same", r.bodies.heldTold(), []string{"b =coffee-1 (a broken cup) by a"})
	same(t, "no error in any of it", r.world.Counts.Errors.Load(), int64(0))
}
