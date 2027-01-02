package brain

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/openai/openai-go/v3"
)

// streamed is a thought whose completion is streamed (UNIT-243, CONTRACT
// §2.3): it watches the chunks as they come and, when the answer's first
// tool call is speak_aloud, hands its text to the body while the model is
// still writing it — a phrase that grows, under one _meta.phrase id (body
// CONTRACT §2.3). The thought becomes an act at its first word handed on:
// before it, attention holds and withdraws it as ever; after it, the act is
// in flight, a barge-in at the body cuts it, and an interrupt cancels it.
type streamed struct {
	m *Mind
	// before is called with the act before its first word goes out.
	before      func(*Act)
	ctx         context.Context // the brain's: the act lives in it
	cancelModel context.CancelFunc
	offered     bool // the body offers speak_aloud
	ticked      time.Time

	firstToken time.Time
	first      int64 // the first tool call's index; -1 until one comes
	id, name   string
	args       strings.Builder
	scan       textScanner
	said       strings.Builder // text read from the call so far

	// withdrawn: the judge withdrew the thought before a word was handed on.
	withdrawn bool
	// started: the first word was handed on; act is the act from then on.
	started     bool
	firstSpoken time.Time
	act         *Act
	interrupt   context.CancelCauseFunc
	cancelAct   context.CancelFunc
	ictx        context.Context

	mu      sync.Mutex
	pending strings.Builder // text not yet handed to the body
	closed  bool            // the stream is over: the next call closes the phrase
	wake    chan struct{}
	fed     chan struct{} // closed when the feeder has the phrase's answer
	result  string
	isError bool
	cut     bool // the body said the phrase is over before the stream was
}

func (m *Mind) newStreamed(ctx context.Context, cancelModel context.CancelFunc, tools []openai.ChatCompletionToolUnionParam, ticked time.Time) *streamed {
	return &streamed{m: m, ctx: ctx, cancelModel: cancelModel, offered: m.Body != nil && offers(tools, Mouth), ticked: ticked,
		first: -1, wake: make(chan struct{}, 1), fed: make(chan struct{})}
}

// chunk takes one chunk of the stream.
func (s *streamed) chunk(ch openai.ChatCompletionChunk) {
	if len(ch.Choices) == 0 {
		return
	}
	d := ch.Choices[0].Delta
	if s.firstToken.IsZero() && (d.Content != "" || len(d.ToolCalls) > 0) {
		s.firstToken = s.m.now()
	}
	for _, tc := range d.ToolCalls {
		if s.first < 0 {
			s.first = tc.Index
		}
		if tc.Index != s.first {
			continue
		}
		if tc.ID != "" {
			s.id = tc.ID
		}
		s.name += tc.Function.Name
		s.args.WriteString(tc.Function.Arguments)
		if s.name != Mouth || !s.offered || s.withdrawn || s.scan.Failed() {
			continue
		}
		if t := s.scan.Feed(tc.Function.Arguments); t != "" {
			s.say(t)
		}
	}
	s.mu.Lock()
	cut := s.cut
	s.mu.Unlock()
	if cut {
		s.cancelModel() // nothing more of it will be said: stop reading
	}
}

// say hands text on: the first word makes the thought an act and opens the
// phrase; what follows is fed to it.
func (s *streamed) say(t string) {
	s.said.WriteString(t)
	if !s.started {
		if !hasWord(s.said.String()) {
			return // a phrase opens with a word
		}
		if !s.m.att.mayAct(s.ctx, s.said.String()) {
			s.withdrawn = true
			s.cancelModel()
			return
		}
		s.begin()
		t = s.said.String()
	}
	s.mu.Lock()
	s.pending.WriteString(t)
	s.mu.Unlock()
	s.poke()
}

func (s *streamed) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// begin starts the act: from now on the thought is acting.
func (s *streamed) begin() {
	m := s.m
	s.started = true
	s.firstSpoken = m.now()
	timeout := m.Cfg.ActTimeout
	if timeout <= 0 {
		timeout = DefaultActTimeout
	}
	actx, cancel := context.WithTimeout(s.ctx, timeout)
	s.ictx, s.interrupt = context.WithCancelCause(actx)
	s.cancelAct = cancel
	m.att.acting(s.interrupt, false)
	tp := newTraceparent()
	m.markOwn(tp)
	s.act = &Act{ID: s.id, Name: Mouth, Args: json.RawMessage("{}"), Started: s.firstSpoken, Traceparent: tp}
	if s.act.ID == "" {
		s.act.ID = "call_" + uuid.NewString()
	}
	s.before(s.act)
	go s.feed()
}

