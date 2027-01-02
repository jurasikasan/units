package space

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jurasikasan/units/shared/events"
)

// What space tells of things on space_events, ce_subject the thing's id.
const (
	TypeThingMade     = "space.thing-made"
	TypeThingMoved    = "space.thing-moved"
	TypeThingPickedUp = "space.thing-picked-up"
	TypeThingDropped  = "space.thing-dropped"
	TypeThingGiven    = "space.thing-given"
	TypeThingBroken   = "space.thing-broken"
	TypeThingMended   = "space.thing-mended"
	TypeThingRemoved  = "space.thing-removed"
)

// ErrNoHolder is a thing put on nobody in the world.
var ErrNoHolder = errors.New("held_by is no occupant")

// PutThing is a thing written whole by whoever runs the world: made, or
// moved, broken, mended. Headers nil keeps those kept. It is told on
// space_events and to the bodies of who held it and who holds it now, and seen
// by the eyes where it comes to lie.
func (w *World) PutThing(ctx context.Context, t Thing) (now Thing, created bool, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.ready(ctx); err != nil {
		return Thing{}, false, err
	}
	was, err := w.Store.Thing(ctx, t.ID)
	var prev *Thing
	switch {
	case err == nil:
		prev = &was
		if t.Headers == nil && t.Server != nil {
			t.Headers = was.Headers
		}
		if t.HeldBy == was.HeldBy {
			t.GivenBy = was.GivenBy
		}
	case !errors.Is(err, ErrNotFound):
		return Thing{}, false, err
	}
	if t.Headers == nil {
		t.Headers = map[string]string{}
	}
	if t, err = t.Check(); err != nil {
		return Thing{}, false, err
	}
	if t.HeldBy != "" && w.here[t.HeldBy] == nil && (prev == nil || prev.HeldBy != t.HeldBy) {
		// One who left the world may go on holding what it held; nobody
		// else out of it is given anything.
		return Thing{}, false, fmt.Errorf("%w: %s", ErrNoHolder, t.HeldBy)
	}
	now, _, err = w.Store.PutThing(ctx, t)
	if err != nil {
		return Thing{}, false, err
	}
	switch {
	case prev == nil:
		w.publishThing(ctx, TypeThingMade, now, nil)
	case prev.Location != now.Location || prev.HeldBy != now.HeldBy:
		w.publishThing(ctx, TypeThingMoved, now, map[string]any{"from": placement(*prev)})
	}
	if prev != nil && prev.State != now.State {
		typ := TypeThingBroken
		if now.State == Whole {
			typ = TypeThingMended
		}
		w.publishThing(ctx, typ, now, nil)
	}
	w.Log.Info("thing put", "thing", now.ID, "location", now.Location, "held_by", now.HeldBy, "state", now.State)
	if prev != nil && prev.HeldBy != now.HeldBy {
		w.handsChanged(ctx, w.here[prev.HeldBy])
	}
	w.handsChanged(ctx, w.here[now.HeldBy])
	if now.Location != "" && (prev == nil || prev.Location != now.Location) {
		w.showThing(ctx, now)
	}
	return now, prev == nil, nil
}

// DeleteThing takes a thing out of the world, and from its holder.
func (w *World) DeleteThing(ctx context.Context, id string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.ready(ctx); err != nil {
		return err
	}
	t, err := w.Store.DeleteThing(ctx, id)
	if err != nil {
		return err
	}
	w.publishThing(ctx, TypeThingRemoved, t, nil)
	w.Log.Info("thing removed", "thing", id)
	w.handsChanged(ctx, w.here[t.HeldBy])
	return nil
}

// Refusal is why a thing was not moved, in words for who asked.
type Refusal string

func (r Refusal) Error() string { return string(r) }

// ErrNotHere is one who asks to move a thing and is not in the world.
var ErrNotHere = errors.New("no such occupant")

