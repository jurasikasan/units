// Package space knows where bodies are and makes them perceive by it.
//
// A location is made before anybody comes into it and holds its sources —
// things a sense takes in, each on its own: a bard singing, a fire in the
// hearth, a painting on the wall. An occupant is a body in a location. Space
// pairs every mouth with every other ear in the same location, and sends what
// is there to each perceiving organ's ready bus (body CONTRACT §2.7) as SenML:
// on coming in, on a body made anew, on a sense attached behind an organ, on a
// look_around. What a source becomes for an organ is the sense table's
// (senses.go).
package space

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata" // the image has no zone files of its own
)

// Location is a place, made before anybody comes into it. Timezone is the
// clock it lives by, an IANA name, or "" when nobody said: space keeps it for
// whoever plays the world, and converts nothing by it.
type Location struct {
	Name     string   `json:"name"`
	Title    string   `json:"title"`
	Timezone string   `json:"timezone,omitempty"`
	Sources  []Source `json:"sources"`
	Exits    []Exit   `json:"exits,omitempty"`
}

// Source is a thing in a location that a sense takes in. Name addresses it
// (SenML bn urn:space:<location>:<source>:); Description is what a perceiver
// may call it, stored and served, not delivered yet; Content is OpenAI's
// content parts.
type Source struct {
	Name        string          `json:"name"`
	Sense       string          `json:"sense"`
	Description string          `json:"description,omitempty"`
	Content     json.RawMessage `json:"content"`
}

// Part is one OpenAI content part, as far as it is read here.
type Part struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL *struct {
		URL string `json:"url"`
	} `json:"image_url,omitempty"`
}

// Occupant is a body in a location: Name is the body's name (its stream is
// body_<name>_events), Body its base URL on its host
// (http://bodies:8080/bodies/a), Entered when it came into this location.
type Occupant struct {
	Name     string    `json:"name"`
	Location string    `json:"location"`
	Body     string    `json:"body"`
	Entered  time.Time `json:"entered_at"`
}

// Absent is one who left the world: where it was, and its body's URL there,
// for its coming back.
type Absent struct {
	Name     string    `json:"name"`
	Location string    `json:"location"`
	Body     string    `json:"body"`
	Left     time.Time `json:"left_at"`
}

var (
	ErrNotFound        = errors.New("not found")
	ErrExists          = errors.New("a location of that name is there already")
	ErrInvalid         = errors.New("invalid")
	ErrUnknownLocation = errors.New("no such location")
)

// InUse is a location that is not taken away: an occupant is in it, or a thing
// lies in it.
type InUse struct{ Occupants, Things []string }

func (e InUse) Error() string {
	var why []string
	if len(e.Occupants) > 0 {
		why = append(why, "in it: "+strings.Join(e.Occupants, ", "))
	}
	if len(e.Things) > 0 {
		why = append(why, "lying in it: "+strings.Join(e.Things, ", "))
	}
	return strings.Join(why, "; ")
}

var (
	nameRule = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)
	bodyRule = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`) // as the body host names a body
)

// Check holds a location to the contract: names, a title, a zone that is one, each source of a
// sense the table knows with parts that sense takes, each exit leading to another place. It answers the location
// as it is kept: title trimmed, sources never null.
func (l Location) Check() (Location, error) {
	l.Title = strings.TrimSpace(l.Title)
	if !nameRule.MatchString(l.Name) {
		return l, fmt.Errorf("%w: a location is named 2 to 32 of a-z, 0-9, _ and -, starting with a letter", ErrInvalid)
	}
	if l.Title == "" {
		return l, fmt.Errorf("%w: a location has a title", ErrInvalid)
	}
	if l.Timezone != "" {
		// "Local" is the zone of the machine space runs on, not of a place.
		if _, err := time.LoadLocation(l.Timezone); err != nil || l.Timezone == "Local" {
			return l, fmt.Errorf("%w: timezone %q is not an IANA name, like Europe/Kyiv", ErrInvalid, l.Timezone)
		}
	}
	seen := map[string]bool{}
	for i, src := range l.Sources {
		if !nameRule.MatchString(src.Name) || seen[src.Name] {
			return l, fmt.Errorf("%w: source %d: a name of its own, named as a location is", ErrInvalid, i)
		}
		seen[src.Name] = true
		if _, err := Records(l.Name, src); err != nil {
			return l, fmt.Errorf("%w: source %s: %v", ErrInvalid, src.Name, err)
		}
	}
	for i, e := range l.Exits {
		if !nameRule.MatchString(e.Name) || seen[e.Name] {
			return l, fmt.Errorf("%w: exit %d: a name of its own, among the sources too, named as a location is", ErrInvalid, i)
		}
		seen[e.Name] = true
		if err := e.check(l.Name); err != nil {
			return l, fmt.Errorf("%w: exit %s: %v", ErrInvalid, e.Name, err)
		}
	}
	if l.Sources == nil {
		l.Sources = []Source{}
	}
	return l, nil
}

// CheckOccupant holds a PUT /occupants/{body} to the contract. What it leaves
// out, a location or a body, is the store's to fill in.
func CheckOccupant(o Occupant) (Occupant, error) {
	o.Body = strings.TrimRight(strings.TrimSpace(o.Body), "/")
	if !bodyRule.MatchString(o.Name) {
		return o, fmt.Errorf("%w: a body is named by lower-case letters, digits, _ and -", ErrInvalid)
	}
	if o.Body == "" {
		return o, nil
	}
	u, err := url.Parse(o.Body)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return o, fmt.Errorf("%w: body is the body's URL on its host, e.g. http://bodies:8080/bodies/%s", ErrInvalid, o.Name)
	}
	return o, nil
}
