package space

import (
	"encoding/json"
	"sort"
	"time"
)

// Self is a body and its organs as its host tells them (body CONTRACT §2.4),
// as far as space reads it.
type Self struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Appearance is what an observer perceives of it: OpenAI content parts.
	Appearance json.RawMessage `json:"appearance,omitempty"`
	// Description is what a body host of the release before told instead
	// (UNIT-155): read as one text part when there is no appearance.
	Description string  `json:"description,omitempty"`
	Ears        []Organ `json:"ears"`
	Eyes        []Organ `json:"eyes"`
	Mouth       *Mouth  `json:"mouth"`
	// Held is what its hands carry (body CONTRACT §2.8); nil when the body
	// does not say.
	Held []Held `json:"held"`
	// Hands is all they hold as space told it; nil when it told nothing, or
	// the body host is one that is not told.
	Hands *Hands `json:"hands,omitempty"`
}

// Hands is all a body's hands hold, told to it whole (body CONTRACT §2.8).
type Hands struct {
	Things []InHand `json:"things"`
}

// InHand is a held thing as its holder is told it: its id, and what it looks
// like in words.
type InHand struct {
	ID          string `json:"id"`
	Description string `json:"description,omitempty"`
}

// Held is a thing in a body's hands, as far as space reads it.
type Held struct {
	ID  string `json:"id"`
	MCP string `json:"mcp"`
}

// Organ is an ear or an eye: where it takes input, whether it is open, and
// whether a sense is behind it now (its ready bus answers).
type Organ struct {
	AudioIn string `json:"audio_in,omitempty"`
	// HearingIn is the ear's ready bus: where it is told in words.
	HearingIn string `json:"hearing_in,omitempty"`
	VideoIn   string `json:"video_in,omitempty"`
	Open      bool   `json:"open"`
	Sense     bool   `json:"sense"`
	// Taps is who listens to it beside its sense (body CONTRACT §2.7), by id.
	Taps map[string]Tap `json:"taps,omitempty"`
}

// Tap is a listener at an organ, as far as space reads it: To is where it
// takes the sound, empty when it takes only words.
type Tap struct {
	To string `json:"to"`
}

// tappedForSound is whether somebody takes the organ's sound from it.
func (o *Organ) tappedForSound() bool {
	for _, t := range o.Taps {
		if t.To != "" {
			return true
		}
	}
	return false
}

// Mouth is whom it is paired with, by name, and which of them are told in
// words, where.
type Mouth struct {
	Open    bool              `json:"open"`
	Targets map[string]string `json:"targets"`
	Words   map[string]string `json:"words,omitempty"`
}

// Looks is its appearance, a description read as one text part.
func (s *Self) Looks() json.RawMessage {
	switch {
	case s == nil:
		return nil
	case len(s.Appearance) > 0:
		return s.Appearance
	case s.Description != "":
		return Words(s.Description)
	}
	return nil
}

// organ is the body's ear or eye, nil when it has none.
func (s *Self) organ(name string) *Organ {
	if s == nil {
		return nil
	}
	switch name {
	case "ear":
		if len(s.Ears) > 0 {
			return &s.Ears[0]
		}
	case "eye":
		if len(s.Eyes) > 0 {
			return &s.Eyes[0]
		}
	}
	return nil
}

// Perceiving are the organs it has that a sense of the table is behind, in
// the order ear, eye.
func (s *Self) Perceiving() []string {
	var out []string
	for _, o := range []string{"ear", "eye"} {
		if _, _, known := SenseOf(o); known && s.organ(o) != nil {
			out = append(out, o)
		}
	}
	return out
}

// ear is where its ear takes sound, and words.
func (s *Self) ear() (sound, words string) {
	if e := s.organ("ear"); e != nil {
		return e.AudioIn, e.HearingIn
	}
	return "", ""
}

// Here is an occupant with its body as last known (nil: not made, or let go).
type Here struct {
	Name, Location string
	Self           *Self
	Entered        time.Time // since when it is in Location
}

