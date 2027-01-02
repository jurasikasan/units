// Package brain is the first brain: a minimal multiplexer of the senses into
// thoughts. It knows the senses only by their CloudEvents, the model only by
// OpenAI's chat completions, its memory only by threads' REST API (CONTRACT.md).
package brain

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// What the brain understands of an event's type: the MRCP recognizer shape
// every sense reports in, whatever its resource (speechrecog, sightrecog, …).
// A sense is known by the suffix, never by its resource.
const (
	suffixStart       = ".start-of-input"
	suffixRecognition = ".recognition-complete"
	// suffixCurrent is a sense's word of what is so now, until its next.
	suffixCurrent = ".current-state"
	// typeBodyAct is a body's record of an act done through it (body
	// CONTRACT §2.2): perceived when someone else did it, passed over when
	// it is the brain's own (known by its traceparent).
	typeBodyAct = "body.act-complete"
	// typeFellAsleep is a body's word that it fell asleep (body CONTRACT
	// §2.10): no percept, the end of what was going on (sleep.go).
	typeFellAsleep = "body.fell-asleep"
	// BodyChannel is the channel a body's acts are perceived on.
	BodyChannel = "body"
)

// Kind is what an event is to the brain.
type Kind int

const (
	// Ignored: a type the brain does not read; counted, then dropped.
	Ignored Kind = iota
	// Start: something is starting on a channel; holds the tick until its
	// recognition comes (or BRAIN_MAX_WAIT).
	Start
	// Recognition: something perceived, in words and maybe a frame.
	Recognition
	// BodyAct: an act done through the body, a percept of channel body
	// unless it is the brain's own.
	BodyAct
	// Current: what is so now is otherwise than it was; no percept, a
	// standing turn is asked for anew.
	Current
	// FellAsleep: the body fell asleep; no percept.
	FellAsleep
)

// Frame is the reference a sense gives for the raw input behind an event,
// the shape senses/sight's CONTRACT names for every sense. The bytes are
// fetched from artifact_store by SHA256.
type Frame struct {
	SHA256      string    `json:"sha256"`
	Space       string    `json:"space"`
	Name        string    `json:"name"`
	ContentType string    `json:"content_type"`
	At          time.Time `json:"at"`
}

// Percept is one recognition as the brain keeps it: perception time from
// the data, transport time from the envelope, arrival from the brain's clock.
type Percept struct {
	Channel   string
	Source    string // ce_source
	ID        string // ce_id
	Type      string // ce_type
	RequestID string
	Text      string
	Read      string
	InputType string
	// Language is the recognition's language (hearing: what STT reports),
	// for the judge's list of backchannels.
	Language string
	Cause    string // completion_cause
	// From is data's source: the sender within the sense — an RTP SSRC, or a
	// named sender like urn:zone:tavern:bard: (hearing CONTRACT §3, §4.2).
	From string
	// Label is From as the model reads it: a named sender by its name, a
	// sender without one as "voice 1" (Sources); empty when From is.
	Label string
	// Started and Ended are perception time: when it happened in the world.
	Started, Ended time.Time
	// Sent is transport time: ce_time, when the sense published it.
	Sent time.Time
	// Received is when the brain read it off the stream.
	Received   time.Time
	Frame      *Frame
	FrameError string
	// While is how it relates to what the brain was doing when it was
	// perceived — `(while you were saying "…")` — set when a thought is
	// framed (Overlap), told before its line (CONTRACT §2.3).
	While string
	// Line is the percept in words as the thought it is in was framed: what
	// the model is shown and memory keeps.
	Line string
	// Told is what a recognition with no words tells, from its input_type
	// and its data's scalar fields: "tones: busy, 3 cycles" (Told, CONTRACT
	// §2.3). Empty when it has words or a frame.
	Told string
	// Urgency is how soon it calls for a reaction, as its sender claimed it
	// on it or on its start (CONTRACT §3.2); never told to the model.
	Urgency Urgency
	// IsState: the sender tells what is there, not what happened; only such
	// a percept can be a repeat (CONTRACT §3).
	IsState bool
	// Visit is the mark of the visit a state is told on, as its sender made
	// it: only compared, never told to the model.
	Visit string
	// telling is, for a state with a source, where this telling of it is.
	telling *telling
	// Ref is where it was read, to be acknowledged when it is done with.
	Ref Ref
	// seq is its entry in memory when it is there already: read again after a
	// restart, or owed an answer.
	seq int64
}

