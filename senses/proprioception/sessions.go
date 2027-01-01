package proprioception

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jurasikasan/units/senses/proprioception/internal/senml"
	"github.com/jurasikasan/units/shared/events"
)

// The stream, its source and the events on it (CONTRACT §3).
const (
	EventStream = "proprioception_events"
	EventSource = "/senses/proprioception"

	TypeCurrentState        = "propriorecog.current-state"
	TypeRecognitionComplete = "propriorecog.recognition-complete"
	TypeSessionClosed       = "propriorecog.session-closed"
)

// Defaults of the knobs (CONTRACT §4).
const (
	DefaultPort        = 8080
	DefaultMaxSessions = 64
	DefaultIdleTimeout = 2 * time.Minute
	DefaultInURL       = "http://proprioception:8080"

	maxPack     = 1 << 20
	publishWait = 5 * time.Second
)

// Publisher puts events on the stream; events.Redis is one.
type Publisher interface {
	Publish(ctx context.Context, e events.Event) error
}

// Service keeps the sessions open: one to a body.
type Service struct {
	Pub         Publisher
	InURL       string
	MaxSessions int
	IdleTimeout time.Duration

	mu       sync.Mutex
	sessions map[string]*session // closed ones too: closing twice is no error
	active   int
}

type session struct {
	id, traceparent string
	idle            time.Duration // 0: never
	timer           *time.Timer

	mu     sync.Mutex // its packs one at a time, its events in their order
	closed bool
	body   Body // how its body is, as told last
}

// Open makes a session; idle nil is the deployment's timeout, 0 never.
func (s *Service) Open(idle *time.Duration, traceparent string) (id, in string, err error) {
	d := s.IdleTimeout
	if idle != nil {
		d = *idle
	}
	if d < 0 {
		return "", "", errors.New("bad_argument: idle_timeout_ms is 0 or more")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active >= s.MaxSessions {
		return "", "", fmt.Errorf("capacity: %d sessions are open", s.MaxSessions)
	}
	if s.sessions == nil {
		s.sessions = map[string]*session{}
	}
	se := &session{id: newID("proprio"), traceparent: traceparent, idle: d}
	if d > 0 {
		se.timer = time.AfterFunc(d, func() { _ = s.close(se.id, "idle") })
	}
	s.sessions[se.id] = se
	s.active++
	log.Printf("proprioception: %s open, idle timeout %s", se.id, d)
	return se.id, strings.TrimRight(s.InURL, "/") + "/in/" + se.id, nil
}

// Close ends a session by its owner's word.
func (s *Service) Close(id string) error { return s.close(id, "closed") }

func (s *Service) close(id, reason string) error {
	s.mu.Lock()
	se := s.sessions[id]
	s.mu.Unlock()
	if se == nil {
		return fmt.Errorf("unknown_session: %q", id)
	}
	if se.timer != nil {
		se.timer.Stop()
	}
	se.mu.Lock()
	defer se.mu.Unlock()
	if se.closed {
		return nil
	}
	se.closed = true
	s.mu.Lock()
	s.active--
	s.mu.Unlock()
	if err := s.emit(se, TypeSessionClosed, map[string]any{"reason": reason}); err != nil {
		log.Printf("proprioception: %s: its end not told: %v", id, err)
	}
	log.Printf("proprioception: %s closed: %s", id, reason)
	return nil
}

// Open sessions, for health.
func (s *Service) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

func newID(kind string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return kind + "_" + hex.EncodeToString(b[:])
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func (s *Service) emit(se *session, typ string, data map[string]any) error {
	ctx, cancel := context.WithTimeout(context.Background(), publishWait)
	defer cancel()
	data["session_id"] = se.id
	return s.Pub.Publish(ctx, events.Event{Type: typ, Subject: se.id, Data: data, Traceparent: se.traceparent})
}

// tell says a pack: what is so now first, so whoever is moved to think by
// what was done finds it said already.
func (s *Service) tell(se *session, p Pack) error {
	if p.Told || p.Doing != nil {
		now := se.body.Now(p)
		if err := s.emit(se, TypeCurrentState, map[string]any{
			"text": now.State(), "language": "en", "is_state": true, "started_at": stamp(p.At)}); err != nil {
			return err
		}
		se.body = now
	}
	for _, f := range p.Felt {
		if err := s.emit(se, TypeRecognitionComplete, map[string]any{
			"request_id": newID("felt"), "completion_cause": "success", "input_type": f.InputType, "source": f.Source,
			"text": f.Text, "language": f.Language, "started_at": stamp(f.At), "ended_at": stamp(f.At)}); err != nil {
			return err
		}
	}
	return nil
}

// InputHandler serves proprioception_in (CONTRACT §2): POST /in/{session_id}.
// Answered 202 once it is on the stream.
func (s *Service) InputHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived := time.Now() // what the pack's relative times are of
		s.mu.Lock()
		se := s.sessions[r.PathValue("session_id")]
		s.mu.Unlock()
		if se == nil {
			answer(w, http.StatusNotFound, "unknown_session: no such session")
			return
		}
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != senml.ContentType && mt != "application/json" {
			answer(w, http.StatusUnsupportedMediaType, "bad_input: send "+senml.ContentType)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPack))
		if err != nil {
			answer(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("bad_input: a pack is at most %d bytes", maxPack))
			return
		}
		p, err := ReadPack(raw, arrived)
		if err != nil {
			answer(w, http.StatusBadRequest, "bad_input: "+err.Error())
			return
		}
		se.mu.Lock()
		defer se.mu.Unlock()
		if se.closed {
			answer(w, http.StatusGone, "closed: the session is closed")
			return
		}
		if se.timer != nil {
			se.timer.Reset(se.idle)
		}
		if err := s.tell(se, p); err != nil {
			log.Printf("proprioception: %s: not told: %v", se.id, err)
			answer(w, http.StatusServiceUnavailable, "not_told: the stream did not take it, send it again")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = fmt.Fprintf(w, `{"accepted":%d}`, p.Records)
	})
}

func answer(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = fmt.Fprintf(w, "{\"error\":%q}", msg)
}