// feed hands the pending text to the body, one call at a time: pieces with
// more while the stream goes on, the closing call once it is over. An
// interrupt stops the phrase; a piece the body answers as over (a barge-in)
// ends the feeding.
func (s *streamed) feed() {
	defer close(s.fed)
	meta := func(more, stop bool) map[string]any {
		p := map[string]any{"id": s.act.ID}
		if more {
			p["more"] = true
		}
		if stop {
			p["stop"] = true
		}
		return map[string]any{"phrase": p}
	}
	for {
		select {
		case <-s.wake:
		case <-s.ictx.Done():
		}
		if s.ictx.Err() != nil {
			// Interrupted (or the act's time is up): the phrase is stopped,
			// and what the body says of it is the act's.
			sctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), 10*time.Second)
			res, isErr, err := s.m.Body.ActWith(sctx, Mouth, map[string]any{"text": ""}, s.act.Traceparent, meta(false, true))
			cancel()
			if err != nil {
				res, isErr = "cancelled", true
			}
			s.finish(res, isErr, true)
			return
		}
		s.mu.Lock()
		text, closed := s.pending.String(), s.closed
		s.pending.Reset()
		s.mu.Unlock()
		if !closed && text == "" {
			continue
		}
		res, isErr, err := s.m.Body.ActWith(s.ictx, Mouth, map[string]any{"text": text}, s.act.Traceparent, meta(!closed, false))
		switch {
		case err != nil && s.ictx.Err() != nil:
			continue // interrupted while the call was in flight: stop it above
		case err != nil:
			s.finish(err.Error(), true, true)
			return
		case closed:
			s.finish(res, isErr, false)
			return
		case isErr || !stillOpen(res):
			// over before the stream: a barge-in, nobody to hear, …
			s.finish(res, isErr, true)
			return
		}
	}
}

// stillOpen: a piece's answer says the phrase still takes text.
func stillOpen(res string) bool {
	var r struct {
		Open bool `json:"open"`
	}
	return json.Unmarshal([]byte(res), &r) == nil && r.Open
}

func (s *streamed) finish(res string, isErr, cut bool) {
	s.mu.Lock()
	s.result, s.isError, s.cut = res, isErr, cut
	s.mu.Unlock()
}

// end is the stream over: the phrase is closed (unless it already is) and
// its answer waited for; the act is complete. answer is what the model
// wrote, as far as it came.
func (s *streamed) end(answer Answer) *Act {
	if !s.started {
		return nil
	}
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.poke()
	<-s.fed
	s.m.att.acting(nil, false)
	act := s.act
	act.Interrupted = errors.Is(context.Cause(s.ictx), errInterrupted)
	s.interrupt(nil)
	s.cancelAct()
	s.mu.Lock()
	act.Result, act.IsError = s.result, s.isError
	s.mu.Unlock()
	if act.Interrupted && act.Result == "" {
		act.Result, act.IsError = "cancelled", true
	}
	// The call as the model wrote it: its arguments when they are whole,
	// else the text it had written when it was cut.
	act.Args = s.intended()
	act.Ended = s.m.now()
	s.m.lastAct = actDone(act)
	s.m.Counts.Acts.Add(1)
	if act.IsError && !act.Interrupted {
		s.m.Counts.ActErrors.Add(1)
	}
	ignored := max(len(answer.Calls)-1, 0)
	if ignored > 0 {
		s.m.Counts.IgnoredCalls.Add(int64(ignored))
	}
	attrs := []any{"tool", act.Name, "call_id", act.ID, "args", string(act.Args), "result", act.Result,
		"is_error", act.IsError, "act_ms", act.Ended.Sub(act.Started).Milliseconds(), "ignored_calls", ignored,
		"words_spoken", false, "interrupted", act.Interrupted, "streamed", true}
	if late := s.scan.Late(); len(late) > 0 {
		attrs = append(attrs, "late_args", late)
	}
	s.m.Log.Info("act", attrs...)
	return act
}

// intended is the call's arguments as the model wrote them, when they are a
// whole object; else {"text": what was read of it}.
func (s *streamed) intended() json.RawMessage {
	raw := strings.TrimSpace(s.args.String())
	var obj map[string]any
	if json.Unmarshal([]byte(raw), &obj) == nil && obj != nil {
		return json.RawMessage(raw)
	}
	b, _ := json.Marshal(map[string]string{"text": s.said.String()})
	return b
}

// hasWord: text has a letter or a digit, something a voice says.
func hasWord(text string) bool {
	return strings.ContainsFunc(text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) })
}