// Empty is a recognition with nothing in it to think about: no words, no
// frame, nothing told of it.
func (p Percept) Empty() bool {
	return p.Text == "" && p.Read == "" && p.Frame == nil && p.Told == ""
}

// Event is one stream entry as the brain reads it.
type Event struct {
	Kind      Kind
	Type      string
	Channel   string
	Source    string
	ID        string
	RequestID string
	// InputType is a start's or a recognition's input_type: what attention
	// it takes is keyed by it (hearing.speech).
	InputType string
	// From is a start's sender, data's source.
	From string
	// Urgency is what data.urgency claims, UrgencySaid whether it did.
	Urgency     Urgency
	UrgencySaid bool
	// Traceparent is the entry's ce_traceparent: whose act a BodyAct is.
	Traceparent string
	// Percept is set for a Recognition and a BodyAct.
	Percept *Percept
	// Ref is where it was read.
	Ref Ref
}

// Key identifies an event for deduplication: contracts/events.md, source + id.
func (e Event) Key() string { return e.Source + "\x00" + e.ID }

// ErrMalformed: an entry the brain cannot read as a sense's event.
var ErrMalformed = errors.New("malformed event")

var sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ChannelOf names a channel by the event's source: /senses/sight is sight.
func ChannelOf(source string) string {
	return path.Base(strings.TrimRight(source, "/"))
}

