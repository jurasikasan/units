package space

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

func exit(name, to, words string) map[string]any {
	return map[string]any{"name": name, "to": to, "appearance": []any{map[string]any{"type": "text", "text": words}}}
}

// doorAndGate makes an inn and a street that lead to each other: the inn's door, the
// street's gate.
func (r *rig) doorAndGate() {
	r.t.Helper()
	code, out := r.do(http.MethodPut, "/locations/inn", map[string]any{"title": "The Inn", "exits": []any{
		exit("door", "street", "a door to the street"), exit("hatch", "cellar", "a hatch in the floor")}})
	same(r.t, "an exit to a place not made yet is taken: "+string(out), code, http.StatusCreated)
	code, _ = r.do(http.MethodPut, "/locations/street", map[string]any{"title": "Long Street", "exits": []any{
		exit("gate", "inn", "the gate of an inn")}})
	same(r.t, "and the other leads back", code, http.StatusCreated)
}

// told is what each organ took, as "body organ: bn words", a state marked *.
func told(ps []packet) []string {
	var out []string
	for _, p := range ps {
		for _, rec := range p.Pack {
			mark := ""
			if rec.IsState {
				mark = "*"
			}
			if rec.IsState != (rec.Visit != "") {
				mark = "?"
			}
			out = append(out, p.Body+" "+p.Organ+": "+rec.BaseName+" "+mark+rec.String)
		}
	}
	return out
}

// goes is a body asking to go through an exit of from: why it did not, or "".
func (r *rig) goes(body, from, exit string) string {
	r.t.Helper()
	code, out := r.do(http.MethodPost, "/occupants/"+body+"/go", map[string]string{"from": from, "exit": exit})
	var e struct{ Error string }
	switch code {
	case http.StatusConflict:
		_ = json.Unmarshal(out, &e)
	case http.StatusOK:
		var o Occupant
		_ = json.Unmarshal(out, &o)
		same(r.t, "answered with where it is now", o, r.where(body))
	default:
		r.t.Fatalf("go: %d %s", code, out)
	}
	return e.Error
}

func (r *rig) where(name string) Occupant {
	r.t.Helper()
	code, out := r.do(http.MethodGet, "/occupants/"+name, nil)
	var o Occupant
	if err := json.Unmarshal(out, &o); err != nil || code != http.StatusOK {
		r.t.Fatalf("GET /occupants/%s: %d %s", name, code, out)
	}
	return o
}

// UNIT-284: a body goes through an exit with what it holds, sees the place it
// comes to; those left see it go, those there see it come, each told once.
func TestGoThroughAnExit(t *testing.T) {
	r := newRig(t)
	r.doorAndGate()
	for name, looks := range map[string]string{"a": "a tall woman", "b": "a short man", "c": "a dog"} {
		r.bodies.make(name, looks, true)
	}
	r.put("a", "inn")
	same(t, "one put in a place with exits sees what place it is, and them", told(r.bodies.taken()), []string{
		"a eye: urn:space:inn: *This is The Inn.", "a eye: urn:space:inn:door: *a door to the street",
		"a eye: urn:space:inn:hatch: *a hatch in the floor"})
	r.put("b", "inn")
	r.put("c", "street")
	r.do(http.MethodPut, "/things/phone", phone(map[string]any{"held_by": "a"}))
	before := r.where("a")
	r.bodies.taken()
	events := len(r.pub.said())

	r.act("a", "go", map[string]string{"exit": "door"})
	same(t, "a leaves, b sees by what; c sees it come and by what; a sees the street", told(r.bodies.taken()), []string{
		"b eye: urn:body:a: leaves by door",
		"c eye: urn:body:a: comes in by gate",
		"a eye: urn:space:street: *This is Long Street.", "a eye: urn:space:street:gate: *the gate of an inn",
		"a eye: urn:body:c: *a dog",
		"c eye: urn:body:a: *a tall woman"})
	same(t, "told as any move", r.pub.said()[events:], []string{"space.left a inn", "space.entered a street"})
	now := r.where("a")
	same(t, "in the street since the walk", []any{now.Location, now.Body, now.Entered.After(before.Entered)}, []any{"street", before.Body, true})
	same(t, "with what it held", len(r.bodies.held("a")), 1)
	same(t, "hearing follows: a's mouth", r.bodies.targets("a"), map[string]string{"c": r.bodies.ear("c")})
	same(t, "nobody left hears it, nor it them", []int{len(r.bodies.targets("b")), len(r.bodies.targets("c"))}, []int{0, 1})

	r.put("a", "street")
	same(t, "an equal PUT leaves entered_at and tells nobody", []any{r.where("a").Entered.Equal(now.Entered), len(r.bodies.taken())}, []any{true, 0})
	r.event("a", "body.act-complete", map[string]any{"tool": "look_around", "args": map[string]any{"organs": []string{"eye"}}})
	same(t, "looking around, it is told what place it is", told(r.bodies.taken())[0], "a eye: urn:space:street: *This is Long Street.")

	r.put("a", "inn")
	same(t, "put elsewhere by whoever runs the world: no way it went", told(r.bodies.taken())[0], "c eye: urn:body:a: has left")
}

