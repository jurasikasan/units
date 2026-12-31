package body

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jurasikasan/units/shared/events"
)

// What the hands hold, as whoever plays space tells it (UNIT-274, CONTRACT
// §2.8): every thing, one with no MCP too, which is never mounted and which the
// body would not know of. A state of now, for the head to read; the body
// checks nothing against it.

// HandsURI is the resource a head reads what the body's hands hold from.
const HandsURI = "body://hands"

// handsChanged is told on the body's stream when what its hands hold is told
// otherwise than before.
const handsChanged = "body.hands-changed"

// InHand is one thing in the hands: the id pick_up, drop and give take, and
// what it looks like, in words.
type InHand struct {
	ID          string `json:"id"`
	Description string `json:"description,omitempty"`
}

// Hands is all they hold, by id, and since when it is so. Things is never
// nil: empty hands are told as such.
type Hands struct {
	Things []InHand  `json:"things"`
	Since  time.Time `json:"since"`
}

// checkHands holds what is told to its shape, sorted by id.
func checkHands(things []InHand) ([]InHand, error) {
	if things == nil {
		return nil, fmt.Errorf("bad_argument: things is all the hands hold, [] when nothing")
	}
	out := make([]InHand, 0, len(things))
	seen := map[string]bool{}
	for _, t := range things {
		if err := CheckThing(t.ID); err != nil {
			return nil, fmt.Errorf("bad_argument: %v", err)
		}
		if seen[t.ID] {
			return nil, fmt.Errorf("bad_argument: %s is told twice", t.ID)
		}
		seen[t.ID] = true
		t.Description = strings.TrimSpace(t.Description)
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b InHand) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// TellHands is all the body's hands hold now, told whole. The same again
// changes nothing.
func (b *Body) TellHands(ctx context.Context, things []InHand) (*Hands, error) {
	things, err := checkHands(things)
	if err != nil {
		return nil, err
	}
	b.tellMu.Lock()
	defer b.tellMu.Unlock()
	if was := b.hands.Load(); was != nil && slices.Equal(was.Things, things) {
		return was, nil
	}
	now := &Hands{Things: things, Since: time.Now().UTC()}
	b.hands.Store(now)
	b.handsTold(ctx, now)
	return now, nil
}

// UntellHands: nobody tells what the hands hold any more. false: nobody did.
func (b *Body) UntellHands(ctx context.Context) bool {
	b.tellMu.Lock()
	defer b.tellMu.Unlock()
	if b.hands.Swap(nil) == nil {
		return false
	}
	b.handsTold(ctx, nil)
	return true
}

// handsTold puts the change on the stream; under tellMu, so in its order.
func (b *Body) handsTold(ctx context.Context, h *Hands) {
	b.Log.Info("hands: told what they hold", "hands", h)
	if err := b.publish(context.WithoutCancel(ctx), events.Event{Type: handsChanged, Subject: b.Cfg.ID.String(),
		Data: map[string]any{"hands": h}}); err != nil {
		b.Counts.Errors.Add(1)
		b.Log.Warn("hands: change not published", "err", err.Error())
	}
}

// inHands is what they hold for an act's answer, nil when nobody told.
func (b *Body) inHands() *[]InHand {
	h := b.hands.Load()
	if h == nil {
		return nil
	}
	return &h.Things
}
