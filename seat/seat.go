// Package seat is the policy seat (CONTRACT.md): a person, or Claude, behind
// an OpenAI chat completions door. A request to the door is a turn, held
// until whoever sits in the seat its model names answers it, or its caller
// gives up; the answer goes back as a model's would.
package seat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

// Version is stamped at build time (-ldflags "-X github.com/jurasikasan/units/seat.Version=…").
var Version = "dev"

// Defaults of the knobs (unit.yaml config, CONTRACT §4).
const (
	DefaultPort = 8080
	DefaultHold = 10 * time.Minute
)

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// CheckName: a seat is named by the request's model, kept to lower-case
// letters, digits, '_' and '-'.
func CheckName(name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("%q: a seat's name is lower-case letters, digits, '_' and '-', at most 63", name)
	}
	return nil
}

// Turn is one request held for the seat: exactly what the caller sent.
type Turn struct {
	ID   string    `json:"id"`
	Seat string    `json:"seat"`
	At   time.Time `json:"at"`
	// Replaces is the held turn this one took the place of (CONTRACT §1.1);
	// empty: none.
	Replaces string          `json:"replaces,omitempty"`
	Request  json.RawMessage `json:"request"`

	// ended is closed when it ends, under the seats' lock; how says how.
	ended    chan struct{}
	how      ending
	standing string // its standing turn's key; empty: it stands alone
}

// ending is what a turn's caller is told: the answer, or why there is none.
type ending struct {
	answer Answer
	err    error
}

// Realtime is a request's own word that it is a standing turn's: of the
// requests with one ID at a seat only the one with the highest N is held, and
// it takes the place of the one before it (CONTRACT §1.1).
type Realtime struct {
	ID string `json:"id"`
	N  int64  `json:"n"`
}

// standing is a standing turn as the seat keeps it: its last N, and the turn
// held now, nil between an answer and the next request.
type standing struct {
	n    int64
	held *Turn
}

// ToolCall is the one tool call an answer may make; Arguments a JSON object.
type ToolCall struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// Answer is what whoever sits in the seat says to a turn: words, and at most
// one tool call.
type Answer struct {
	Text     string    `json:"text,omitempty"`
	ToolCall *ToolCall `json:"tool_call,omitempty"`
}