// ParseEvent reads a stream entry in the envelope of contracts/events.md.
// Only ce_source, ce_id, ce_type, ce_time, ce_traceparent and, for the types
// it reads, data's request_id, started_at, ended_at, text, read, input_type,
// completion_cause, source, urgency, is_state, visit, frame and frame_error — with no words, the scalar
// fields its input_type tells (Told) — and a body's act's tool, args,
// is_error, error, started_at, ended_at — are looked at.
func ParseEvent(fields map[string]any, received time.Time) (Event, error) {
	str := func(k string) string { s, _ := fields[k].(string); return s }
	e := Event{Type: str("ce_type"), Source: str("ce_source"), ID: str("ce_id"), Traceparent: str("ce_traceparent")}
	if e.Type == "" || e.Source == "" || e.ID == "" {
		return e, fmt.Errorf("%w: ce_type, ce_source and ce_id are required", ErrMalformed)
	}
	e.Channel = ChannelOf(e.Source)
	if e.Channel == "" || e.Channel == "." || e.Channel == "/" {
		return e, fmt.Errorf("%w: ce_source %q names no channel", ErrMalformed, e.Source)
	}
	switch {
	case e.Type == typeBodyAct:
		return parseBodyAct(e, str("data"), str("ce_time"), received)
	case e.Type == typeFellAsleep:
		e.Kind = FellAsleep
		return e, nil
	case strings.HasSuffix(e.Type, suffixCurrent):
		e.Kind = Current
		return e, nil
	case strings.HasSuffix(e.Type, suffixStart):
		e.Kind = Start
	case strings.HasSuffix(e.Type, suffixRecognition):
		e.Kind = Recognition
	default:
		return e, nil
	}

	var data struct {
		RequestID  string          `json:"request_id"`
		Text       string          `json:"text"`
		Read       string          `json:"read"`
		InputType  string          `json:"input_type"`
		Language   string          `json:"language"`
		Cause      string          `json:"completion_cause"`
		Source     string          `json:"source"`
		StartedAt  time.Time       `json:"started_at"`
		EndedAt    time.Time       `json:"ended_at"`
		Frame      json.RawMessage `json:"frame"`
		FrameError string          `json:"frame_error"`
		Urgency    json.RawMessage `json:"urgency"`
		IsState    json.RawMessage `json:"is_state"`
		Visit      json.RawMessage `json:"visit"`
	}
	if err := json.Unmarshal([]byte(str("data")), &data); err != nil {
		return e, fmt.Errorf("%w: data: %v", ErrMalformed, err)
	}
	e.RequestID, e.InputType = data.RequestID, data.InputType
	e.Urgency, e.UrgencySaid = parseUrgency(data.Urgency)
	if e.Kind == Start {
		e.From = strings.TrimSpace(data.Source)
		return e, nil
	}
	if data.StartedAt.IsZero() {
		return e, fmt.Errorf("%w: a recognition without started_at", ErrMalformed)
	}
	p := &Percept{
		Channel: e.Channel, Source: e.Source, ID: e.ID, Type: e.Type,
		RequestID: data.RequestID, Text: strings.TrimSpace(data.Text), Read: strings.TrimSpace(data.Read),
		InputType: data.InputType, Language: strings.TrimSpace(data.Language), Cause: data.Cause, From: strings.TrimSpace(data.Source),
		Started: data.StartedAt.UTC(), Ended: data.EndedAt.UTC(),
		Received: received, FrameError: data.FrameError, IsState: string(data.IsState) == "true",
	}
	if v := string(data.Visit); v != "null" {
		p.Visit = v
	}
	if p.Ended.IsZero() || p.Ended.Before(p.Started) {
		p.Ended = p.Started
	}
	if t, err := time.Parse(time.RFC3339Nano, str("ce_time")); err == nil {
		p.Sent = t.UTC()
	}
	if len(data.Frame) > 0 && string(data.Frame) != "null" {
		var f Frame
		switch err := json.Unmarshal(data.Frame, &f); {
		case err != nil:
			p.FrameError = "frame: " + err.Error()
		case !sha256Pattern.MatchString(f.SHA256):
			p.FrameError = "frame: sha256 is not 64 lower-case hex digits"
		default:
			if f.ContentType == "" {
				f.ContentType = "image/jpeg"
			}
			p.Frame = &f
		}
	}
	if p.Text == "" && p.Read == "" && p.Frame == nil {
		p.Told = toldOf(str("data"), p.InputType, p.Started, p.Ended)
	}
	e.Percept = p
	return e, nil
}

// parseBodyAct reads a body's act as a percept of channel body: "did <tool>
// <args>", when it was done.
func parseBodyAct(e Event, raw, ceTime string, received time.Time) (Event, error) {
	var data struct {
		Tool      string          `json:"tool"`
		Args      json.RawMessage `json:"args"`
		IsError   bool            `json:"is_error"`
		Error     string          `json:"error"`
		StartedAt time.Time       `json:"started_at"`
		EndedAt   time.Time       `json:"ended_at"`
	}
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return e, fmt.Errorf("%w: data: %v", ErrMalformed, err)
	}
	if data.Tool == "" {
		return e, fmt.Errorf("%w: a body's act without its tool", ErrMalformed)
	}
	e.Kind, e.Channel = BodyAct, BodyChannel
	args := strings.TrimSpace(string(data.Args))
	if args == "" || args == "null" {
		args = "{}"
	}
	text := "did " + data.Tool + " " + args
	if data.IsError {
		text += " (failed: " + data.Error + ")"
	}
	p := &Percept{Channel: BodyChannel, Source: e.Source, ID: e.ID, Type: e.Type, Text: text,
		Started: data.StartedAt.UTC(), Ended: data.EndedAt.UTC(), Received: received}
	if t, err := time.Parse(time.RFC3339Nano, ceTime); err == nil {
		p.Sent = t.UTC()
	}
	if p.Started.IsZero() {
		p.Started = p.Sent
	}
	if p.Started.IsZero() {
		p.Started = received.UTC()
	}
	if p.Ended.IsZero() || p.Ended.Before(p.Started) {
		p.Ended = p.Started
	}
	e.Percept = p
	return e, nil
}