func TestGoRefusedTruthfully(t *testing.T) {
	r := newRig(t)
	r.doorAndGate()
	r.bodies.make("a", "a tall woman", true)
	r.bodies.make("b", "a short man", true)
	r.put("a", "inn")
	r.put("b", "inn")
	before := r.where("a")
	r.bodies.taken()
	events := len(r.pub.said())
	refused := func(what, exit, why string) {
		t.Helper()
		same(t, what, r.goes("a", "inn", exit), why)
		same(t, what+": the answer says so, and nothing else does", len(r.bodies.taken()), 0)
	}
	refused("no such exit here", "gate", "There is no exit called gate here.")
	refused("one to a place never made", "hatch", "The hatch leads nowhere.")
	same(t, "an exit is part of the place", r.act("a", "pick_up", map[string]string{"thing": "door"}), "The door is part of the place and cannot be picked up.")
	code, _ := r.do(http.MethodDelete, "/locations/street", nil)
	same(t, "a place that exits lead to is taken away all the same", code, http.StatusNoContent)
	refused("and they lead nowhere then", "door", "The door leads nowhere.")
	same(t, "nothing moved, nothing told", []any{r.where("a"), len(r.pub.said())}, []any{before, events})
	same(t, "counted", r.world.Counts.Refused.Load(), int64(4))

	r.do(http.MethodPut, "/locations/street", map[string]any{"title": "Street"})
	r.event("a", "body.act-complete", map[string]any{"tool": "go", "args": map[string]string{"exit": "door"}})
	same(t, "what its stream tells of a go moves nobody", []any{r.where("a"), len(r.bodies.taken())}, []any{before, 0})
	for what, in := range map[string]map[string]string{"no exit": {"from": "inn"}, "no place": {"exit": "door"}} {
		code, _ = r.do(http.MethodPost, "/occupants/a/go", in)
		same(t, what, code, http.StatusBadRequest)
	}
	code, _ = r.do(http.MethodPost, "/occupants/nobody/go", map[string]string{"from": "inn", "exit": "door"})
	same(t, "nobody of that name", code, http.StatusNotFound)

	r.act("a", "go", map[string]string{"exit": "door"})
	same(t, "made anew, the door leads there", r.where("a").Location, "street")
}

// UNIT-327: a step made in the inn and come to its turn after its maker was put
// in the yard, which has a door too, takes nobody out of the yard.
func TestALateStep(t *testing.T) {
	r := newRig(t)
	r.doorAndGate()
	r.do(http.MethodPut, "/locations/yard", map[string]any{"title": "Yard", "exits": []any{exit("door", "street", "a door")}})
	r.bodies.make("a", "a tall woman", true)
	r.put("a", "inn")
	r.world.mu.Lock() // something else is being done
	answer := make(chan string)
	go func() { answer <- r.goes("a", "inn", "door") }()
	o, prev, err := r.store.PutOccupant(context.Background(), Occupant{Name: "a", Location: "yard", Body: r.where("a").Body})
	if err != nil {
		t.Fatal(err)
	}
	r.world.enter(context.Background(), o, prev, put)
	r.world.mu.Unlock()
	same(t, "told why", <-answer, "You are not in inn any more, and did not go through its door.")
	same(t, "it is where it was put", r.where("a"), o)
}

// UNIT-327: an act nobody waits for any more when its turn comes is not done;
// one whose turn came is done whole, whoever asked gone.
func TestAskedAndGivenUp(t *testing.T) {
	r := newRig(t)
	r.doorAndGate()
	r.bodies.make("a", "a tall woman", true)
	r.bodies.make("b", "a short man", true)
	r.put("a", "inn")
	r.put("b", "inn")
	r.do(http.MethodPut, "/things/phone", phone(map[string]any{"location": "inn"}))
	r.do(http.MethodPut, "/things/rock", map[string]any{"appearance": []any{map[string]any{"type": "text", "text": "a rock"}}, "held_by": "a"})
	before := r.where("a")
	r.bodies.taken()
	gone, cancel := context.WithCancel(context.Background())
	acts := map[string]func(context.Context) error{
		"go":   func(ctx context.Context) error { _, err := r.world.Go(ctx, "a", "inn", "door"); return err },
		"take": func(ctx context.Context) error { _, err := r.world.Take(ctx, "phone", "a"); return err },
		"drop": func(ctx context.Context) error { _, err := r.world.Drop(ctx, "rock", "a"); return err },
		"give": func(ctx context.Context) error { _, err := r.world.Give(ctx, "rock", "a", "b"); return err },
	}
	r.world.mu.Lock()
	errs := make(chan error, len(acts))
	for _, act := range acts {
		go func() { errs <- act(gone) }()
	}
	cancel()
	r.world.mu.Unlock()
	for range acts {
		if err := <-errs; !errors.Is(err, context.Canceled) {
			t.Fatalf("given up: %v", err)
		}
	}
	phoneNow, _ := r.store.Thing(context.Background(), "phone")
	rock, _ := r.store.Thing(context.Background(), "rock")
	same(t, "nothing done, nobody told", []any{r.where("a"), phoneNow.Location, rock.HeldBy, len(r.bodies.taken())}, []any{before, "inn", "a", 0})

	gone, cancel = context.WithCancel(context.Background())
	r.world.Store = hangsUp{r.store, cancel}
	_, err := r.world.Go(gone, "a", "inn", "door")
	same(t, "begun", []any{err, gone.Err(), r.where("a").Location}, []any{nil, context.Canceled, "street"})
	same(t, "it is done whole", told(r.bodies.taken())[:2], []string{"b eye: urn:body:a: leaves by door", "a eye: urn:space:street: *This is Long Street."})
}

