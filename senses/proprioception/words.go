// Package proprioception is the sense a body has of itself: told how the body
// is, it says so in words — what is so now, and what was done to the body by
// somebody else. It decides nothing (CONTRACT.md).
package proprioception

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jurasikasan/units/senses/proprioception/internal/senml"
)

// The records proprioception_in takes, known by the last segment of their
// name (CONTRACT §2).
const (
	kindState       = "state"       // what the body is doing, as others see it; empty: nothing to say
	kindHands       = "hands"       // how many things they hold; vb false: nobody knows
	kindHeld        = "held"        // one of them
	kindPut         = "put"         // came to the hands by somebody else's doing
	kindTaken       = "taken"       // gone from them so
	kindDescription = "description" // something felt, in words already
)

// Pack is what came at once: how the body is, when it says that, and what was
// done to it. Each side of a body that is told as a state is a field here and
// in Body, with its words in Body.State.
type Pack struct {
	Records int
	// At is from when what it says of how the body is, is so.
	At time.Time
	// Doing is what the body is doing; nil: the pack does not say.
	Doing *string
	// Told: it says how the hands are.
	Told bool
	// Hands is all they hold; Known false: nobody knows what they hold.
	Known bool
	Hands []Thing
	Felt  []Felt
}

// Thing is something in the hands: the id it is acted on by, and what it
// looks like in words.
type Thing struct{ ID, Description string }

// Felt is something done to the body, in words.
type Felt struct {
	At                                time.Time
	InputType, Source, Text, Language string
}

// ReadPack holds a pack to its shape, whole or not at all. arrived is what its
// relative times are of.
func ReadPack(raw []byte, arrived time.Time) (Pack, error) {
	recs, err := senml.Parse(raw, arrived)
	if err != nil {
		return Pack{}, err
	}
	if len(recs) == 0 {
		return Pack{}, errors.New("an empty pack")
	}
	p := Pack{Records: len(recs)}
	said := 0.0
	for i, r := range recs {
		bad := func(why string) error { return fmt.Errorf("record %d (%s): %s", i, r.Name, why) }
		thing := Thing{ID: lastName(r.Source()), Description: r.String}
		kind := r.Kind()
		switch kind {
		case kindState:
			switch {
			case p.Doing != nil:
				return p, bad("told twice in one pack")
			case !r.HasString:
				return p, bad("no vs; empty, it says there is nothing to say")
			}
			doing := strings.TrimRight(strings.Join(strings.Fields(r.String), " "), ". ")
			p.Doing, p.At = &doing, later(p.At, r.Time)
		case kindHands:
			switch {
			case p.Told:
				return p, bad("told twice in one pack")
			case r.Number != nil:
				p.Known, said = true, *r.Number
			case r.Bool == nil || *r.Bool:
				return p, bad("v is how many things they hold; vb false, that nobody knows")
			}
			p.Told, p.At = true, later(p.At, r.Time)
		case kindHeld, kindPut, kindTaken:
			if thing.ID == "" {
				return p, bad("its name says no thing, as urn:thing:<id>:" + kind + " does")
			}
			if kind == kindHeld {
				p.Hands = append(p.Hands, thing)
				continue
			}
			p.Felt = append(p.Felt, Felt{At: r.Time, InputType: kindHands, Source: r.Source(), Language: "en", Text: changed(kind, thing, r.By)})
		case kindDescription:
			switch {
			case strings.TrimSpace(r.String) == "":
				return p, bad("no words in vs")
			case r.IsState:
				return p, bad("words tell what happened; of what is so, state and hands are taken")
			}
			p.Felt = append(p.Felt, Felt{At: r.Time, InputType: kindDescription, Source: r.Source(), Text: r.String})
		default:
			return p, bad("not state, hands, held, put, taken or description")
		}
	}
	if float64(len(p.Hands)) != said {
		return p, fmt.Errorf("hands hold %v, and %d are told held: all they hold comes in one pack", said, len(p.Hands))
	}
	return p, nil
}

// lastName is the last segment of a base name: urn:thing:cup: is cup.
func lastName(source string) string {
	source = strings.TrimRight(source, ":/.")
	return source[strings.LastIndexAny(source, ":/.")+1:]
}

// words name a thing by the id it is acted on by, and by what it looks like.
func (t Thing) words() string {
	if looks := strings.Join(strings.Fields(t.Description), " "); looks != "" {
		return t.ID + " (" + looks + ")"
	}
	return t.ID
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// Body is how the body is, side by side, as it was told last.
type Body struct{ doing, hands string }

// Now is the body with what the pack says of it.
func (b Body) Now(p Pack) Body {
	if p.Doing != nil {
		b.doing = ""
		if *p.Doing != "" {
			b.doing = "Others see you now: " + *p.Doing + "."
		}
	}
	if p.Told {
		b.hands = p.inHands()
	}
	return b
}

// State is how the body is, in words; "" when nothing is known.
func (b Body) State() string { return strings.TrimSpace(b.doing + " " + b.hands) }

// inHands is what the hands hold, in words; "" when nobody knows.
func (p Pack) inHands() string {
	if !p.Known {
		return ""
	}
	if len(p.Hands) == 0 {
		return "Your hands are empty now."
	}
	var things []string
	for _, t := range p.Hands {
		things = append(things, t.words())
	}
	return "In your hands now: " + strings.Join(things, "; ") + "."
}

// changed is what was done to the hands, as it is felt.
func changed(kind string, t Thing, by string) string {
	switch {
	case kind == kindTaken:
		return t.words() + " is gone from your hand."
	case by != "":
		return by + " put " + t.words() + " in your hand."
	default:
		return t.words() + " is in your hand now."
	}
}
