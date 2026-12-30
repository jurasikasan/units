package hearing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jurasikasan/units/senses/hearing/internal/senml"
)

// MaxPack is the largest pack hearing_in takes: words, not sound.
const MaxPack = 1 << 20

// The records hearing_in takes: words already heard, and that a sender began
// to speak, its words to follow.
const (
	KindSpeech = "speech"
	KindStart  = "start-of-input"
)

var errClosed = errors.New("closed")

// heard is one record of a pack: words said by sender at a time, or, with
// began, that it began to speak then.
type heard struct {
	sender string
	began  bool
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
// of it is taken; each record is then reported on hearing_events, in the
// pack's order, and the request is answered 202.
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
		if err := se.takeHeard(r.Context(), items, arrived); errors.Is(err, errClosed) {
			answer(w, http.StatusGone, "closed: the session is closed")
			return
		} else if err != nil {
			answer(w, http.StatusBadRequest, "bad_input: "+err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = fmt.Fprintf(w, `{"accepted":%d}`, len(items))
	})
}

// heardOf reads a pack into what was heard. A record is known by the last
// segment of its name, its sender is the name before that segment. Blank
// words are kept: whether they end anything is the session's to know.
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
		kind := rec.Kind()
		switch {
		case kind != KindSpeech && kind != KindStart:
			return nil, fmt.Errorf("record %d: %q is neither %s nor %s", i, rec.Name, KindSpeech, KindStart)
		case !rec.HasString:
			return nil, fmt.Errorf("record %d (%s): no vs", i, rec.Name)
		case kind == KindStart && rec.String != "speech":
			return nil, fmt.Errorf("record %d (%s): vs is what began, speech, not %q", i, rec.Name, rec.String)
		case rec.Sender() == "":
			return nil, fmt.Errorf("record %d (%s): no sender: name it in bn (urn:dev:line7:)", i, rec.Name)
		}
		out = append(out, heard{sender: rec.Sender(), began: kind == KindStart, words: rec.String, at: rec.Time, state: rec.IsState, visit: rec.Visit})
	}
	return out, nil
}

// begun is an input a sender said it began on hearing_in, its words not here
// yet.
type begun struct {
	id       string
	language string    // the session's when it began, as an utterance's in sound
	at       time.Time // started_at
	came     time.Time // when the record came, by hearing's clock
}

// checkBlank refuses blank words that end nothing: only a sender that began,
// and was cut before a word, has none to give. se.inMu is held.
func (se *session) checkBlank(items []heard) error {
	open := map[string]bool{}
	for sender := range se.begun {
		open[sender] = true
	}
	for i, it := range items {
		switch {
		case it.began:
			open[it.sender] = true
		case strings.TrimSpace(it.words) == "" && (it.state || !open[it.sender]):
			return fmt.Errorf("record %d (%s%s): no words in vs, and nothing of its sender's to end", i, it.sender, KindSpeech)
		case !it.state:
			delete(open, it.sender)
		}
	}
	return nil
}

// takeHeard reports a checked pack. A sender that began is a start-of-input;
// its next words are that input's recognition-complete. Words of one that
// did not say it began are both together, as a short burst's are (§3, Short);
// so is a state told by one that did: a state is not what it is saying. A
// pack is reported whole and in order; packs of one session do not
// interleave. A closing session takes nothing: its session-closed waits for a
// pack that got in before the close, and is its last event either way.
func (se *session) takeHeard(ctx context.Context, items []heard, arrived time.Time) error {
	se.closeMu.Lock()
	if se.closing {
		se.closeMu.Unlock()
		return errClosed
	}
	// Added before closing can be set, so the worker's Wait sees it.
	se.emitters.Add(1)
	se.closeMu.Unlock()
	defer se.emitters.Done()

	// The events outlive the request, as the session outlives open.
	ctx = context.WithoutCancel(ctx)
	se.inMu.Lock()
	defer se.inMu.Unlock()
	if err := se.checkBlank(items); err != nil {
		return err
	}
	se.lastPack.Store(time.Now().UnixNano())
	for _, it := range items {
		if it.began {
			// Its last one's end never came: one sender says one thing at a time.
			se.endBegun(ctx, it.sender, it.at)
			b := se.begin(ctx, it.sender, it.at)
			b.came = arrived
			se.begun[it.sender] = b
			continue
		}
		b, open := se.begun[it.sender]
		if open && !it.state {
			delete(se.begun, it.sender)
		} else {
			b = se.begin(ctx, it.sender, it.at)
		}
		more := map[string]any{}
		if it.state {
			more["is_state"] = true
		}
		if it.visit != "" {
			more["visit"] = it.visit
		}
		se.complete(ctx, it.sender, b, it.words, it.at, more)
	}
	return nil
}

// begin reports that sender began to speak at a time. se.inMu is held.
func (se *session) begin(ctx context.Context, sender string, at time.Time) begun {
	b := begun{id: newID("utt"), language: se.speechLanguage(), at: at}
	se.emitWords(ctx, TypeStartOfInput, sender, b, map[string]any{})
	return b
}

// complete reports the words of an input that began, none of them no-match.
// An end told before its beginning (a sender's clock set back) is at it.
func (se *session) complete(ctx context.Context, sender string, b begun, words string, at time.Time, data map[string]any) {
	if at.Before(b.at) {
		at = b.at
	}
	data["completion_cause"], data["text"], data["language"] = CauseSuccess, words, b.language
	if strings.TrimSpace(words) == "" {
		data["completion_cause"], data["text"] = CauseNoMatch, ""
	}
	data["ended_at"] = stamp(at)
	se.emitWords(ctx, TypeRecognitionComplete, sender, b, data)
}

func (se *session) emitWords(ctx context.Context, typ, sender string, b begun, data map[string]any) {
	data["session_id"] = se.id
	data["request_id"] = b.id
	data["source"] = sender
	data["input_type"] = "speech"
	data["started_at"] = stamp(b.at)
	se.cfg.Sink.Emit(ctx, Event{Type: typ, Subject: se.id, Data: data, Traceparent: se.traceparent})
}

// endBegun ends what sender began and gave no words for, no-match; nothing
// when it began nothing. se.inMu is held.
func (se *session) endBegun(ctx context.Context, sender string, at time.Time) {
	b, open := se.begun[sender]
	if !open {
		return
	}
	delete(se.begun, sender)
	se.complete(ctx, sender, b, "", at, map[string]any{})
}

// endLost ends, no-match, every input whose words have not come within
// HEARING_WORDS_TIMEOUT of its beginning; all of them when the session is
// over.
func (se *session) endLost(ctx context.Context, over bool) {
	se.inMu.Lock()
	defer se.inMu.Unlock()
	now := time.Now()
	for _, sender := range slices.Sorted(maps.Keys(se.begun)) {
		if over || now.Sub(se.begun[sender].came) >= se.cfg.WordsTimeout {
			log.Printf("hearing: session %s source %s: began to speak and its words did not come; ended without them", se.id, sender)
			se.endBegun(ctx, sender, now)
		}
	}
}

func answer(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
