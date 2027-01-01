// Package consolidation is what sleep does to memory: the journal of what somebody lived is
// gone through while nobody plays them, and becomes what they know. CONTRACT.md says how.
package consolidation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Config is the unit's.
type Config struct {
	ThreadsURL, MemoryURL string
	Door                  Door
	Budget                Budget // the most of one run, and what it has when it names none
	Timeout               time.Duration
	Answer                int           // tokens one answer may have, the thoughts before it among them; 16000 when 0
	Patience              time.Duration // the longest one question waits for the model's quota
	Senses                []string
	MaxRuns               int
	Version               string
	Pause                 time.Duration // the first wait before something is tried again; 2s when 0
}

// Service carries the runs: one an owner.
type Service struct {
	cfg  Config
	http *http.Client
	ctx  context.Context
	stop context.CancelFunc

	mu   sync.Mutex
	runs map[string]*run
}

// New makes it.
func New(cfg Config) *Service {
	if cfg.Pause == 0 {
		cfg.Pause = 2 * time.Second
	}
	if cfg.Answer == 0 {
		cfg.Answer = 16000
	}
	ctx, stop := context.WithCancel(context.Background())
	return &Service{cfg: cfg, http: &http.Client{}, ctx: ctx, stop: stop, runs: map[string]*run{}}
}

// Close stops every run where it stands and waits for them.
func (s *Service) Close() {
	s.stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.runs {
		<-r.done
	}
}

// The least a run may be given, so that it gets somewhere: one subject takes two questions.
const (
	leastCalls  = 2
	leastTokens = 30000
)

var senseName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

type refusal struct {
	code int
	text string
}

func (r *refusal) Error() string { return r.text }

func refuse(code int, format string, a ...any) error {
	return &refusal{code, fmt.Sprintf(format, a...)}
}