// Event is what a seat's watcher is told: a turn came, or one is gone
// (answered, replaced, withdrawn by its caller, or held too long).
type Event struct {
	Kind   string `json:"-"` // turn | gone
	Turn   *Turn  `json:"turn,omitempty"`
	ID     string `json:"id,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// The ways an answer is refused.
var (
	ErrUnknown  = errors.New("unknown_turn")
	ErrAnswered = errors.New("answered")
	ErrBad      = errors.New("bad_answer")
	ErrReplaced = errors.New("replaced")
)

// ReplacedError refuses an answer to a turn that was replaced: nothing was
// done with it. Turn is the one held in its place now, empty when none is.
type ReplacedError struct{ ID, Turn string }

func (e *ReplacedError) Error() string {
	if e.Turn == "" {
		return fmt.Sprintf("%v: turn %s was replaced; nothing was done: answer the next one", ErrReplaced, e.ID)
	}
	return fmt.Sprintf("%v: turn %s was replaced; nothing was done: answer %s", ErrReplaced, e.ID, e.Turn)
}

func (e *ReplacedError) Unwrap() error { return ErrReplaced }

// Counts are what GET /health reports.
type Counts struct {
	Held, Answered, Replaced, Withdrawn, Expired, Refused atomic.Int64
}

// Snapshot is the counts as JSON.
func (c *Counts) Snapshot() map[string]int64 {
	return map[string]int64{"held": c.Held.Load(), "answered": c.Answered.Load(), "replaced": c.Replaced.Load(), "withdrawn": c.Withdrawn.Load(),
		"expired": c.Expired.Load(), "refused": c.Refused.Load()}
}

// Seats hold the turns of every seat. Nothing is kept across a restart: a
// turn lives as long as its caller waits.
type Seats struct {
	// Hold is the longest a turn is held, its caller waiting or not.
	Hold   time.Duration
	Counts Counts
	// Log, when set, tells each turn held and how it ended.
	Log *slog.Logger

	mu       sync.Mutex
	pending  map[string]*Turn  // id → turn
	order    []string          // ids, oldest first
	answered lately[bool]      // ids answered: a second answer is refused
	replaced lately[string]    // ids replaced → their standing turn's key
	standing lately[*standing] // seat and Realtime.ID → what stands there
	watchers map[string]map[chan Event]struct{}
}

// lately is a map that forgets its oldest keys past latelyKept.
type lately[V any] struct {
	of   map[string]V
	keys []string
}

const latelyKept = 1024

func (l *lately[V]) put(key string, v V) {
	if l.of == nil {
		l.of = map[string]V{}
	}
	if _, ok := l.of[key]; ok {
		i := slices.Index(l.keys, key)
		l.keys = slices.Delete(l.keys, i, i+1)
	}
	l.keys = append(l.keys, key)
	l.of[key] = v
	if len(l.keys) > latelyKept {
		delete(l.of, l.keys[0])
		l.keys = l.keys[1:]
	}
}

// New makes an empty set of seats.
func New(hold time.Duration) *Seats {
	if hold <= 0 {
		hold = DefaultHold
	}
	return &Seats{Hold: hold, pending: map[string]*Turn{}, watchers: map[string]map[chan Event]struct{}{}}
}

func (s *Seats) tell(seat string, e Event) {
	for ch := range s.watchers[seat] {
		select {
		case ch <- e:
		default:
			// A watcher that does not read is not waited for, and not left
			// with a gap it cannot see: let go, it comes again and is told
			// what is held.
			s.unwatch(seat, ch)
			close(ch)
		}
	}
}

// Ask holds a request as a turn of seat until it is answered (the answer),
// replaced by a later one of its standing turn (rt, nil for a turn that
// stands alone), ctx ends (the caller gave up) or Hold passes.
func (s *Seats) Ask(ctx context.Context, seat string, request json.RawMessage, rt *Realtime) (Answer, *Turn, error) {
	t := &Turn{ID: "turn-" + uuid.NewString(), Seat: seat, At: time.Now().UTC(), Request: request, ended: make(chan struct{})}
	if !s.hold(t, rt) {
		s.Counts.Replaced.Add(1)
		return Answer{}, t, &ReplacedError{ID: t.ID}
	}
	s.Counts.Held.Add(1)
	s.log("turn: held", "seat", seat, "turn", t.ID, "replaces", t.Replaces)

	timer := time.NewTimer(s.Hold)
	defer timer.Stop()
	select {
	case <-t.ended:
	case <-ctx.Done():
		s.end(t, "withdrawn", ending{err: ctx.Err()})
	case <-timer.C:
		s.end(t, "expired", ending{err: fmt.Errorf("held %s with no answer", s.Hold)})
	}
	// Whatever woke it, how it ended was said once, under the lock: an answer
	// taken a moment before the time ran out is still the answer.
	e := t.how
	switch {
	case e.err == nil:
		s.log("turn: answered", "seat", seat, "turn", t.ID, "text", e.answer.Text, "tool_call", e.answer.ToolCall)
	case errors.Is(e.err, ErrReplaced):
		s.Counts.Replaced.Add(1)
		s.log("turn: replaced", "seat", seat, "turn", t.ID)
	case ctx.Err() != nil:
		s.Counts.Withdrawn.Add(1)
		s.log("turn: withdrawn by its caller", "seat", seat, "turn", t.ID)
	default:
		s.Counts.Expired.Add(1)
		s.log("turn: held too long, let go", "seat", seat, "turn", t.ID)
	}
	return e.answer, t, e.err
}

// hold takes t in, in the place of the turn its standing turn has held;
// false: a later request of the same standing turn came before it.
func (s *Seats) hold(t *Turn, rt *Realtime) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	var old *Turn
	if rt != nil {
		t.standing = t.Seat + "\x00" + rt.ID
		st := s.standing.of[t.standing]
		if st == nil {
			st = &standing{}
		}
		s.standing.put(t.standing, st) // the latest used is the last forgotten
		if rt.N <= st.n {
			return false
		}
		old = st.held
		st.n, st.held = rt.N, t
	}
	if old != nil {
		t.Replaces = old.ID
	}
	s.pending[t.ID] = t
	s.order = append(s.order, t.ID)
	// The new one first, so that whoever watches is never without a turn.
	s.tell(t.Seat, Event{Kind: "turn", Turn: t})
	if old != nil {
		s.replaced.put(old.ID, old.standing)
		s.letGo(old, "replaced", ending{err: &ReplacedError{ID: old.ID, Turn: t.ID}})
	}
	return true
}

// end ends t, unless it has ended already.
func (s *Seats) end(t *Turn, reason string, e ending) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending[t.ID] != nil {
		s.letGo(t, reason, e)
	}
}

// letGo ends a turn that is held; the lock is held.
func (s *Seats) letGo(t *Turn, reason string, e ending) {
	delete(s.pending, t.ID)
	for i, id := range s.order {
		if id == t.ID {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	if st := s.standing.of[t.standing]; st != nil && st.held == t {
		st.held = nil
	}
	s.tell(t.Seat, Event{Kind: "gone", ID: t.ID, Reason: reason})
	t.how = e
	close(t.ended)
}

// Answer gives a turn of seat its answer. The first answer wins; a second is
// ErrAnswered, a turn replaced ErrReplaced (a ReplacedError: nothing was done
// with the answer), a turn not held ErrUnknown, an answer the request does not
// allow ErrBad.
func (s *Seats) Answer(seat, id string, a Answer) error {
	if err := s.answer(seat, id, a); err != nil {
		s.Counts.Refused.Add(1)
		return err
	}
	s.Counts.Answered.Add(1)
	return nil
}

func (s *Seats) answer(seat, id string, a Answer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.pending[id]
	if t == nil || t.Seat != seat {
		if key, ok := s.replaced.of[id]; ok && strings.HasPrefix(key, seat+"\x00") {
			e := &ReplacedError{ID: id}
			if st := s.standing.of[key]; st != nil && st.held != nil {
				e.Turn = st.held.ID
			}
			return e
		}
		if t == nil && s.answered.of[id] {
			return fmt.Errorf("%w: turn %s was answered already", ErrAnswered, id)
		}
		return fmt.Errorf("%w: no turn %s held in seat %s", ErrUnknown, id, seat)
	}
	if err := Check(t.Request, &a); err != nil {
		return err
	}
	s.answered.put(id, true)
	s.letGo(t, "answered", ending{answer: a})
	return nil
}

// Pending are the turns held for seat, oldest first.
func (s *Seats) Pending(seat string) []*Turn {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Turn
	for _, id := range s.order {
		if t := s.pending[id]; t.Seat == seat {
			out = append(out, t)
		}
	}
	return out
}

// Watch tells what happens in seat from now on, first every turn held now;
// stop ends it. A watcher that does not keep up is let go: the channel is
// closed, to be watched anew.
func (s *Seats) Watch(seat string) (<-chan Event, func()) {
	ch := make(chan Event, 64)
	s.mu.Lock()
	if s.watchers[seat] == nil {
		s.watchers[seat] = map[chan Event]struct{}{}
	}
	s.watchers[seat][ch] = struct{}{}
	for _, id := range s.order {
		if t := s.pending[id]; t.Seat == seat {
			select {
			case ch <- Event{Kind: "turn", Turn: t}:
			default:
			}
		}
	}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.unwatch(seat, ch)
	}
}

// unwatch takes a watcher out; the lock is held.
func (s *Seats) unwatch(seat string, ch chan Event) {
	delete(s.watchers[seat], ch)
	if len(s.watchers[seat]) == 0 {
		delete(s.watchers, seat)
	}
}

// Next is the oldest turn held for seat, waiting for one until ctx ends (nil).
func (s *Seats) Next(ctx context.Context, seat string) *Turn {
	for {
		ch, stop := s.Watch(seat)
		for open := true; open; {
			if p := s.Pending(seat); len(p) > 0 {
				stop()
				return p[0]
			}
			select {
			case <-ctx.Done():
				stop()
				return nil
			case _, open = <-ch:
			}
		}
	}
}

// request is what the seat reads of a chat request to check an answer.
type request struct {
	Model      string          `json:"model"`
	Stream     bool            `json:"stream"`
	Realtime   *Realtime       `json:"realtime"`
	ToolChoice json.RawMessage `json:"tool_choice"`
	Tools      []struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	} `json:"tools"`
}

func (r request) required() bool {
	var s string
	return json.Unmarshal(r.ToolChoice, &s) == nil && s == "required"
}

// Check holds an answer to its request: a tool call names a tool offered,
// with a JSON object of arguments; a request that requires a tool call gets
// one; an answer says something.
func Check(raw json.RawMessage, a *Answer) error {
	var r request
	_ = json.Unmarshal(raw, &r)
	a.Text = strings.TrimSpace(a.Text)
	if a.ToolCall == nil {
		if r.required() {
			return fmt.Errorf("%w: the request requires a tool call (tool_choice: required)", ErrBad)
		}
		if a.Text == "" {
			return fmt.Errorf("%w: an answer says something, or calls a tool", ErrBad)
		}
		return nil
	}
	offered := false
	for _, t := range r.Tools {
		if t.Function.Name == a.ToolCall.Name {
			offered = true
		}
	}
	if !offered {
		return fmt.Errorf("%w: %q is no tool the request offers", ErrBad, a.ToolCall.Name)
	}
	args := strings.TrimSpace(string(a.ToolCall.Arguments))
	if args == "" || args == "null" {
		args = "{}"
	}
	var obj map[string]any
	if json.Unmarshal([]byte(args), &obj) != nil || obj == nil {
		return fmt.Errorf("%w: arguments are not a JSON object", ErrBad)
	}
	a.ToolCall.Arguments = json.RawMessage(args)
	return nil
}

// Completion is an answer as OpenAI's chat completion: the message a model
// would have sent.
func Completion(t *Turn, a Answer) map[string]any {
	msg := map[string]any{"role": "assistant", "content": a.Text}
	finish := "stop"
	if a.ToolCall != nil {
		finish = "tool_calls"
		msg["tool_calls"] = []any{map[string]any{"id": "call_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:24],
			"type": "function", "function": map[string]any{"name": a.ToolCall.Name, "arguments": string(a.ToolCall.Arguments)}}}
	}
	return map[string]any{"id": t.ID, "object": "chat.completion", "created": time.Now().Unix(), "model": t.Seat,
		"choices": []any{map[string]any{"index": 0, "finish_reason": finish, "message": msg}}}
}

func (s *Seats) log(msg string, args ...any) {
	if s.Log != nil {
		s.Log.Info(msg, args...)
	}
}
