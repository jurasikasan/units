package hearing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/jurasikasan/units/senses/hearing/internal/senml"
)

// MaxPack is the largest pack hearing_in takes: words, not sound.
const MaxPack = 1 << 20

// KindSpeech is the one record hearing_in takes: words already heard.
const KindSpeech = "speech"

var errClosed = errors.New("closed")

// heard is one record of a pack: words said by sender at a time.
type heard struct {
	sender string
	words  string
	at     time.Time
	state  bool   // the sender tells what is there, not what happened
	visit  string // the mark of the visit it is told on, passed on as it came
}

// HearingIn is the URL a session's hearing_in is at: {HEARING_IN_URL}/in/{session_id}.
func (s *Service) HearingIn(sessionID string) string {
	return strings.TrimRight(s.cfg.InURL, "/") + "/in/" + sessionID
}

// InputHandler serves hearing_in (CONTRACT §4.2): POST /in/{session_id} with
// a SenML pack of words already heard. The whole pack is checked before any
// of it is taken; each record then becomes a start-of-input and its
// recognition-complete on hearing_events, in the pack's order, and the
// request is answered 202.
func (s *Service) InputHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Relative SenML times are relative to the pack's arrival (RFC 8428
		// §4.5.3): read the clock once, now.
		arrived := time.Now()
		s.mu.Lock()
		se := s.sessions[r.PathValue("session_id")]
		s.mu.Unlock()
		if se == nil {
			answer(w, http.StatusNotFound, "unknown_session: no such session")
			return
		}
		mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mt != senml.ContentType && mt != "application/json" {
			answer(w, http.StatusUnsupportedMediaType, "bad_input: send "+senml.ContentType)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxPack))
		if err != nil {
			answer(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("bad_input: a pack is at most %d bytes", MaxPack))
			return
		}
		items, err := heardOf(body, arrived)
		if err != nil {
			answer(w, http.StatusBadRequest, "bad_input: "+err.Error())
			return
		}
		if err := se.takeHeard(r.Context(), items); errors.Is(err, errClosed) {
			answer(w, http.StatusGone, "closed: the session is closed")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = fmt.Fprintf(w, `{"accepted":%d}`, len(items))
	})
}

// heardOf reads a pack into what was heard. A record is known by the last
// segment of its name; the only one is speech, its words in vs, its sender
// the name before that segment.
func heardOf(body []byte, arrived time.Time) ([]heard, error) {
	recs, err := senml.Parse(body, arrived)
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, fmt.Errorf("an empty pack")
	}
	out := make([]heard, 0, len(recs))
	for i, rec := range recs {
		if rec.Kind() != KindSpeech {
			return nil, fmt.Errorf("record %d: %q is not speech", i, rec.Name)
		}
		if !rec.HasString || strings.TrimSpace(rec.String) == "" {
			return nil, fmt.Errorf("record %d (%s): no words in vs", i, rec.Name)
		}
		if rec.Sender() == "" {
			return nil, fmt.Errorf("record %d (%s): no sender: name it in bn (urn:dev:line7:)", i, rec.Name)
		}
		out = append(out, heard{sender: rec.Sender(), words: rec.String, at: rec.Time, state: rec.IsState, visit: rec.Visit})
	}
	return out, nil
}

// takeHeard reports a checked pack: for each record a start-of-input and its
// recognition-complete, together, as a short burst's are (§3, Short). A pack
// is reported whole and in order; packs of one session do not interleave. A
// closing session takes nothing: its session-closed waits for a pack that
// got in before the close, and is its last event either way.
func (se *session) takeHeard(ctx context.Context, items []heard) error {
	se.closeMu.Lock()
	if se.closing {
		se.closeMu.Unlock()
		return errClosed
	}
	// Added before closing can be set, so the worker's Wait sees it.
	se.emitters.Add(1)
	se.closeMu.Unlock()
	defer se.emitters.Done()
	se.lastPack.Store(time.Now().UnixNano())

	// The events outlive the request, as the session outlives open.
	ctx = context.WithoutCancel(ctx)
	se.inMu.Lock()
	defer se.inMu.Unlock()
	for _, it := range items {
		id := newID("utt")
		emit := func(typ string, data map[string]any) {
			data["session_id"] = se.id
			data["request_id"] = id
			data["source"] = it.sender
			data["input_type"] = "speech"
			data["started_at"] = stamp(it.at)
			se.cfg.Sink.Emit(ctx, Event{Type: typ, Subject: se.id, Data: data, Traceparent: se.traceparent})
		}
		emit(TypeStartOfInput, map[string]any{})
		heard := map[string]any{
			"completion_cause": CauseSuccess,
			"text":             it.words,
			"language":         se.speechLanguage(),
			"ended_at":         stamp(it.at),
		}
		if it.state {
			heard["is_state"] = true
		}
		if it.visit != "" {
			heard["visit"] = it.visit
		}
		emit(TypeRecognitionComplete, heard)
	}
	return nil
}

func answer(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
