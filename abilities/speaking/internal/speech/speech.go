// Package speech manages the live speaking sessions behind the open / speak /
// stop / barge_in_occurred / close tools (MRCPv2's synthesizer verbs, RFC 6787
// §8): it wires each session's mouth (text → audio) to its RTP sink (audio → the
// line over UDP) and publishes speak-complete / session-closed to the
// speech_events stream.
package speech

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"
	"unicode"

	"github.com/jurasikasan/units/abilities/speaking/internal/events"
	"github.com/jurasikasan/units/abilities/speaking/internal/mouth"
	"github.com/jurasikasan/units/abilities/speaking/internal/tts"
)

// Version is stamped into the MCP server identity.
const Version = "0.1.0"

// CodecL16 is the only codec this speech can send: 48 kHz PCM16 mono in
// network byte order (C4 §4). Anything else is reserved (C4 §6).
const CodecL16 = "L16"

// Config is this service's configuration (C4 §5).
type Config struct {
	// MaxSessions is how many sessions may be open at once (SPEECH_MAX_SESSIONS).
	MaxSessions int
	// IdleTimeout is how long an open-but-quiet session lives before it ends
	// on its own with reason "idle" (SPEECH_IDLE_TIMEOUT).
	IdleTimeout time.Duration
	// SynthesisTimeout is how long a phrase may keep the line waiting for a
	// piece of its audio, when its speak names no timeout of its own
	// (SPEECH_SYNTHESIS_TIMEOUT, C4 §2.2).
	SynthesisTimeout time.Duration
	// AppendTimeout is how long an utterance that grows (speak with more) may
	// wait for its next append before it is closed as if its last text had
	// come (SPEECH_APPEND_TIMEOUT, C4 §2.2).
	AppendTimeout time.Duration
}

// DefaultAppendTimeout is Config.AppendTimeout when none is set.
const DefaultAppendTimeout = 10 * time.Second

// DefaultSynthesisTimeout is Config.SynthesisTimeout when none is set.
const DefaultSynthesisTimeout = 10 * time.Second

// SpeakOptions are what a speak may set beyond its text (C4 §2.2).
type SpeakOptions struct {
	// SynthesisTimeout overrides Config.SynthesisTimeout for this phrase; zero
	// keeps the session's.
	SynthesisTimeout time.Duration
	// KeepOnBargeIn lets the phrase play on through barge_in_occurred (speak's
	// kill_on_barge_in false). stop and close still cut it.
	KeepOnBargeIn bool
	// Voice is this phrase's voice, <engine>_<voice> (speak's voice_name, MRCP
	// Voice-Name per request, RFC 6787 §8.4.6); empty keeps the session's. It
	// is this phrase's only: the next speak without one is in the session's.
	Voice string
	// More leaves the utterance open: more of its text comes by Append, the
	// last with more false (speak's more, C4 §2.2).
	More bool
}

// SynthClient is the TTS side the mouth needs. *tts.Client satisfies it; tests
// may stand in with a fake.
type SynthClient = mouth.TTS

// Speech is the session manager behind the three tools.
type Speech struct {
	cfg Config
	tts SynthClient
	pub events.Publisher

	mu       sync.Mutex
	sessions map[string]*session // the live sessions; an ended one is forgotten
	reserved int                 // slots in an in-flight open that has no session yet
	finished map[string]struct{} // ids of ended sessions: close on them is ok
}

// New builds the manager. Zero cfg fields fall back to the C4 defaults:
// 4 sessions, 2m idle timeout, 10s synthesis timeout.
func New(cfg Config, tts SynthClient, pub events.Publisher) *Speech {
	if cfg.MaxSessions <= 0 {
		cfg.MaxSessions = 4
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = 2 * time.Minute
	}
	if cfg.SynthesisTimeout <= 0 {
		cfg.SynthesisTimeout = DefaultSynthesisTimeout
	}
	if cfg.AppendTimeout <= 0 {
		cfg.AppendTimeout = DefaultAppendTimeout
	}
	return &Speech{
		cfg:      cfg,
		tts:      tts,
		pub:      pub,
		sessions: map[string]*session{},
		finished: map[string]struct{}{},
	}
}