// Sources names the senders a brain perceives, for the model: one label per
// sender (its From) across every channel, stable within the brain's life — a
// body heard and then seen is the same label on both. A named sender
// (hearing's ready bus, sight's sight_in: a base name like
// urn:zone:tavern:bard:) goes by the name it gave itself, its last segment
// (bard); another sender whose short name is already given — on any channel —
// is that name's next (bard 2), and the first keeps it. Memory holds whom such
// a label names, so a brain made anew calls everybody as it did (Recalled). A
// sender with no name — an RTP SSRC — is not known to be anyone: it is
// "voice N" (speech) or "source N" (anything else), numbered in the order
// first heard. Numbers go on after the highest seen in recall, so a restarted
// brain never gives another voice a number its memory already holds.
type Sources struct {
	mu     sync.Mutex
	labels map[string]string // from → label, whatever the channel
	taken  map[string]bool   // labels given
	next   map[string]int    // noun → its next number
}

var numbered = regexp.MustCompile(`^(voice|source) (\d+)$`)

// Recalled takes in whom memory names: a named sender has the label its lines
// have, unless this brain has given it one or that label already, and the
// numbering is raised past every "voice N" and "source N".
func (s *Sources) Recalled(notes []perceptNote) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	for _, note := range notes {
		if note.Source != "" {
			if _, given := s.labels[note.Source]; !given && !s.taken[note.Sender] {
				s.labels[note.Source], s.taken[note.Sender] = note.Sender, true
			}
			continue
		}
		if m := numbered.FindStringSubmatch(note.Sender); m != nil {
			if n, err := strconv.Atoi(m[2]); err == nil && n >= s.next[m[1]] {
				s.next[m[1]] = n + 1
			}
		}
	}
}

// Labels are those given, to know a line's head by.
func (s *Sources) Labels() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(maps.Keys(s.taken))
}

func (s *Sources) init() {
	if s.labels == nil {
		s.labels, s.taken, s.next = map[string]string{}, map[string]bool{}, map[string]int{}
	}
}

// Label is p's sender as the model reads it, or "" when p names none.
func (s *Sources) Label(p Percept) string {
	if p.From == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	key := p.From
	if l, ok := s.labels[key]; ok {
		return l
	}
	var l string
	if name := senderName(p.From); name != "" {
		l = nameLabel(name)
		for n := 2; s.taken[l]; n++ {
			l = nameLabel(name + " " + strconv.Itoa(n))
		}
	} else {
		noun := "source"
		if p.InputType == "speech" {
			noun = "voice"
		}
		if s.next[noun] < 1 {
			s.next[noun] = 1
		}
		l = noun + " " + strconv.Itoa(s.next[noun])
		s.next[noun]++
	}
	s.labels[key], s.taken[l] = l, true
	return l
}

// nameLabel is a named sender's label: its name, but one that reads as a sender
// with no name ("voice 2") is told apart from it ("voice #2").
func nameLabel(name string) string {
	if numbered.MatchString(strings.ToLower(name)) {
		i := strings.LastIndexByte(name, ' ')
		return name[:i+1] + "#" + name[i+1:]
	}
	return name
}

// senderName is a named sender's own name: the last segment of a base name
// (urn:zone:tavern:bard: is bard); "" for a source that is no name (an
// SSRC, which has no colon).
func senderName(from string) string {
	if !strings.Contains(from, ":") {
		return ""
	}
	parts := strings.Split(strings.TrimRight(from, ":"), ":")
	if name := strings.TrimSpace(parts[len(parts)-1]); name != "" {
		return name
	}
	return from
}
