package space

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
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

// ErrNoHolder is a thing put into the hands of nobody in the world.
var ErrNoHolder = errors.New("held_by is no occupant")

// PutThing is a thing written whole by whoever runs the world: made, or
// moved, broken, mended. Headers nil keeps those kept. It is told on
// space_events, mounted on its holder or taken out of their hands, and seen
// by the eyes where it comes to lie.
func (w *World) PutThing(ctx context.Context, t Thing) (now Thing, created bool, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	was, err := w.Store.Thing(ctx, t.ID)
	var prev *Thing
	switch {
	case err == nil:
		prev = &was
		if t.Headers == nil && t.Server != nil {
			t.Headers = was.Headers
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
	w.rehold(ctx, prev, now)
	if now.Location != "" && (prev == nil || prev.Location != now.Location) {
		w.showThing(ctx, now)
	}
	return now, prev == nil, nil
}

// DeleteThing takes a thing out of the world, out of its holder's hands.
func (w *World) DeleteThing(ctx context.Context, id string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, err := w.Store.DeleteThing(ctx, id)
	if err != nil {
		return err
	}
	w.publishThing(ctx, TypeThingRemoved, t, nil)
	w.Log.Info("thing removed", "thing", id)
	if _, ok := t.Mountable(); ok {
		w.unmount(ctx, w.here[t.HeldBy], t.ID)
	}
	w.tellHands(ctx, w.here[t.HeldBy])
	return nil
}

// act answers pick_up, drop and give (body CONTRACT §2.3) read off the
// actor's stream: done in the world and seen done by the others there, or
// refused to the actor's eye.
func (w *World) act(ctx context.Context, st *state, tool string, args json.RawMessage) {
	var a struct {
		Thing string `json:"thing"`
		To    string `json:"to"`
	}
	_ = json.Unmarshal(args, &a)
	loc := st.occ.Location
	t, err := w.Store.Thing(ctx, a.Thing)
	if err != nil && !errors.Is(err, ErrNotFound) {
		w.fail("thing unread", err, "thing", a.Thing)
		return
	}
	found := err == nil
	w.Log.Info("acts", "body", st.occ.Name, "tool", tool, "thing", a.Thing, "to", a.To)
	switch tool {
	case "pick_up":
		if !found || t.Location != loc {
			w.refuse(ctx, st, w.notTaken(ctx, st, a.Thing, found && t.HeldBy == st.occ.Name))
			return
		}
		held, full, ok := w.handsFull(ctx, st)
		if !ok {
			return
		}
		if full {
			w.refuse(ctx, st, "Your hands are full: you hold "+strings.Join(held, ", ")+".")
			return
		}
		prev := t
		t.Location, t.HeldBy = "", st.occ.Name
		if w.write(ctx, &t) {
			w.publishThing(ctx, TypeThingPickedUp, t, nil)
			w.rehold(ctx, &prev, t)
			w.showDone(ctx, st, "picks up "+t.ID)
		}
	case "drop":
		if !found || t.HeldBy != st.occ.Name {
			w.refuse(ctx, st, "You hold no "+a.Thing+".")
			return
		}
		prev := t
		t.Location, t.HeldBy = loc, ""
		if w.write(ctx, &t) {
			w.publishThing(ctx, TypeThingDropped, t, map[string]any{"by": st.occ.Name})
			w.rehold(ctx, &prev, t)
			w.showDone(ctx, st, "drops "+t.ID)
			w.showThing(ctx, t)
		}
	case "give":
		to := w.here[a.To]
		switch {
		case !found || t.HeldBy != st.occ.Name:
			w.refuse(ctx, st, "You hold no "+a.Thing+".")
			return
		case to == st:
			w.refuse(ctx, st, "You hold the "+a.Thing+" already.")
			return
		case to == nil || to.occ.Location != loc:
			w.refuse(ctx, st, "There is no "+a.To+" here.")
			return
		}
		_, full, ok := w.handsFull(ctx, to)
		if !ok {
			return
		}
		if full {
			w.refuse(ctx, st, "The hands of "+a.To+" are full.")
			return
		}
		prev := t
		t.HeldBy = a.To
		if w.write(ctx, &t) {
			w.publishThing(ctx, TypeThingGiven, t, map[string]any{"from": st.occ.Name, "to": a.To})
			w.rehold(ctx, &prev, t)
			w.showDone(ctx, st, "gives "+t.ID+" to "+a.To)
		}
	}
}

// notTaken is why st picks up no thing: its own already, a source or an exit
// of the place by its name, or anything else. Space does not know what a source's
// words name — a kettle on the stove —, so of the last it says only that it
// is not to be had, which is true whether st has just seen one or not.
func (w *World) notTaken(ctx context.Context, st *state, thing string, holds bool) string {
	if holds {
		return "You hold the " + thing + " already."
	}
	loc, err := w.Store.Location(ctx, st.occ.Location)
	if err != nil {
		w.fail("location unread", err, "location", st.occ.Location)
	}
	_, part := loc.exit(thing)
	for _, src := range loc.Sources {
		part = part || src.Name == thing
	}
	if part {
		return "The " + thing + " is part of the place and cannot be picked up."
	}
	return "Nothing called " + thing + " can be picked up here."
}

// handsFull is what st holds and whether it takes no more by an act; ok
// false when it could not be read, and then nothing is done.
func (w *World) handsFull(ctx context.Context, st *state) (held []string, full, ok bool) {
	ts, err := w.Store.Things(ctx, ThingFilter{HeldBy: st.occ.Name})
	if err != nil {
		w.fail("things unread", err, "body", st.occ.Name)
		return nil, false, false
	}
	for _, t := range ts {
		held = append(held, t.ID)
	}
	return held, w.Hands > 0 && len(held) >= w.Hands, true
}

// write keeps t as an act left it, its headers as they were.
func (w *World) write(ctx context.Context, t *Thing) bool {
	t.Headers = nil
	now, _, err := w.Store.PutThing(ctx, *t)
	if err != nil {
		w.fail("thing not kept", err, "thing", t.ID)
		return false
	}
	*t = now
	return true
}

// refuse tells the actor's eye why its act was not done, from the location
// itself. An eye closed or with no sense behind it never learns: nothing is
// owed.
func (w *World) refuse(ctx context.Context, st *state, why string) {
	w.Counts.Refused.Add(1)
	w.Log.Info("refused", "body", st.occ.Name, "why", why)
	if eye := st.self.organ("eye"); eye != nil && eye.Sense {
		w.sendTo(ctx, st, "eye", []Record{{BaseName: placeSender(st.occ.Location), Name: "description", String: why}})
	}
}

// showThing shows a thing come to lie in a location to those there, as a
// newcomer's appearance is.
func (w *World) showThing(ctx context.Context, t Thing) {
	w.show(ctx, t.Location, nil, func(o *state, organ string) []Record {
		return on(visitOf(o.occ.Entered, t.Lies), ThingSeen(organ, t))
	})
}

// rehold makes the hands fit a thing changed from prev to now: out of the
// old holder's hands when it is no longer mounted there, into the new
// holder's when it is to be (a hold the same again is nothing to a body); and
// tells each what its hands hold now.
func (w *World) rehold(ctx context.Context, prev *Thing, now Thing) {
	hold, mount := now.Mountable()
	if prev != nil {
		if _, was := prev.Mountable(); was && (!mount || prev.HeldBy != now.HeldBy) {
			w.unmount(ctx, w.here[prev.HeldBy], now.ID)
		}
	}
	if mount {
		w.mount(ctx, w.here[now.HeldBy], now.ID, hold)
	}
	if prev != nil && prev.HeldBy != now.HeldBy {
		w.tellHands(ctx, w.here[prev.HeldBy])
	}
	w.tellHands(ctx, w.here[now.HeldBy])
}

// tellHands tells st's body all that it holds, a thing with no server too,
// unless it was told just that (UNIT-274): its head is to see what it holds,
// not remember it. A body host that is not told such things answers 404, and
// is left as it was.
func (w *World) tellHands(ctx context.Context, st *state) {
	if st == nil || st.self == nil {
		return // as mount: its coming in or body.made tells it
	}
	ts, err := w.Store.Things(ctx, ThingFilter{HeldBy: st.occ.Name})
	if err != nil {
		w.fail("things unread", err, "body", st.occ.Name)
		return
	}
	now := Hands{Things: make([]InHand, 0, len(ts))}
	for _, t := range ts {
		now.Things = append(now.Things, InHand{ID: t.ID, Description: inWords(t.Appearance)})
	}
	if was := st.self.Hands; was != nil && slices.Equal(was.Things, now.Things) {
		return
	}
	switch err := w.call(ctx, http.MethodPut, st.occ.Body+"/hands", now, nil); {
	case errors.Is(err, errGone):
	case err != nil:
		w.fail("hands not told", err, "body", st.occ.Name)
	default:
		st.self.Hands = &now
		w.Log.Info("hands told", "body", st.occ.Name, "things", len(now.Things))
	}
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

// holdAll puts into st's hands every thing it holds that is to be mounted,
// and, when its body tells what it holds (have), takes out what it holds
// and should not: a body made anew, come back into the world, or found
// otherwise by a reconcile.
func (w *World) holdAll(ctx context.Context, st *state, have []Held) {
	if st == nil || st.self == nil {
		return
	}
	ts, err := w.Store.Things(ctx, ThingFilter{HeldBy: st.occ.Name})
	if err != nil {
		w.fail("things unread", err, "body", st.occ.Name)
		return
	}
	want := map[string]Hold{}
	for _, t := range ts {
		if h, ok := t.Mountable(); ok {
			want[t.ID] = h
		}
	}
	had := map[string]string{}
	for _, h := range have {
		had[h.ID] = h.MCP
	}
	for _, id := range sortedKeys(want) {
		if have == nil || had[id] != want[id].MCP {
			w.mount(ctx, st, id, want[id])
		}
	}
	for _, id := range sortedKeys(had) {
		if _, ok := want[id]; !ok {
			w.unmount(ctx, st, id)
		}
	}
	w.tellHands(ctx, st)
}

// unholdAll takes every thing st holds out of its hands: it left the world,
// holding them still. What they hold is told no more: out of the world, that
// is nobody's to say.
func (w *World) unholdAll(ctx context.Context, st *state) {
	if st == nil || st.self == nil {
		return
	}
	ts, err := w.Store.Things(ctx, ThingFilter{HeldBy: st.occ.Name})
	if err != nil {
		w.fail("things unread", err, "body", st.occ.Name)
		return
	}
	for _, t := range ts {
		if _, ok := t.Mountable(); ok {
			w.unmount(ctx, st, t.ID)
		}
	}
	if err := w.call(ctx, http.MethodDelete, st.occ.Body+"/hands", nil, nil); err != nil && !errors.Is(err, errGone) {
		w.fail("hands not untold", err, "body", st.occ.Name)
		return
	}
	st.self.Hands = nil
}

func (w *World) mount(ctx context.Context, st *state, id string, h Hold) {
	if st == nil || st.self == nil {
		return // out of the world, or not made: its coming in or body.made mounts it
	}
	if err := w.call(ctx, http.MethodPut, st.occ.Body+"/held/"+id, h, nil); err != nil {
		w.fail("not mounted", err, "body", st.occ.Name, "thing", id)
		return
	}
	w.Counts.Mounted.Add(1)
	w.Log.Info("mounted", "body", st.occ.Name, "thing", id)
}

func (w *World) unmount(ctx context.Context, st *state, id string) {
	if st == nil || st.self == nil {
		return
	}
	err := w.call(ctx, http.MethodDelete, st.occ.Body+"/held/"+id, nil, nil)
	if err != nil && !errors.Is(err, errGone) {
		w.fail("not unmounted", err, "body", st.occ.Name, "thing", id)
		return
	}
	w.Counts.Unmounted.Add(1)
	w.Log.Info("unmounted", "body", st.occ.Name, "thing", id)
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