// Open starts a new session and returns its id (C4 §2.1). Codec, capacity,
// target and voice are checked in that order; each failure carries its own
// code. The capacity slot is taken under the manager lock — concurrent opens
// cannot exceed the limit — and given back when the open then fails.
// traceparent is the W3C traceparent of the open call (C0 §5); when empty,
// the session's events carry no ce_traceparent at all.
func (sp *Speech) Open(ctx context.Context, to, voice, codec, traceparent string) (string, error) {
	// the codec is strict: exactly L16, nothing else (C4 §2.1)
	if codec == "" {
		codec = CodecL16
	}
	if codec != CodecL16 {
		return "", fmt.Errorf("unsupported_codec: %q (this speech sends %s)", codec, CodecL16)
	}
	// The voice is checked where it is stored (a subject's preferences, against
	// the engines' GET /v1/audio/voices); here only its shape. A voice an engine
	// does not have fails the first speak, cause error.
	if _, _, ok := tts.ModelVoice(voice); !ok {
		return "", fmt.Errorf("unknown_voice: %q is not <engine>_<voice>", voice)
	}
	sp.mu.Lock()
	open := len(sp.sessions) + sp.reserved
	if open >= sp.cfg.MaxSessions {
		sp.mu.Unlock()
		return "", fmt.Errorf("capacity: %d session(s) already open", open)
	}
	sp.reserved++
	sp.mu.Unlock()

	target, err := net.ResolveUDPAddr("udp", to)
	if err != nil {
		sp.mu.Lock()
		sp.reserved--
		sp.mu.Unlock()
		return "", fmt.Errorf("bad_target: %q: %v", to, err)
	}

	sess := newSession(sp, sp.cfg, target, voice, sp.tts, sp.pub, traceparent)
	// The session takes the reserved slot over in one step: released apart,
	// a concurrent open would count the slot twice and fail with capacity
	// below the limit.
	sp.mu.Lock()
	sp.sessions[sess.id] = sess
	sp.reserved--
	sp.mu.Unlock()
	slog.Info("session opened", "session_id", sess.id, "to", to, "voice", voice, "codec", CodecL16)
	return sess.id, nil
}

// sayable is whether text has something a voice says: a letter or a digit
// (unicode L or N). "?", "...", "—" and "" have none; an engine makes silence
// of them, and speaking them would report a phrase spoken that nobody heard
// (UNIT-164).
func sayable(text string) bool {
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return true
		}
	}
	return false
}

// Speak queues text to an open session with the default options and returns
// the request id (C4 §2.2).
func (sp *Speech) Speak(sessionID, text string) (string, error) {
	return sp.SpeakWith(sessionID, text, SpeakOptions{})
}

// SpeakWith is Speak with the options a speak call may set.
func (sp *Speech) SpeakWith(sessionID, text string, opt SpeakOptions) (string, error) {
	if opt.SynthesisTimeout < 0 {
		return "", fmt.Errorf("bad_argument: synthesis_timeout_ms must be positive")
	}
	if !sayable(text) {
		return "", fmt.Errorf("nothing_to_say: nothing to say aloud")
	}
	// As at open, only the name's shape is checked here; a voice the engine
	// does not have fails this phrase, cause error.
	if opt.Voice != "" {
		if _, _, ok := tts.ModelVoice(opt.Voice); !ok {
			return "", fmt.Errorf("unknown_voice: %q is not <engine>_<voice>", opt.Voice)
		}
	}
	if opt.SynthesisTimeout == 0 {
		opt.SynthesisTimeout = sp.cfg.SynthesisTimeout
	}
	sess := sp.get(sessionID)
	if sess == nil {
		return "", fmt.Errorf("unknown_session: %s", sessionID)
	}
	if sess.closed() {
		return "", fmt.Errorf("unknown_session: %s has closed", sessionID)
	}
	sess.touch()
	// The phrase's voice may be another engine's: each piece comes back at 48
	// kHz whatever the engine's rate, so the stream (SSRC, sequence, timestamp)
	// goes on as it would with the session's voice.
	voice := sess.voice
	if opt.Voice != "" {
		voice = opt.Voice
	}
	uid, err := sess.mouth.SpeakWith(mouth.Request{
		Text:             text,
		Voice:            voice,
		SynthesisTimeout: opt.SynthesisTimeout,
		KeepOnBargeIn:    opt.KeepOnBargeIn,
		More:             opt.More,
		AppendTimeout:    sp.cfg.AppendTimeout,
	})
	if err != nil {
		if errors.Is(err, mouth.ErrClosed) {
			return "", fmt.Errorf("unknown_session: %s has closed", sessionID)
		}
		return "", err
	}
	return uid, nil
}

