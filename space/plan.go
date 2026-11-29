package space

import "sort"

// Self is a body and its organs as its host tells them (body CONTRACT §2.4),
// as far as space reads it.
type Self struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Ears        []Organ `json:"ears"`
	Eyes        []Organ `json:"eyes"`
	Mouth       *Mouth  `json:"mouth"`
	// Held is what its hands carry (body CONTRACT §2.8); nil when the body
	// does not say.
	Held []Held `json:"held"`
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
	VideoIn string `json:"video_in,omitempty"`
	Open    bool   `json:"open"`
	Sense   bool   `json:"sense"`
}

// Mouth is whom it is paired with, by name.
type Mouth struct {
	Open    bool              `json:"open"`
	Targets map[string]string `json:"targets"`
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

func (s *Self) ear() string {
	if e := s.organ("ear"); e != nil {
		return e.AudioIn
	}
	return ""
}

// Here is an occupant with its body as last known (nil: not made, or let go).
type Here struct {
	Name, Location string
	Self           *Self
}

// Pair is a mouth to pair with an ear (To), or, with To empty, to unpair.
type Pair struct{ Mouth, Target, To string }

// Plan is who hears whom: in a location every mouth paired with every other
// ear there, and with no ear elsewhere. pair are the pairs to make, unpair
// those to undo, each sorted by mouth, then target.
func Plan(here []Here) (pair, unpair []Pair) {
	hs := append([]Here(nil), here...)
	sort.Slice(hs, func(i, j int) bool { return hs[i].Name < hs[j].Name })
	for _, a := range hs {
		if a.Self == nil || a.Self.Mouth == nil {
			continue
		}
		want := map[string]string{}
		for _, b := range hs {
			if b.Name == a.Name || b.Location != a.Location {
				continue
			}
			if in := b.Self.ear(); in != "" {
				want[b.Name] = in
			}
		}
		for _, id := range keys(want) {
			if a.Self.Mouth.Targets[id] != want[id] {
				pair = append(pair, Pair{Mouth: a.Name, Target: id, To: want[id]})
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
// sense in its location, and, for a sense that sees bodies, each thing lying
// there (by id) and every other occupant's description there. Nothing there
// is an empty pack.
func Scene(loc Location, organ, me string, here []Here, things []Thing) []Record {
	sense, s, ok := SenseOf(organ)
	if !ok {
		return nil
	}
	var out []Record
	for _, src := range loc.Sources {
		if src.Sense != sense {
			continue
		}
		recs, err := Records(loc.Name, src)
		if err != nil {
			continue // held to the table when it was put
		}
		out = append(out, recs...)
	}
	if s.Bodies != "" {
		ts := append([]Thing(nil), things...)
		sort.Slice(ts, func(i, j int) bool { return ts[i].ID < ts[j].ID })
		for _, t := range ts {
			if t.Location == loc.Name && t.Description != "" {
				out = append(out, ThingSeen(t))
			}
		}
		others := append([]Here(nil), here...)
		sort.Slice(others, func(i, j int) bool { return others[i].Name < others[j].Name })
		for _, o := range others {
			if o.Name == me || o.Location != loc.Name || o.Self == nil || o.Self.Description == "" {
				continue
			}
			out = append(out, Seen(loc.Name, o.Name, o.Self.Description))
		}
	}
	return out
}

// Seen is a body's description as the others in its location see it.
func Seen(location, body, description string) Record {
	return Record{BaseName: bodySender(location, body), Name: Senses["sight"].Bodies, String: description}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortStrings(s []string) { sort.Strings(s) }
