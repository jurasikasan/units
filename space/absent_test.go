package space

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// asked is a PUT of an occupant as given, and where it then is.
func (r *rig) asked(name string, in map[string]string) (int, string) {
	r.t.Helper()
	code, out := r.do(http.MethodPut, "/occupants/"+name, in)
	var o struct{ Location, Error string }
	_ = json.Unmarshal(out, &o)
	return code, o.Location + o.Error
}

// UNIT-329: space alone knows where one is. Asked only that a body be in the
// world, it leaves it where it is, whatever door it has gone through since; out
// of the world it remembers where it was, over a restart, and it comes back there.
func TestWhereOneIsIsSpacesToKnow(t *testing.T) {
	r := newRig(t)
	yard := Location{Name: "yard", Title: "Yard", Sources: []Source{}}
	_, _ = r.store.PutLocation(context.Background(), yard, false)
	_, _ = r.store.PutLocation(context.Background(), Location{Name: "square", Title: "Square", Sources: []Source{},
		Exits: []Exit{{Name: "gate", To: "yard", Appearance: Words("a gate")}}}, false)
	r.bodies.make("a", "a tall woman", true)
	r.bodies.make("b", "a short man", true)
	url := r.bodies.url("a")
	code, why := r.asked("a", map[string]string{"body": url})
	same(t, "never in the world, and no place named", []any{code, why}, []any{400, "unknown_location: no such location: a was never in the world, say where it comes in"})
	code, _ = r.asked("a", map[string]string{"location": "square"})
	same(t, "nor whose body", code, 400)
	r.put("a", "square")
	r.put("b", "yard")

	same(t, "through the gate", r.goes("a", "square", "gate"), "")
	r.bodies.taken()
	for _, in := range []map[string]string{{"body": url}, {}} {
		code, at := r.asked("a", in)
		same(t, "asked that it be in the world, right after: where it went", []any{code, at, len(r.bodies.taken())}, []any{200, "yard", 0})
	}
	code, at := r.asked("a", map[string]string{"location": "tavern"})
	same(t, "a wish to have it elsewhere, its body as it was", []any{code, at, r.where("a").Body}, []any{200, "tavern", url})
	r.put("a", "yard")
	r.bodies.taken()

	r.do(http.MethodDelete, "/occupants/a", nil)
	var left []string
	for _, p := range r.bodies.taken() {
		for _, rec := range p.Pack {
			left = append(left, p.Body+": "+rec.BaseName+" "+rec.String)
		}
	}
	same(t, "out of the world: b sees it vanish", left, []string{"b: urn:body:a: has left"})
	code, _ = r.do(http.MethodGet, "/occupants/a", nil)
	same(t, "it is nowhere", code, 404)
	r.restart()
	_, out := r.do(http.MethodGet, "/absent/a", nil)
	var gone Absent
	_ = json.Unmarshal(out, &gone)
	same(t, "but where it was is known, over a restart too", []any{gone.Name, gone.Location, gone.Body, gone.Left.IsZero()}, []any{"a", "yard", url, false})
	code, at = r.asked("a", map[string]string{})
	same(t, "it comes in there", []any{code, at}, []any{201, "yard"})
	_, out = r.do(http.MethodGet, "/absent", nil)
	same(t, "and is absent no more", string(out), "[]\n")

	r.do(http.MethodDelete, "/occupants/a", nil)
	r.do(http.MethodDelete, "/occupants/b", nil)
	code, _ = r.do(http.MethodDelete, "/locations/yard", nil)
	same(t, "a place only remembered may go", code, 204)
	code, _ = r.asked("a", map[string]string{})
	same(t, "one that was there is to be told where", code, 400)
	code, at = r.asked("a", map[string]string{"location": "square"})
	same(t, "and comes in there", []any{code, at}, []any{201, "square"})
	code, _ = r.do(http.MethodDelete, "/absent/b", nil)
	same(t, "forgotten", code, 204)
	code, _ = r.do(http.MethodDelete, "/absent/b", nil)
	same(t, "and not there to forget again", code, 404)
}

// UNIT-329: what a place was changed to stays, over a restart and its seed.
func TestAChangedPlaceStaysChanged(t *testing.T) {
	r := newRig(t)
	code, _ := r.do(http.MethodPut, "/locations/tavern", map[string]any{"title": "The Burnt Tavern"})
	same(t, "written anew", code, 200)
	r.restart()
	made, err := Seed(context.Background(), r.store, []Location{tavern()})
	l, _ := r.store.Location(context.Background(), "tavern")
	same(t, "as it was changed", []any{len(made), err, l.Title, len(l.Sources)}, []any{0, error(nil), "The Burnt Tavern", 0})
}

// UNIT-329: a store that fails at the start leaves no empty world that says it is
// well: nothing is done, and it is read as soon as the store is back.
func TestAStoreDownAtTheStart(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "a tall woman", true)
	r.put("a", "tavern")
	r.do(http.MethodPut, "/things/cup", map[string]any{"description": "a cup", "location": "tavern"})
	r.restart()
	r.store.down = true
	same(t, "the start fails", r.world.Reload(context.Background()) != nil, true)
	code, _ := r.do(http.MethodGet, "/health", nil)
	same(t, "and is said", code, 503)
	code, _ = r.do(http.MethodPost, "/things/cup/take", map[string]string{"by": "a"})
	same(t, "an act is an error, not that a is nobody here", code, 502)
	r.store.down = false
	same(t, "the store back, a acts", r.act("a", "pick_up", map[string]string{"thing": "cup"}), "")
	code, _ = r.do(http.MethodGet, "/health", nil)
	same(t, "well", code, 200)
}