// Append adds text to an utterance a speak with more left open; more false
// closes it (C4 §2.2). Any text is taken, whitespace and half a word too: the
// utterance as a whole had something to say when it was opened. An utterance
// closed, cut or over is not_open: nothing of the text is played.
func (sp *Speech) Append(sessionID, requestID, text string, more bool) error {
	sess := sp.get(sessionID)
	if sess == nil || sess.closed() {
		return fmt.Errorf("unknown_session: %s", sessionID)
	}
	sess.touch()
	switch err := sess.mouth.Append(requestID, text, more); {
	case err == nil:
		return nil
	case errors.Is(err, mouth.ErrClosed):
		return fmt.Errorf("unknown_session: %s has closed", sessionID)
	case errors.Is(err, mouth.ErrNotOpen):
		return fmt.Errorf("not_open: %s is not open for more text: closed, cut, over or not of this session", requestID)
	default:
		return err
	}
}

// Stop cuts what the session is playing and drops its queue at the driver's
// word; the session stays (C4 §2.4, MRCP STOP). It returns once every affected
// request has its speak-complete, cause cancelled.
func (sp *Speech) Stop(sessionID string) error {
	return sp.cut(sessionID, mouth.CauseCancelled)
}

// BargeInOccurred is Stop because the other side started talking (C4 §2.4,
// MRCP BARGE-IN-OCCURRED): the same cut, cause barge-in, of every phrase but
// those whose speak asked to be kept (kill_on_barge_in false).
func (sp *Speech) BargeInOccurred(sessionID string) error {
	return sp.cut(sessionID, mouth.CauseBargeIn)
}

func (sp *Speech) cut(sessionID, cause string) error {
	sess := sp.get(sessionID)
	if sess == nil || sess.closed() {
		return fmt.Errorf("unknown_session: %s", sessionID)
	}
	sess.touch()
	var ids []string
	if cause == mouth.CauseBargeIn {
		ids = sess.mouth.StopBargeIn()
	} else {
		ids = sess.mouth.Stop(cause)
	}
	if len(ids) > 0 {
		slog.Info("session stopped", "session_id", sess.id, "cause", cause, "requests", len(ids))
	}
	return nil
}

// Close ends an open session with reason "closed" (C4 §2.3). Closing a
// session that has already ended is {"ok": true} with no second event.
func (sp *Speech) Close(sessionID string) error {
	sp.mu.Lock()
	sess := sp.sessions[sessionID]
	if sess == nil {
		_, ended := sp.finished[sessionID]
		sp.mu.Unlock()
		if ended {
			return nil // already ended: ok, no second event
		}
		return fmt.Errorf("unknown_session: %s", sessionID)
	}
	sp.mu.Unlock()
	sess.end("closed")
	return nil
}

func (sp *Speech) get(id string) *session {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	return sp.sessions[id]
}

// Len is how many sessions the manager currently holds: an ended session is
// no longer among them.
func (sp *Speech) Len() int {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	return len(sp.sessions)
}

// remove forgets an ended session: its slot is open again and its id no
// longer resolves. Called only after the session's session.closed is out.
func (sp *Speech) remove(id string) {
	sp.mu.Lock()
	delete(sp.sessions, id)
	sp.finished[id] = struct{}{}
	sp.mu.Unlock()
}

// session is one live conversation leg: one mouth, one RTP stream (one SSRC
// for its whole life, C4 §4), one idle watchdog.
type session struct {
	id     string
	voice  string
	target *net.UDPAddr
	ssrc   uint32

	// traceparent is the trace of the open call that made the session (C0 §5):
	// every event of the session carries exactly that value, or none.
	traceparent string

	sp    *Speech
	sink  *rtpSink
	mouth *mouth.Mouth
	pub   events.Publisher
	cfg   Config

	stoppedOnce sync.Once
	stopped     chan struct{} // closed when the session has ended

	mu        sync.Mutex
	idleSince time.Time // zero = playing or never idle
}

func newSession(sp *Speech, cfg Config, target *net.UDPAddr, voice string, tts SynthClient, pub events.Publisher, traceparent string) *session {
	s := &session{
		id:          newSessionID(),
		sp:          sp,
		voice:       voice,
		target:      target,
		ssrc:        newSSRC(),
		cfg:         cfg,
		pub:         pub,
		stopped:     make(chan struct{}),
		traceparent: traceparent,
	}
	s.sink = newRTPSink(s.ssrc, target)
	s.mouth = mouth.New(tts, s.sink, s.onPlayed)
	s.mouth.OnMarker(s.onMarker)
	go s.watchdog()
	return s
}