// Pair is a mouth to pair with an ear: To takes its sound, In its words, each
// empty when the ear is not given that; both empty, to unpair.
type Pair struct{ Mouth, Target, To, In string }

// Plan is who hears whom: in a location every mouth paired with every other
// ear there, and with no ear elsewhere. pair are the pairs to make, unpair
// those to undo, each sorted by mouth, then target. inWords: an ear that has a
// ready bus is told what is said in words too; soundTapped: such an ear is given
// the sound only while it is tapped for it.
func Plan(here []Here, inWords, soundTapped bool) (pair, unpair []Pair) {
	hs := append([]Here(nil), here...)
	sort.Slice(hs, func(i, j int) bool { return hs[i].Name < hs[j].Name })
	for _, a := range hs {
		if a.Self == nil || a.Self.Mouth == nil {
			continue
		}
		want := map[string]Pair{}
		for _, b := range hs {
			if b.Name == a.Name || b.Location != a.Location {
				continue
			}
			if to, in := b.Self.ear(); to != "" {
				if !inWords {
					in = ""
				}
				if in != "" && soundTapped && !b.Self.organ("ear").tappedForSound() {
					to = ""
				}
				want[b.Name] = Pair{Mouth: a.Name, Target: b.Name, To: to, In: in}
			}
		}
		for _, id := range keys(want) {
			if a.Self.Mouth.Targets[id] != want[id].To || a.Self.Mouth.Words[id] != want[id].In {
				pair = append(pair, want[id])
			}
		}
		for _, id := range keys(a.Self.Mouth.Targets) {
			if _, ok := want[id]; !ok {
				unpair = append(unpair, Pair{Mouth: a.Name, Target: id})
			}
		}
	}
	return pair, unpair
}

// Scene is what is there for one organ of me: each source of the organ's
// sense in its location, and, for a sense that observes, each exit (and
// before all, in a location with exits, what place it is), each thing lying
// there (by id) and every other occupant there (by name), as much of their
// appearance as the organ takes; every record marked with the visit it is
// seen on (visitOf). Nothing there is an empty pack.
func Scene(loc Location, organ, me string, here []Here, things []Thing) []Record {
	sense, s, ok := SenseOf(organ)
	if !ok {
		return nil
	}
	var mine time.Time
	for _, h := range here {
		if h.Name == me {
			mine = h.Entered
		}
	}
	var out []Record
	if s.Observes && len(loc.Exits) > 0 {
		out = on(visitOf(mine, time.Time{}), Observed(organ, placeSender(loc.Name), Words("This is "+loc.Title+".")))
	}
	for _, src := range loc.Sources {
		if src.Sense != sense {
			continue
		}
		recs, err := Records(loc.Name, src)
		if err != nil {
			continue // held to the table when it was put
		}
		out = append(out, on(visitOf(mine, time.Time{}), recs)...)
	}
	if s.Observes {
		for _, e := range loc.Exits {
			out = append(out, on(visitOf(mine, time.Time{}), Observed(organ, sender(loc.Name, e.Name), e.Appearance))...)
		}
		ts := append([]Thing(nil), things...)
		sort.Slice(ts, func(i, j int) bool { return ts[i].ID < ts[j].ID })
		for _, t := range ts {
			if t.Location == loc.Name {
				out = append(out, on(visitOf(mine, t.Lies), ThingSeen(organ, t))...)
			}
		}
		others := append([]Here(nil), here...)
		sort.Slice(others, func(i, j int) bool { return others[i].Name < others[j].Name })
		for _, o := range others {
			if o.Name == me || o.Location != loc.Name || o.Self == nil {
				continue
			}
			out = append(out, on(visitOf(mine, o.Entered), Seen(organ, o.Name, o.Self.Looks()))...)
		}
	}
	return out
}

// Seen is what an organ of the others in a body's location takes of its
// appearance, from urn:body:<name>:.
func Seen(organ, body string, appearance json.RawMessage) []Record {
	return Observed(organ, bodySender(body), appearance)
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortStrings(s []string) { sort.Strings(s) }
