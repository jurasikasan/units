// Package body is a socket between the world and a head (CONTRACT.md): it
// opens its own senses and serves where they take input, republishes its own
// perception, and only its own, onto its stream, and offers its acts as MCP
// tools to whoever drives it. It knows nothing of a head.
package body

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Version is stamped at build time (-ldflags "-X github.com/jurasikasan/units/body.Version=…").
var Version = "dev"

// The streams a body reads: the senses' and the ability's own, named in
// their contracts.
const (
	HearingStream = "hearing_events"
	SightStream   = "sight_events"
	SpeechStream  = "speech_events"
	// ProprioceptionStream is the sense of the body itself.
	ProprioceptionStream = "proprioception_events"
)

// What a body's stream, its source and its group are called, {name} its
// BODY_NAME: body_a_events, /bodies/a (acts) and /bodies/a/hearing (percepts).
const (
	streamTemplate = "body_{name}_events"
	sourceTemplate = "/bodies/{name}"
	groupTemplate  = "body_{name}"
)

// Defaults of the knobs (unit.yaml config, CONTRACT §5).
const (
	DefaultPort         = 8080
	DefaultSpeakTimeout = 60 * time.Second
	// DefaultPhraseIdle is how long a phrase that grows waits for its next
	// piece before the body closes it (UNIT-242).
	DefaultPhraseIdle = 10 * time.Second
	DefaultRetry      = 2 * time.Second
	// DefaultPauseWait: a phrase called while another is speaking is not said,
	// as before UNIT-295; a host or a spec says how long one waits for a pause.
	DefaultPauseWait = 0
	// DefaultSenseCheck is how often a sense is asked whether it still has the
	// body's session: how long a body may be deaf or blind after one restarted.
	DefaultSenseCheck = 5 * time.Second
	// The organs' ports and the host they are given out with.
	DefaultOrganHost    = "body"
	DefaultOrganPortMin = 46000
	DefaultOrganPortMax = 46199
	// DefaultStreamRetention is how long a let-go body's stream stays
	// (BODY_STREAM_RETENTION): a judge or a replay reads it after the end.
	DefaultStreamRetention = 24 * time.Hour
	// DefaultStreamMaxLen is about how many entries a body's stream keeps
	// (BODY_STREAM_MAXLEN): every percept, level and quality reports
	// included, so a judge reads a five-minute call whole.
	DefaultStreamMaxLen = 10000
	// DefaultHands is how many things a body holds: two hands.
	DefaultHands = 2
	// DefaultHostGroup is a host's consumer group when it carries bodies
	// made only through its API; one made from the env keeps body_{name}.
	DefaultHostGroup = "bodies"
)

// Config is a body's: who it is, what it is to an observer, its senses, its
// mouth and where it is reached.
type Config struct {
	ID   uuid.UUID
	Name string
	// Appearance is what an observer perceives of it: OpenAI content parts.
	Appearance json.RawMessage
	// Stream is where its perception and acts go; Group its consumer group on
	// the senses' and the ability's streams.
	Stream, Group string
	// The units' MCP endpoints; an empty one is a sense (or a mouth) the body
	// does not have.
	HearingURL, SightURL, ProprioceptionURL, SpeakingURL string
	// SpaceURL is where things are moved for it, and it itself; empty: it picks
	// up, drops and gives nothing, and goes nowhere.
	SpaceURL string
	// Hands is how many things it holds by picking up and being given; 0: no
	// bound.
	Hands int
	// Language is passed to the senses as the session's language; empty lets them guess.
	Language string
	// HearingArgs are hearing's open arguments from the spec, passed as
	// given; idle_timeout_ms is never among them (the body's own, 0).
	HearingArgs map[string]any
	// Voice is speaking's voice_name; required with a mouth.
	Voice string
	// SilentVoice is the voice_name of a phrase no target takes the sound of
	// (UNIT-292): silence as long as the words take; empty: its own, always.
	SilentVoice string
	// BargeIn: a phrase is cut when its ear hears another start speaking
	// (UNIT-218); needs a mouth and an ear.
	BargeIn bool
	// PauseWait is how long a phrase called while another is speaking waits
	// for a pause (UNIT-295); 0: it is not said. Only with BargeIn.
	PauseWait time.Duration
	// WakeWords are what wakes it, said aloud by another; nil: its name.
	WakeWords []string
	// Tools is which acts it has at first, of those it could have.
	Tools ToolFilter
	// URL is the base its host is reached by from outside, for the organs'
	// ready buses in GET /body; empty: they are not told.
	URL string
	// pool is the host's organ ports.
	pool *portPool
	// SpeakTimeout bounds how long speak_aloud waits for its phrase to be spoken.
	SpeakTimeout time.Duration
	// PhraseIdle is how long a phrase that grows waits for its next piece
	// before the body closes it, as if its last piece had come (UNIT-242).
	PhraseIdle time.Duration
	// Retry is the pause before a sense that would not open is asked again,
	// and a held thing that does not answer.
	Retry time.Duration
	// SenseCheck is how often a sense is asked whether it still has the
	// body's session (UNIT-285), and speaking, while it says a phrase
	// (UNIT-293).
	SenseCheck time.Duration
	// ThingCheck is how often a held thing is asked for its tools.
	ThingCheck time.Duration
	// StreamMaxLen is about how many entries its stream keeps: each write
	// trims it, approximately (MAXLEN ~); 0: no cap.
	StreamMaxLen int64
}

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// CheckName: a name goes into a stream's name and a source path, so it is
// kept to lower-case letters, digits, '_' and '-'.
func CheckName(name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("%q: a name is lower-case letters, digits, '_' and '-', at most 63", name)
	}
	return nil
}

// CheckVoice: speaking's voice_name is <engine>_<voice>, and speaking refuses
// a phrase in one that is not.
func CheckVoice(v string) error {
	if engine, voice, _ := strings.Cut(v, "_"); engine == "" || voice == "" {
		return fmt.Errorf("%q is not <engine>_<voice>", v)
	}
	return nil
}

func fill(template, name string) string { return strings.ReplaceAll(template, "{name}", name) }

// StreamFor, SourceFor and GroupFor are a body's defaults by its name.
func StreamFor(name string) string { return fill(streamTemplate, name) }
func SourceFor(name string) string { return fill(sourceTemplate, name) }
func GroupFor(name string) string  { return fill(groupTemplate, name) }

// DerivedID is a body's id when none is configured: the same on every start.
func DerivedID(name string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("urn:units:body:"+name))
}