// move is a thing moved by one in the world, asked for by its body (CONTRACT
// §6.2): under the one lock, so of two who reach for the same one has it.
// Those there see it done. A Refusal: nothing moved.
func (w *World) move(ctx context.Context, by, id string, how func(ctx context.Context, st *state, t Thing, found bool) (Thing, error)) (Thing, error) {
	ctx, done, err := w.turn(ctx)
	if err != nil {
		return Thing{}, err
	}
	defer done()
	st := w.here[by]
	if st == nil {
		return Thing{}, fmt.Errorf("%w: %s", ErrNotHere, by)
	}
	t, err := w.Store.Thing(ctx, id)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Thing{}, err
	}
	now, err := how(ctx, st, t, err == nil)
	w.refused(err, "body", by, "thing", id)
	return now, err
}

// Take is by taking a thing that lies where it is, when its hands have room:
// how many they hold is its body's to say, and how many they do is known here.
func (w *World) Take(ctx context.Context, id, by string) (Thing, error) {
	return w.move(ctx, by, id, func(ctx context.Context, st *state, t Thing, found bool) (Thing, error) {
		if found && t.HeldBy == by {
			return t, Refusal("You hold the " + id + " already.")
		}
		if !found || t.Location != st.occ.Location {
			return t, w.notTaken(ctx, st, id)
		}
		if w.known(ctx, st) {
			full, what, err := w.full(ctx, by, st.self.Hands)
			if err != nil {
				return t, err
			}
			if full {
				return t, Refusal("Your hands are full: you hold " + what + ".")
			}
		}
		t.Location, t.HeldBy, t.GivenBy = "", by, ""
		if err := w.write(ctx, &t); err != nil {
			return t, err
		}
		w.publishThing(ctx, TypeThingPickedUp, t, nil)
		w.showDone(ctx, st, "picks up "+id)
		return t, nil
	})
}

// Drop is by putting down what it holds, where it is.
func (w *World) Drop(ctx context.Context, id, by string) (Thing, error) {
	return w.move(ctx, by, id, func(ctx context.Context, st *state, t Thing, found bool) (Thing, error) {
		if !found || t.HeldBy != by {
			return t, notHeld(id)
		}
		t.Location, t.HeldBy, t.GivenBy = st.occ.Location, "", ""
		if err := w.write(ctx, &t); err != nil {
			return t, err
		}
		w.publishThing(ctx, TypeThingDropped, t, map[string]any{"by": by})
		w.showDone(ctx, st, "drops "+id)
		w.showThing(ctx, t)
		return t, nil
	})
}

// Give is by giving what it holds to another there, whose body is on its host
// and has room for it.
func (w *World) Give(ctx context.Context, id, by, to string) (Thing, error) {
	return w.move(ctx, by, id, func(ctx context.Context, st *state, t Thing, found bool) (Thing, error) {
		other := w.here[to]
		switch {
		case !found || t.HeldBy != by:
			return t, notHeld(id)
		case other == st:
			return t, Refusal("You hold the " + id + " already.")
		case other == nil || other.occ.Location != st.occ.Location:
			return t, Refusal("There is no " + to + " here.")
		}
		self, err := w.self(ctx, other)
		if err != nil {
			return t, Refusal(to + " cannot take it now.")
		}
		full, _, err := w.full(ctx, to, self.Hands)
		if err != nil {
			return t, err
		}
		if full {
			return t, Refusal("The hands of " + to + " are full.")
		}
		t.HeldBy, t.GivenBy = to, by
		if err := w.write(ctx, &t); err != nil {
			return t, err
		}
		w.handsChanged(ctx, other)
		w.publishThing(ctx, TypeThingGiven, t, map[string]any{"from": by, "to": to})
		w.showDone(ctx, st, "gives "+id+" to "+to)
		return t, nil
	})
}

func notHeld(id string) Refusal { return Refusal("You hold no " + id + ".") }