// hangsUp is a store during whose work the one who asked goes.
type hangsUp struct {
	Store
	cancel func()
}

func (h hangsUp) PutOccupant(ctx context.Context, o Occupant) (Occupant, *Occupant, error) {
	h.cancel()
	return h.Store.PutOccupant(ctx, o)
}

// How one is seen to come where no exit, or more than one, leads back; and one
// with no appearance goes unseen.
func TestSeenToCome(t *testing.T) {
	r := newRig(t)
	r.doorAndGate()
	r.bodies.make("a", "a tall woman", true)
	r.bodies.make("ghost", "", true)
	r.bodies.make("c", "a dog", true)
	r.put("c", "street")
	come := func(exits ...any) string {
		t.Helper()
		r.do(http.MethodPut, "/locations/street", map[string]any{"title": "Street", "exits": exits})
		r.put("a", "inn")
		r.bodies.taken()
		r.act("a", "go", map[string]string{"exit": "door"})
		return told(r.bodies.taken())[0]
	}
	same(t, "no way back", come(exit("lane", "square", "a lane")), "c eye: urn:body:a: comes in")
	same(t, "two ways back: which, nobody can tell", come(exit("gate", "inn", "a gate"), exit("window", "inn", "a window")), "c eye: urn:body:a: comes in")
	same(t, "one", come(exit("window", "inn", "a window")), "c eye: urn:body:a: comes in by window")

	r.put("ghost", "inn")
	r.bodies.taken()
	r.act("ghost", "go", map[string]string{"exit": "door"})
	for _, line := range told(r.bodies.taken()) {
		if line[:6] != "ghost " {
			t.Fatalf("one never seen goes unseen: %s", line)
		}
	}
	same(t, "but goes", r.where("ghost").Location, "street")
}

func TestExitsHeldToTheContract(t *testing.T) {
	r := newRig(t)
	words := []any{map[string]any{"type": "text", "text": "a lamp"}}
	lamp := map[string]any{"name": "lamp", "sense": "sight", "content": words}
	for what, exits := range map[string][]any{
		"no name":                 {exit("", "square", "a door")},
		"a name twice":            {exit("door", "square", "a door"), exit("door", "tavern", "a door")},
		"a source's name":         {exit("lamp", "square", "a door")},
		"leading to no name":      {exit("door", "", "a door")},
		"leading to itself":       {exit("door", "attic", "a door")},
		"no appearance":           {map[string]any{"name": "door", "to": "square"}},
		"a picture by link":       {map[string]any{"name": "door", "to": "square", "appearance": []any{map[string]any{"type": "image_url", "image_url": map[string]string{"url": "https://example.com/a.png"}}}}},
		"what no eye takes of it": {map[string]any{"name": "door", "to": "square", "appearance": []any{map[string]any{"type": "input_audio"}}}},
	} {
		code, _ := r.do(http.MethodPut, "/locations/attic", map[string]any{"title": "Attic", "sources": []any{lamp}, "exits": exits})
		same(t, what, code, http.StatusBadRequest)
	}
	code, _ := r.do(http.MethodPut, "/locations/attic", map[string]any{"title": "Attic", "sources": []any{lamp}, "exits": []any{exit("door", "square", "a door")}})
	same(t, "one held to it", code, http.StatusCreated)
	_, out := r.do(http.MethodGet, "/locations/attic", nil)
	var l Location
	_ = json.Unmarshal(out, &l)
	same(t, "given back", []any{len(l.Exits), l.Exits[0].Name, l.Exits[0].To}, []any{1, "door", "square"})
	r.do(http.MethodPut, "/locations/attic", map[string]any{"title": "Attic"})
	l, _ = r.store.Location(context.Background(), "attic")
	same(t, "written whole: a PUT without them clears them", len(l.Exits), 0)
	_, out = r.do(http.MethodGet, "/locations/square", nil)
	var raw map[string]any
	_ = json.Unmarshal(out, &raw)
	_, told := raw["exits"]
	same(t, "a location without exits tells none", told, false)
}
