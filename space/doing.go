package space

import (
	"context"
	"encoding/json"
	"time"
)

// Doing is what a body is doing now, in words, as its host tells it
// (body CONTRACT §2.9).
type Doing struct {
	Text string `json:"text"`
}

// doing is what the body is doing, "" when nothing is said.
func (s *Self) doing() string {
	if s == nil || s.State == nil {
		return ""
	}
	return s.State.Text
}

// place is what an organ that observes is told of the location as a whole:
// what place it is, in one with exits, and who of the others there is doing
// what. It is a state of the location's own, not of theirs: a mind keeps one
// last state of each source, so what one does told as its own would make its
// looks, its pictures too, new at every look.
func place(loc Location, organ, me string, mine time.Time, here []Here) []Record {
	doing := ""
	for _, o := range byName(here) {
		if o.Name == me || o.Location != loc.Name || o.Self.doing() == "" || len(Seen(organ, o.Name, o.Self.Looks())) == 0 {
			continue
		}
		doing += " " + o.Name + ": " + o.Self.doing() + "."
	}
	if len(loc.Exits) == 0 && doing == "" {
		return nil
	}
	return on(visitOf(mine, time.Time{}), Observed(organ, placeSender(loc.Name), Words("This is "+loc.Title+"."+doing)))
}

// stateChanged is body.state-changed: those there see it once, as something
// that happened; what goes on they have at a look around (place).
func (w *World) stateChanged(ctx context.Context, st *state, data []byte) {
	var d struct {
		State *Doing `json:"state"`
		Was   *Doing `json:"was"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		w.fail("body.state-changed unread", err, "body", st.occ.Name)
		return
	}
	w.Counts.Events.Add(1)
	if !w.known(ctx, st) {
		return
	}
	over := st.self.State == nil && d.State == nil // one who went away: seen where it was
	st.self.State = d.State
	switch {
	case over:
	case d.State != nil:
		w.showDone(ctx, st, "is now: "+d.State.Text)
	case d.Was != nil:
		w.showDone(ctx, st, "is no longer: "+d.Was.Text)
	}
}