// Start begins a run, or refuses. One that goes for the owner already is answered with a 409.
func (s *Service) Start(ctx context.Context, owner string, q Request) (State, error) {
	id, err := uuid.Parse(owner)
	if err != nil || id == uuid.Nil {
		return State{}, refuse(400, "bad_argument: owner is no uuid")
	}
	owner = id.String()
	if id, err = uuid.Parse(q.Thread); err != nil {
		return State{}, refuse(400, "bad_argument: thread is no uuid")
	}
	q.Thread = id.String()
	if q.Name = strings.TrimSpace(q.Name); q.Name == "" || len([]rune(q.Name)) > 200 {
		return State{}, refuse(400, "bad_argument: name, 1 to 200 characters, is required")
	}
	if q.Subject == "" {
		q.Subject = owner
	}
	if len([]rune(q.Language)) > 50 {
		return State{}, refuse(400, "bad_argument: language is over 50 characters")
	}
	if len([]rune(q.Voice)) > 200 {
		return State{}, refuse(400, "bad_argument: voice is over 200 characters")
	}
	for c := range q.Senders {
		if !senseName.MatchString(c) {
			return State{}, refuse(400, "bad_argument: senders: %q is no channel", c)
		}
	}
	door := s.cfg.Door
	if q.Model != nil {
		door = *q.Model
	}
	if u, err := url.Parse(door.URL); err != nil || u.Host == "" || door.Model == "" {
		return State{}, refuse(400, "bad_argument: no model: url and model are needed, in the call or in the config")
	}
	if b := q.Budget; b.Calls != 0 && b.Calls < leastCalls || b.Tokens != 0 && b.Tokens < leastTokens {
		return State{}, refuse(400, "bad_argument: budget: calls of %d or more, tokens of %d or more", leastCalls, leastTokens)
	}
	most := s.cfg.Budget
	if q.Budget.Calls > 0 {
		most.Calls = min(most.Calls, q.Budget.Calls)
	}
	if q.Budget.Tokens > 0 {
		most.Tokens = min(most.Tokens, q.Budget.Tokens)
	}

	r := &run{
		req:     q,
		journal: journal{neighbour{"threads", s.cfg.ThreadsURL, s.http, s.cfg.Pause}},
		memory:  memory{neighbour{"memory", s.cfg.MemoryURL, s.http, s.cfg.Pause}, owner},
		mind:    newMind(door, s.http, s.cfg.Timeout, s.cfg.Pause, s.cfg.Patience),
		reader:  newReader(strings.ToLower(q.Subject), q.Is, q.Senders),
		senses:  s.cfg.Senses,
		ref:     "urn:threads:thread:" + q.Thread,
		done:    make(chan struct{}),
		state: State{Owner: owner, Thread: q.Thread, State: "going", Model: door.Model, Budget: most,
			PassedOver: []PassedOver{}, StartedAt: time.Now().UTC()},
	}
	r.mind.most, r.mind.longest = most, s.cfg.Answer
	r.mind.spend = func(calls, tokens, thought int) {
		r.note(func(st *State) { st.Spent.Calls += calls; st.Spent.Tokens += tokens; st.Reasoning += thought })
	}
	r.mind.waited = func(d time.Duration) {
		r.note(func(st *State) { st.Waited += int(d.Round(time.Second) / time.Second) })
	}
	r.mind.failed = func(count func(*Unreadable)) { r.note(func(st *State) { count(&st.Unreadable) }) }
	r.mind.salvaged = func() { r.note(func(st *State) { st.Salvaged++ }) }
	r.mind.spent = func() Budget { return r.snapshot().Spent }

	if _, err := r.journal.call(ctx, http.MethodGet, "/threads/"+q.Thread, nil, nil); err != nil {
		if isStatus(err, http.StatusNotFound) {
			return State{}, refuse(404, "unknown_thread: %s", q.Thread)
		}
		return State{}, refuse(503, "unavailable: %v", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return State{}, refuse(503, "unavailable: stopping")
	}
	going := 0
	for o, other := range s.runs {
		if st := other.snapshot(); st.State == "going" {
			if o == owner {
				return st, refuse(409, "going")
			}
			going++
		}
	}
	if going >= s.cfg.MaxRuns {
		return State{}, refuse(503, "capacity: %d runs go", going)
	}
	runCtx, cancel := context.WithCancel(s.ctx)
	r.cancel = cancel
	s.runs[owner] = r
	go func() {
		r.start(runCtx)
		st := r.snapshot()
		slog.Info("run", "owner", st.Owner, "state", st.State, "reason", st.Reason, "error", st.Error,
			"from", st.From, "through", st.Through, "to", st.To, "model", st.Model, "spent", st.Spent, "reasoning", st.Reasoning, "waited_seconds", st.Waited,
			"made", st.Made, "changed", st.Changed, "unchanged", st.Unchanged, "lines", st.Lines, "passed_over", len(st.PassedOver), "unreadable", st.Unreadable, "salvaged", st.Salvaged)
	}()
	return r.snapshot(), nil
}

func (s *Service) of(owner string) *run {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runs[strings.ToLower(owner)]
}

// Wait waits for the owner's run to end and tells how it did.
func (s *Service) Wait(owner string) (State, bool) {
	r := s.of(owner)
	if r == nil {
		return State{}, false
	}
	<-r.done
	return r.snapshot(), true
}

// Handler is the unit's HTTP.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /owners/{owner}/run", func(w http.ResponseWriter, req *http.Request) {
		var q Request
		dec := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&q); err != nil {
			http.Error(w, "bad_argument: "+err.Error(), http.StatusBadRequest)
			return
		}
		if _, err := dec.Token(); err != io.EOF {
			http.Error(w, "bad_argument: more than one JSON value", http.StatusBadRequest)
			return
		}
		st, err := s.Start(req.Context(), req.PathValue("owner"), q)
		var no *refusal
		switch {
		case errors.As(err, &no) && no.code == http.StatusConflict:
			respond(w, no.code, st)
		case errors.As(err, &no):
			http.Error(w, no.text, no.code)
		default:
			respond(w, http.StatusAccepted, st)
		}
	})
	mux.HandleFunc("GET /owners/{owner}/run", func(w http.ResponseWriter, req *http.Request) {
		if r := s.of(req.PathValue("owner")); r != nil {
			respond(w, http.StatusOK, r.snapshot())
			return
		}
		http.Error(w, "not_found: no run of this owner since the start", http.StatusNotFound)
	})
	mux.HandleFunc("DELETE /owners/{owner}/run", func(w http.ResponseWriter, req *http.Request) {
		r := s.of(req.PathValue("owner"))
		if r == nil {
			http.Error(w, "not_found: no run of this owner since the start", http.StatusNotFound)
			return
		}
		r.cancel()
		<-r.done
		respond(w, http.StatusOK, r.snapshot())
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		going := 0
		for _, r := range s.runs {
			if r.snapshot().State == "going" {
				going++
			}
		}
		s.mu.Unlock()
		respond(w, http.StatusOK, map[string]any{"status": "ok", "version": s.cfg.Version, "going": going})
	})
	return mux
}

func respond(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// Check is what the config is refused for.
func (c Config) Check() error {
	for _, s := range c.Senses {
		if !senseName.MatchString(s) {
			return fmt.Errorf("CONSOLIDATION_SENSES: %q is no sense", s)
		}
	}
	if c.Answer != 0 && c.Answer < leastKept {
		return fmt.Errorf("CONSOLIDATION_ANSWER: %d at least", leastKept)
	}
	if c.Budget.Tokens < leastTokens || c.Budget.Calls < leastCalls {
		return fmt.Errorf("CONSOLIDATION_CALLS: %d at least; CONSOLIDATION_TOKENS: %d", leastCalls, leastTokens)
	}
	return nil
}
