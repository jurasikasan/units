package space

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Record is one SenML record (RFC 8428) on an organ's ready bus: a sender
// named in bn, the record in n, words in vs or bytes (base64url) in vd.
// IsState, a field of ours beside SenML's (a reader that does not know it
// passes it over, RFC 8428 §4.4), says the record tells what is there, not
// what happened: sent again unchanged, it is nothing new to a mind.
// Visit, a field of ours too, marks the visit a state is seen on (visitOf).
type Record struct {
	BaseName string `json:"bn,omitempty"`
	Name     string `json:"n"`
	String   string `json:"vs,omitempty"`
	Data     string `json:"vd,omitempty"`
	IsState  bool   `json:"is_state,omitempty"`
	Visit    string `json:"visit,omitempty"`
}

// Sense is one row of the table: the body organ that takes it, and what each
// kind of content part becomes on that organ's ready bus.
type Sense struct {
	Organ string
	Parts map[string]func(Part) (Record, error)
	// Observes: what an observer perceives of a body or a thing there (its
	// appearance) comes through it, each part this row takes as a source's
	// would; hearing does not (a body's words are not speech).
	Observes bool
}

// Senses is the table. A sense not here is refused on a source; adding one
// (smell) is a row: its organ and its parts.
var Senses = map[string]Sense{
	// hearing CONTRACT §4.2: speech, words heard.
	"hearing": {Organ: "ear", Parts: map[string]func(Part) (Record, error){
		"text": text("speech"),
	}},
	// sight CONTRACT §4.2: a description in words, a frame as a JPEG or PNG.
	"sight": {Organ: "eye", Observes: true, Parts: map[string]func(Part) (Record, error){
		"text":      text("description"),
		"image_url": frame,
	}},
}

// SenseOf is the sense an organ is for ("ear" → hearing).
func SenseOf(organ string) (string, Sense, bool) {
	for name, s := range Senses {
		if s.Organ == organ {
			return name, s, true
		}
	}
	return "", Sense{}, false
}

func text(n string) func(Part) (Record, error) {
	return func(p Part) (Record, error) {
		if strings.TrimSpace(p.Text) == "" {
			return Record{}, errors.New("a text part with no text")
		}
		return Record{Name: n, String: p.Text}, nil
	}
}

// frame is an image_url part whose url is a data: URL of a JPEG or PNG; it
// goes as SenML's data value, base64url without padding (RFC 8428 §4.3).
func frame(p Part) (Record, error) {
	if p.ImageURL == nil {
		return Record{}, errors.New("an image_url part with no url")
	}
	u := p.ImageURL.URL
	head, b64, ok := strings.Cut(u, ",")
	if !ok || (head != "data:image/jpeg;base64" && head != "data:image/png;base64") {
		return Record{}, errors.New("an image is a data: URL of a JPEG or PNG, base64 (data:image/jpeg;base64,…)")
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(b64)
	}
	if err != nil || len(raw) == 0 {
		return Record{}, errors.New("an image's data is not base64")
	}
	if !isJPEG(raw) && !isPNG(raw) {
		return Record{}, errors.New("an image's bytes are no JPEG or PNG")
	}
	return Record{Name: "frame", Data: base64.RawURLEncoding.EncodeToString(raw)}, nil
}

func isJPEG(b []byte) bool { return len(b) > 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF }
func isPNG(b []byte) bool  { return len(b) > 8 && string(b[:8]) == "\x89PNG\r\n\x1a\n" }

// Records is what a source sends to its sense's organ, in its parts' order,
// each named urn:space:<location>:<source>: and told as a state. A sense the table does not know,
// content that is no content parts, or a part the sense does not take is an
// error.
func Records(location string, src Source) ([]Record, error) {
	sense, ok := Senses[src.Sense]
	if !ok {
		return nil, fmt.Errorf("a sense the table knows: %s", known())
	}
	var parts []Part
	if err := json.Unmarshal(src.Content, &parts); err != nil || len(parts) == 0 {
		return nil, errors.New(`content is OpenAI's content parts, [{"type":"text","text":…}]`)
	}
	out := make([]Record, 0, len(parts))
	for i, p := range parts {
		f, ok := sense.Parts[p.Type]
		if !ok {
			return nil, fmt.Errorf("part %d: %s takes no %q part", i, src.Sense, p.Type)
		}
		r, err := f(p)
		if err != nil {
			return nil, fmt.Errorf("part %d: %w", i, err)
		}
		r.BaseName, r.IsState = sender(location, src.Name), true
		out = append(out, r)
	}
	return out, nil
}

// Observed is what one organ takes of an appearance (OpenAI content parts),
// each record named bn and told as a state, in the parts' order: the parts its row takes, as a
// source's would be. A part no organ takes, one it cannot make a record of
// (an image by link), or an appearance that is no parts is skipped; an
// organ that observes nothing gets nothing.
func Observed(organ, bn string, appearance json.RawMessage) []Record {
	_, sense, ok := SenseOf(organ)
	if !ok || !sense.Observes || len(appearance) == 0 {
		return nil
	}
	var parts []Part
	if json.Unmarshal(appearance, &parts) != nil {
		return nil
	}
	var out []Record
	for _, p := range parts {
		f, ok := sense.Parts[p.Type]
		if !ok {
			continue
		}
		r, err := f(p)
		if err != nil {
			continue
		}
		r.BaseName, r.IsState = bn, true
		out = append(out, r)
	}
	return out
}

// visitOf is the mark of a visit: since when the viewer is in the location,
// and since when what is seen is there (zero: always, a source). Either come
// in again, it is another mark, and the same state is no repeat. Both
// instants are kept, so a restart leaves it as it was; to anybody else it is
// only equal or not.
func visitOf(viewer, seen time.Time) string {
	mark := strconv.FormatInt(viewer.UnixMicro(), 36)
	if !seen.IsZero() {
		mark += "." + strconv.FormatInt(seen.UnixMicro(), 36)
	}
	return mark
}

// on marks records as seen on a visit.
func on(visit string, recs []Record) []Record {
	for i := range recs {
		recs[i].Visit = visit
	}
	return recs
}

// Words is an appearance of words only: one text part.
func Words(text string) json.RawMessage {
	b, _ := json.Marshal([]Part{{Type: "text", Text: text}})
	return b
}

// checkAppearance holds an appearance to its shape: a JSON array of one or
// more objects, each with a type; compacted. What a part says is read when
// it is shown.
func checkAppearance(appearance json.RawMessage) (json.RawMessage, error) {
	var parts []map[string]json.RawMessage
	if err := json.Unmarshal(appearance, &parts); err != nil || len(parts) == 0 {
		return nil, errors.New(`appearance is OpenAI's content parts, [{"type":"text","text":…}, {"type":"image_url","image_url":{"url":"data:…"}}]`)
	}
	for i, p := range parts {
		var typ string
		if json.Unmarshal(p["type"], &typ) != nil || typ == "" {
			return nil, fmt.Errorf("appearance: part %d has no type", i)
		}
	}
	var out bytes.Buffer
	if err := json.Compact(&out, appearance); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func sender(location, name string) string { return "urn:space:" + location + ":" + name + ":" }

// bodySender is the SenML bn a body is perceived from: one identity wherever
// it is, as a thing's is, so whoever meets it again knows it for the same.
func bodySender(body string) string { return "urn:body:" + body + ":" }

func known() string {
	names := make([]string, 0, len(Senses))
	for n := range Senses {
		names = append(names, n)
	}
	sortStrings(names)
	return strings.Join(names, ", ")
}
