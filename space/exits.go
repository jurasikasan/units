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
// afoot: it went itself, and what it was doing is over (body CONTRACT §2.9).
type going struct {
	left, came string
	afoot      bool
}

// put is a move by whoever runs the world: no way it went is seen.
var put = going{left: hasLeft}

// Go is by going through an exit of the location it began to in, from, asked
// for by its body (CONTRACT §6.5). Done, it is where the exit leads; a Refusal:
// it is where it was. One moved elsewhere before its turn came goes nowhere: an
// exit of that name there is another exit.
func (w *World) Go(ctx context.Context, by, from, exit string) (Occupant, error) {
	ctx, done, err := w.turn(ctx)
	if err != nil {
		return Occupant{}, err
	}
	defer done()
	st := w.here[by]
	if st == nil {
		return Occupant{}, fmt.Errorf("%w: %s", ErrNotHere, by)
	}
	now, err := w.walk(ctx, st, from, exit)
	w.refused(err, "body", by, "exit", exit)
	return now, err
}

func (w *World) walk(ctx context.Context, st *state, from, exit string) (Occupant, error) {
	if st.occ.Location != from {
		return Occupant{}, Refusal("You are not in " + from + " any more, and did not go through its " + exit + ".")
	}
	loc, err := w.Store.Location(ctx, from)
	if err != nil {
		return Occupant{}, err
	}
	e, ok := loc.exit(exit)
	if !ok {
		return Occupant{}, Refusal("There is no exit called " + exit + " here.")
	}
	now, prev, err := w.Store.PutOccupant(ctx, Occupant{Name: st.occ.Name, Location: e.To, Body: st.occ.Body})
	if errors.Is(err, ErrUnknownLocation) {
		return Occupant{}, Refusal("The " + e.Name + " leads nowhere.")
	}
	if err != nil {
		return Occupant{}, err
	}
	w.Log.Info("goes", "body", st.occ.Name, "exit", exit)
	how := going{left: "leaves by " + e.Name, came: "comes in", afoot: true}
	there, err := w.Store.Location(ctx, e.To)
	if err != nil {
		w.fail("location unread", err, "location", e.To)
	}
	if back := there.exitBack(from); back != "" {
		how.came += " by " + back
	}
	if doing := st.self.doing(); doing != "" { // it got up first
		w.showDone(ctx, st, "is no longer: "+doing)
	}
	w.enter(ctx, now, prev, how)
	return now, nil
}