// notTaken is why st takes no thing: it is a source or an exit of the place by
// its name, or anything else. Space does not know what a source's words name —
// a kettle on the stove —, so of the last it says only that it is not to be
// had, which is true whether st has just seen one or not.
func (w *World) notTaken(ctx context.Context, st *state, thing string) Refusal {
	loc, err := w.Store.Location(ctx, st.occ.Location)
	if err != nil {
		w.fail("location unread", err, "location", st.occ.Location)
	}
	_, part := loc.exit(thing)
	for _, src := range loc.Sources {
		part = part || src.Name == thing
	}
	if part {
		return Refusal("The " + thing + " is part of the place and cannot be picked up.")
	}
	return Refusal("Nothing called " + thing + " can be picked up here.")
}

// write keeps t as a move left it, its headers as they were.
func (w *World) write(ctx context.Context, t *Thing) error {
	t.Headers = nil
	now, _, err := w.Store.PutThing(ctx, *t)
	if err != nil {
		w.fail("thing not kept", err, "thing", t.ID)
		return err
	}
	*t = now
	return nil
}

// showThing shows a thing come to lie in a location to those there, as a
// newcomer's appearance is.
func (w *World) showThing(ctx context.Context, t Thing) {
	w.show(ctx, t.Location, nil, func(o *state, organ string) []Record {
		return on(visitOf(o.occ.Entered, t.Since), ThingSeen(organ, t))
	})
}

// Holding is all a body in the world holds, by id, as its body is told it:
// what it asks for, whatever came of its acts and of others'.
func Holding(ctx context.Context, st Store, body string) ([]ToHolder, error) {
	if _, err := st.Occupant(ctx, body); err != nil {
		return nil, err
	}
	ts, err := st.Things(ctx, ThingFilter{HeldBy: body})
	if err != nil {
		return nil, err
	}
	out := make([]ToHolder, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.toHolder())
	}
	return out, nil
}

// handsChanged has st's body ask what it holds: it is another now, by no act of
// the body's own. A word that does not come is no harm: it asks by itself too.
func (w *World) handsChanged(ctx context.Context, st *state) {
	if st == nil || st.self == nil {
		return // made, it asks
	}
	if err := w.call(ctx, http.MethodPost, st.occ.Body+"/held", nil, nil); err != nil && !errors.Is(err, errGone) {
		w.fail("holder not told", err, "body", st.occ.Name)
	}
}

// full is whether a body that can hold hands things (0: no bound) holds as many,
// and what, in words.
func (w *World) full(ctx context.Context, body string, hands int) (bool, string, error) {
	if hands <= 0 {
		return false, "", nil
	}
	ts, err := w.Store.Things(ctx, ThingFilter{HeldBy: body})
	if err != nil {
		return false, "", err
	}
	var ids []string
	for _, t := range ts {
		ids = append(ids, t.ID)
	}
	return len(ids) >= hands, strings.Join(ids, ", "), nil
}

// inWords is an appearance's words, its text parts one after another on one
// line; "" when it has only pictures.
func inWords(appearance json.RawMessage) string {
	var parts []Part
	if json.Unmarshal(appearance, &parts) != nil {
		return ""
	}
	var words []string
	for _, p := range parts {
		if p.Type == "text" {
			words = append(words, strings.Fields(p.Text)...)
		}
	}
	return strings.Join(words, " ")
}

// placement is where a thing is: {location} or {held_by}.
func placement(t Thing) map[string]string {
	if t.HeldBy != "" {
		return map[string]string{"held_by": t.HeldBy}
	}
	return map[string]string{"location": t.Location}
}

func (w *World) publishThing(ctx context.Context, typ string, t Thing, more map[string]any) {
	data := map[string]any{"thing": t.ID, "state": t.State}
	for k, v := range placement(t) {
		data[k] = v
	}
	for k, v := range more {
		data[k] = v
	}
	if err := w.Pub.Publish(ctx, events.Event{Type: typ, Subject: t.ID, Data: data}); err != nil {
		w.fail("not published", err, "type", typ)
	}
}
