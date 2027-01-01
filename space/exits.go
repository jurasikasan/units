package space

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// Exit is a way out of a location, one way: Name addresses it as a source is
// addressed (urn:space:<location>:<exit>:), To is the location it leads to,
// Appearance what an observer sees of it, OpenAI's content parts. The way
// back is the other location's own exit. To may name a location not there:
// not made yet, so two that lead to each other can be written in some order,
// or taken away since. Whoever goes there finds out.
type Exit struct {
	Name       string          `json:"name"`
	To         string          `json:"to"`
	Appearance json.RawMessage `json:"appearance"`
}

// check holds an exit of a location to the contract: it leads to another
// one, and looks as a source of sight does.
func (e Exit) check(location string) error {
	if !nameRule.MatchString(e.To) {
		return errors.New("to is the name of the location it leads to")
	}
	if e.To == location {
		return errors.New("it leads to another location, not to its own")
	}
	if _, err := Records(location, Source{Name: e.Name, Sense: "sight", Content: e.Appearance}); err != nil {
		return fmt.Errorf("appearance: %v", err)
	}
	return nil
}

// exit is l's exit of that name.
func (l Location) exit(name string) (Exit, bool) {
	for _, e := range l.Exits {
		if e.Name == name {
			return e, true
		}
	}
	return Exit{}, false
}

// exitBack is the name of l's exit that leads to a location, "" when none
// does or several do: which of them one came in by, nobody can tell.
func (l Location) exitBack(to string) string {
	back := ""
	for _, e := range l.Exits {
		if e.To != to {
			continue
		}
		if back != "" {
			return ""
		}
		back = e.Name
	}
	return back
}

// going is how one moved, as the others are to see it: left by those where
// it was, came by those where it is now ("": only its appearance tells them).
type going struct{ left, came string }

// put is a move by whoever runs the world: no way it went is seen.
var put = going{left: hasLeft}

// walk answers go(exit) (body CONTRACT §2.3) read off the actor's stream:
// through the exit into the other location, or refused to the actor's eye.
func (w *World) walk(ctx context.Context, st *state, args json.RawMessage) {
	var a struct {
		Exit string `json:"exit"`
	}
	_ = json.Unmarshal(args, &a)
	from := st.occ.Location
	w.Log.Info("acts", "body", st.occ.Name, "tool", "go", "exit", a.Exit)
	loc, err := w.Store.Location(ctx, from)
	if err != nil {
		w.fail("location unread", err, "location", from)
		return
	}
	e, ok := loc.exit(a.Exit)
	if !ok {
		w.refuse(ctx, st, "There is no exit called "+a.Exit+" here.")
		return
	}
	now, prev, err := w.Store.PutOccupant(ctx, Occupant{Name: st.occ.Name, Location: e.To, Body: st.occ.Body})
	if errors.Is(err, ErrUnknownLocation) {
		w.refuse(ctx, st, "The "+e.Name+" leads nowhere.")
		return
	}
	if err != nil {
		w.fail("occupant not kept", err, "body", st.occ.Name)
		return
	}
	how := going{left: "leaves by " + e.Name, came: "comes in"}
	there, err := w.Store.Location(ctx, e.To)
	if err != nil {
		w.fail("location unread", err, "location", e.To)
	}
	if back := there.exitBack(from); back != "" {
		how.came += " by " + back
	}
	w.enter(ctx, now, prev, how)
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
