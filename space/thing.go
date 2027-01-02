package space

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	apiv0 "github.com/modelcontextprotocol/registry/pkg/api/v0"
	"github.com/modelcontextprotocol/registry/pkg/model"
)

// Thing is something in the world that moves: it lies in a location or is
// held by an occupant, may break, and may be an MCP server (Server, the MCP
// Registry's server.json) reached by its holder. A source is fixed
// scenery with content; a thing is not.
type Thing struct {
	ID string `json:"id"`
	// Appearance is what an observer perceives of it: OpenAI content parts.
	Appearance json.RawMessage `json:"appearance"`
	// Description is appearance's older name, read for one release
	// (UNIT-155) as one text part; never kept or told.
	Description string            `json:"description,omitempty"`
	State       string            `json:"state"`
	Location    string            `json:"location,omitempty"`
	HeldBy      string            `json:"held_by,omitempty"`
	Server      *apiv0.ServerJSON `json:"server,omitempty"`
	// Headers are the values of the remote's headers, by name: secrets of
	// the world, kept, sent to the holder's body, never told.
	Headers map[string]string `json:"-"`
	Made    time.Time         `json:"made_at"`
	// Since is since when it lies, or is held, where it is: for the mark of a
	// visit (visitOf), and for its holder to know it was out of its hands.
	Since time.Time `json:"-"`
	// GivenBy is who gave it to its holder; empty when nobody did.
	GivenBy string `json:"-"`
}

// A thing's states.
const (
	Whole  = "whole"
	Broken = "broken"
)

// thingSender is the SenML bn a thing is perceived from, lying somewhere or
// held (its screen, body CONTRACT §2.8): one identity.
func thingSender(id string) string { return "urn:thing:" + id + ":" }

// placeSender is a location itself as a source: what space says to an actor
// (an act refused).
func placeSender(location string) string { return "urn:space:" + location + ":" }

// ThingSeen is what an organ there takes of a thing lying in a location.
func ThingSeen(organ string, t Thing) []Record {
	return Observed(organ, thingSender(t.ID), t.Appearance)
}

// Check holds a thing to the contract: an id named as a location is, an
// appearance (or, for one release, a description), a state, exactly one of
// location and held_by, and a server reached by one streamable-http remote
// whose every header has a value. It answers the thing as kept: a
// description turned into one text part, state whole when none.
func (t Thing) Check() (Thing, error) {
	t.Description = strings.TrimSpace(t.Description)
	given := len(bytes.TrimSpace(t.Appearance)) > 0 && string(bytes.TrimSpace(t.Appearance)) != "null"
	switch {
	case given && t.Description != "":
		return t, fmt.Errorf("%w: appearance and description are both given: description is appearance's older name, give one", ErrInvalid)
	case !given && t.Description == "":
		return t, fmt.Errorf("%w: a thing has an appearance, what an observer perceives of it", ErrInvalid)
	case !given:
		t.Appearance, t.Description = Words(t.Description), ""
	default:
		a, err := checkAppearance(t.Appearance)
		if err != nil {
			return t, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		t.Appearance = a
	}
	if t.State == "" {
		t.State = Whole
	}
	switch {
	case !nameRule.MatchString(t.ID):
		return t, fmt.Errorf("%w: a thing is named 2 to 32 of a-z, 0-9, _ and -, starting with a letter", ErrInvalid)
	case t.State != Whole && t.State != Broken:
		return t, fmt.Errorf("%w: a thing's state is whole or broken", ErrInvalid)
	case (t.Location == "") == (t.HeldBy == ""):
		return t, fmt.Errorf("%w: a thing lies in a location or is held by an occupant: exactly one of location, held_by", ErrInvalid)
	case t.HeldBy != "" && !bodyRule.MatchString(t.HeldBy):
		return t, fmt.Errorf("%w: held_by is an occupant's name", ErrInvalid)
	}
	if t.Server == nil {
		if len(t.Headers) > 0 {
			return t, fmt.Errorf("%w: headers are for a thing with a server", ErrInvalid)
		}
		return t, nil
	}
	if _, err := t.reach(); err != nil {
		return t, fmt.Errorf("%w: server: %v", ErrInvalid, err)
	}
	return t, nil
}

// ToHolder is a thing as its holder's body is told it, asking (CONTRACT §6.3):
// what it looks like in words and, when it works, where its MCP is reached.
type ToHolder struct {
	ID          string            `json:"id"`
	Description string            `json:"description,omitempty"`
	MCP         string            `json:"mcp,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	By          string            `json:"by,omitempty"` // who gave it
	Since       time.Time         `json:"since"`
}

// reach is where t's server is reached: its streamable-http remote's url, and
// each header the remote declares with the value kept for it, else the one
// server.json gives (a fixed value, or the default). A header kept that the
// remote does not declare, a required one with no value, a url with
// variables, or no streamable-http remote is an error.
func (t Thing) reach() (ToHolder, error) {
	var r *model.Transport
	for i := range t.Server.Remotes {
		if t.Server.Remotes[i].Type == model.TransportTypeStreamableHTTP {
			r = &t.Server.Remotes[i]
			break
		}
	}
	if r == nil {
		return ToHolder{}, fmt.Errorf("a thing's MCP is a remote of type %s", model.TransportTypeStreamableHTTP)
	}
	u, err := url.Parse(r.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.ContainsAny(r.URL, "{}") {
		return ToHolder{}, fmt.Errorf("the remote's url is an http(s) URL without variables, not %q", r.URL)
	}
	h := ToHolder{MCP: r.URL, Headers: map[string]string{}}
	declared := map[string]bool{}
	for _, kv := range r.Headers {
		declared[kv.Name] = true
		v, ok := t.Headers[kv.Name]
		if !ok {
			v = kv.Value
			if v == "" {
				v = kv.Default
			}
		}
		switch {
		case strings.ContainsAny(v, "{}"):
			return ToHolder{}, fmt.Errorf("header %s: a value with variables is not taken", kv.Name)
		case v == "" && kv.IsRequired:
			return ToHolder{}, fmt.Errorf("header %s is required: give its value in headers", kv.Name)
		case v != "":
			h.Headers[kv.Name] = v
		}
	}
	for _, n := range sortedKeys(t.Headers) {
		if !declared[n] {
			return ToHolder{}, fmt.Errorf("header %s is not one the remote declares", n)
		}
	}
	return h, nil
}

// toHolder is t for its holder's body; a broken one is not reached.
func (t Thing) toHolder() ToHolder {
	var g ToHolder
	if t.State == Whole && t.Server != nil {
		g, _ = t.reach() // held to its shape when it was put
	}
	g.ID, g.Description, g.By, g.Since = t.ID, inWords(t.Appearance), t.GivenBy, t.Since
	return g
}

// told is t as GET tells it: header values that server.json itself carries
// for a secret are left out, as the kept ones are.
func (t Thing) told() Thing {
	if t.Server == nil {
		return t
	}
	b, _ := json.Marshal(t.Server)
	var s apiv0.ServerJSON
	_ = json.Unmarshal(b, &s)
	for i := range s.Remotes {
		for j := range s.Remotes[i].Headers {
			if s.Remotes[i].Headers[j].IsSecret {
				s.Remotes[i].Headers[j].Value = ""
			}
		}
	}
	t.Server = &s
	return t
}

// ThingFilter narrows a list of things: by where they lie, or by who holds
// them; empty, every one.
type ThingFilter struct{ Location, HeldBy string }

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