func (s *session) closed() bool {
	select {
	case <-s.stopped:
		return true
	default:
		return false
	}
}

// touch marks activity: the idle clock starts (or restarts) from now.
func (s *session) touch() {
	s.mu.Lock()
	s.idleSince = time.Time{}
	s.mu.Unlock()
}

// end stops the session with the given reason exactly once (C4 §2.3, §3):
// what is playing is cut, what is queued is dropped, in-flight synthesis is
// abandoned; every request gets its speak-complete before session-closed follows.
func (s *session) end(reason string) {
	s.stoppedOnce.Do(func() {
		close(s.stopped)
		// the session's UDP socket is closed now: further datagrams on it
		// fail.
		s.sink.Close()
		// mouth.Close returns once every request's speak-complete has been
		// emitted, so session-closed can follow and be the last event.
		s.mouth.Close()
		s.publish(events.Event{
			Type:    events.SessionClosed,
			Subject: s.id,
			Data: map[string]any{
				"session_id": s.id,
				"reason":     reason,
			},
		})
		// only once session.closed is out does the manager forget the
		// session: its slot is open, its id is unknown_session.
		s.sp.remove(s.id)
		slog.Info("session ended", "session_id", s.id, "reason", reason)
	})
}

// onMarker publishes a sentence's start in the stream (C4 §3): its first
// frame's RTP timestamp, so a listener knows where in the sound it began.
func (s *session) onMarker(m mouth.Marker) {
	data := map[string]any{
		"session_id":    s.id,
		"request_id":    m.RequestID,
		"text":          m.Text,
		"rtp_timestamp": m.Timestamp,
		"model":         m.Model,
	}
	if m.Cached {
		data["cached"] = true
	}
	s.publish(events.Event{Type: events.SpeechMarker, Subject: s.id, Data: data})
}

// onPlayed publishes one speak-complete (C4 §3). The session goes on whether
// or not the publish lands.
func (s *session) onPlayed(p mouth.Played) {
	data := map[string]any{
		"session_id":       s.id,
		"request_id":       p.RequestID,
		"completion_cause": p.Cause,
		"spoken":           p.Spoken,
		"models":           models(p.Models),
	}
	if p.KeptOnBargeIn {
		data["kept_on_barge_in"] = true
	}
	s.publish(events.Event{Type: events.SpeakComplete, Subject: s.id, Data: data})
}

// models is never null on the wire: a request that said nothing has [].
func models(m []string) []string {
	if m == nil {
		return []string{}
	}
	return m
}

func (s *session) publish(e events.Event) {
	// C0 §5: the cause of every event of this session is the open call that
	// made it, so every event of the session carries exactly that traceparent
	// (or none, when the open call had none).
	e.Traceparent = s.traceparent
	if err := s.pub.Publish(context.Background(), e); err != nil {
		slog.Error("event not published", "type", e.Type, "session_id", s.id, "err", err)
	}
}

// watchdog ends the session after it has been open, idle and empty for
// IdleTimeout (C4 §2.3: ends by itself with reason "idle").
func (s *session) watchdog() {
	interval := s.cfg.IdleTimeout / 5
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	if interval > time.Second {
		interval = time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-s.stopped:
			return
		case <-t.C:
		}
		if s.closed() {
			return
		}
		s.mu.Lock()
		if !s.mouth.Idle() {
			// still playing or something is queued: the idle clock is reset
			s.idleSince = time.Time{}
			s.mu.Unlock()
			continue
		}
		if s.idleSince.IsZero() {
			s.idleSince = time.Now()
			s.mu.Unlock()
			continue
		}
		idleFor := time.Since(s.idleSince)
		s.mu.Unlock()
		if idleFor >= s.cfg.IdleTimeout {
			slog.Info("session idle, ending", "session_id", s.id, "idle_for", idleFor)
			s.end("idle")
			return
		}
	}
}

func newSessionID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("spk-%08x", uint32(b[0])<<24|uint32(b[1])<<16|uint32(b[2])<<8|uint32(b[3]))
}

func newSSRC() uint32 {
	var b [4]byte
	_, _ = rand.Read(b[:])
	v := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	if v == 0 {
		v = 1
	}
	return v
}
