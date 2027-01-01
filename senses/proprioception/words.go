// Package proprioception is the sense a body has of itself: told how the body
// is, it says so in words — what is so now, and what was done to the body by
// somebody else. It decides nothing (CONTRACT.md).
package proprioception

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Pack is what proprioception_in takes: how the body is from At on, whole,
// and what changed by no act of its own. Each side of a body that is felt is
// a field of its own beside hands, with its words in State.
type Pack struct {
	At time.Time `json:"at"`
	// Hands is all they hold; nil: nobody knows what they hold.
	Hands   *[]Thing `json:"hands"`
	Changed []Change `json:"changed"`
}

// Thing is something in the hands: the id it is acted on by, and what it
// looks like in words.
type Thing struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

// The changes there are.
const (
	Put   = "put"   // came to the hands, from By when somebody gave it
	Taken = "taken" // gone from them
)

// Change is one thing that came or went by somebody else's doing.
type Change struct {
	At    time.Time `json:"at"`
	What  string    `json:"what"`
	Thing Thing     `json:"thing"`
	By    string    `json:"by"`
}

// ReadPack holds a pack to its shape.
func ReadPack(raw []byte) (Pack, error) {
	var p Pack
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return p, errors.New("one JSON object")
	}
	if p.At.IsZero() {
		return p, errors.New("at: since when it is so")
	}
	if p.Hands != nil {
		for i, t := range *p.Hands {
			if t.ID == "" {
				return p, fmt.Errorf("hands[%d]: no id", i)
			}
		}
	}
	for i, c := range p.Changed {
		switch {
		case c.What != Put && c.What != Taken:
			return p, fmt.Errorf("changed[%d]: what is %s or %s, not %q", i, Put, Taken, c.What)
		case c.Thing.ID == "":
			return p, fmt.Errorf("changed[%d]: no thing.id", i)
		case c.At.IsZero():
			return p, fmt.Errorf("changed[%d]: no at", i)
		}
	}
	return p, nil
}

// words name a thing by the id it is acted on by, and by what it looks like.
func (t Thing) words() string {
	if looks := strings.Join(strings.Fields(t.Description), " "); looks != "" {
		return t.ID + " (" + looks + ")"
	}
	return t.ID
}

// State is the pack in words, what is so now; "" when nothing is known.
func (p Pack) State() string {
	if p.Hands == nil {
		return ""
	}
	if len(*p.Hands) == 0 {
		return "Your hands are empty now."
	}
	var things []string
	for _, t := range *p.Hands {
		things = append(things, t.words())
	}
	return "In your hands now: " + strings.Join(things, "; ") + "."
}

// Words is the change as it is felt.
func (c Change) Words() string {
	switch {
	case c.What == Taken:
		return c.Thing.words() + " is gone from your hand."
	case c.By != "":
		return c.By + " put " + c.Thing.words() + " in your hand."
	default:
		return c.Thing.words() + " is in your hand now."
	}
}
