package brain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Level is how a channel's input takes the brain's attention while a
// thought or an act is in flight (CONTRACT §3, Attention).
type Level int

const (
	// Next: what comes is buffered for the next thought (the default).
	Next Level = iota
	// Reframe: an onset holds the thought in flight; when the input ends a
	// judge says whether it was a backchannel (the answer is acted) or a
	// turn (the thought is withdrawn and framed anew).
	Reframe
	// Interrupt: as Reframe for a thought; an act in flight is cancelled at
	// once, no judge.
	Interrupt
)

func (l Level) String() string {
	switch l {
	case Reframe:
		return "reframe"
	case Interrupt:
		return "interrupt"
	}
	return "next"
}

// lineTypes are the input types of lines a sense reports on its own beat —
// a level, the line's quality, a tone: they take attention only when their
// own type is named (hearing.level:reframe), never through their channel's
// level, or a phone call would be held every second.
var lineTypes = map[string]bool{"level": true, "quality": true, "tones": true}

// ParseAttention reads BRAIN_ATTENTION: "hearing.speech:reframe,door:interrupt",
// keyed by channel or channel.input_type. Every channel not named is at next.
func ParseAttention(s string) (map[string]Level, error) {
	ps, err := pairs(s)
	if err != nil {
		return nil, err
	}
	out := map[string]Level{}
	for _, p := range ps {
		if p[0] == "" || strings.HasPrefix(p[0], ".") || strings.HasSuffix(p[0], ".") {
			return nil, fmt.Errorf("%q names no channel", p[0]+":"+p[1])
		}
		switch p[1] {
		case "next":
			out[p[0]] = Next
		case "reframe":
			out[p[0]] = Reframe
		case "interrupt":
			out[p[0]] = Interrupt
		default:
			return nil, fmt.Errorf("%s: %q is not next, reframe or interrupt", p[0], p[1])
		}
	}
	return out, nil
}

// levelOf is the attention a channel's input of a type takes: the most
// specific key named (channel.input_type over channel); a line type only by
// its own key; any other input of a channel not named is at reframe under a
// policy that reframes, else next. At a seat reframe is next: a person
// loses a half-typed answer to it (UNIT-163).
func levelOf(att map[string]Level, channel, inputType string, pol *Policy) Level {
	l, named := Next, false
	if inputType != "" {
		l, named = att[channel+"."+inputType]
	}
	if !named && !lineTypes[inputType] {
		if l, named = att[channel]; !named && pol != nil && pol.Reframe {
			l = Reframe
		}
	}
	if l == Reframe && pol != nil && pol.Seat {
		return Next
	}
	return l
}

// Backchannel is what the judge takes for a backchannel — an «угу» while
// the brain is about to speak: no longer than Max, no more than Words words,
// every word in the list for its language (or "*"), no '?'. With no list,
// nothing is one.
type Backchannel struct {
	Max   time.Duration
	Words int
	List  map[string]map[string]bool // language → words, lower-case
}

// any: something may be a backchannel.
func (b *Backchannel) any() bool { return b != nil && len(b.List) > 0 }

// BackchannelSpec is the spec's and the env's shape of it:
// {"max": "700ms", "words": 2, "list": {"ru": ["угу", "ага"], "*": ["mm"]}}.
type BackchannelSpec struct {
	Max   string              `json:"max,omitempty"`
	Words int                 `json:"words,omitempty"`
	List  map[string][]string `json:"list,omitempty"`
}

// Defaults of a backchannel whose spec names a list and not its bounds.
const (
	DefaultBackchannelMax   = 700 * time.Millisecond
	DefaultBackchannelWords = 2
)

// ParseBackchannelEnv reads BRAIN_BACKCHANNEL, the spec's JSON as a string.
func ParseBackchannelEnv(s string) (*BackchannelSpec, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var b BackchannelSpec
	d := json.NewDecoder(strings.NewReader(s))
	d.DisallowUnknownFields()
	if err := d.Decode(&b); err != nil {
		return nil, err
	}
	return &b, nil
}

// BuildBackchannel reads a backchannel spec; nil is no list: nothing is one.
func BuildBackchannel(b *BackchannelSpec) (*Backchannel, error) {
	out := &Backchannel{Max: DefaultBackchannelMax, Words: DefaultBackchannelWords, List: map[string]map[string]bool{}}
	if b == nil {
		return out, nil
	}
	if b.Max != "" {
		d, err := time.ParseDuration(b.Max)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("max %q is not a positive duration", b.Max)
		}
		out.Max = d
	}
	if b.Words < 0 {
		return nil, errors.New("words is negative")
	} else if b.Words > 0 {
		out.Words = b.Words
	}
	for lang, ws := range b.List {
		set := map[string]bool{}
		for _, w := range ws {
			if w = normWord(w); w != "" {
				set[w] = true
			}
		}
		out.List[strings.ToLower(strings.TrimSpace(lang))] = set
	}
	return out, nil
}

// normWord is a word as the judge compares it: lower-case, its punctuation
// taken off.
func normWord(w string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPunct(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, strings.TrimSpace(w))
}

// Verdict is what the judge says of an input that came while a thought was
// held.
type Verdict int

const (
	// Turn: they took a turn; the thought is withdrawn and framed anew.
	Turn Verdict = iota
	// Backchannel: they only showed they listen; the answer goes on.
	BackchannelVerdict
)

// Doing is what the brain is doing when the judge is asked: "thinking"
// (the model asked), "holding" (an answer in, kept), with what it is about
// to say when that is words. Today's judge does not look at it; it is there
// for the judge System 1 will be, which judges by what it expects.
type Doing struct {
	Phase  string
	Saying string
}

// Judge tells a backchannel from a turn: a percept that lasted no longer
// than Max, has no more than Words words, every word in the list of its
// language or in "*", and no '?' in its text is a backchannel; anything
// else is a turn. The seam where System 1 goes.
func (b *Backchannel) Judge(p Percept, _ Doing) Verdict {
	if !b.any() || p.Text == "" || strings.Contains(p.Text, "?") {
		return Turn
	}
	if p.Ended.Sub(p.Started) > b.Max {
		return Turn
	}
	var words []string
	for _, w := range strings.Fields(p.Text) {
		if w = normWord(w); w != "" {
			words = append(words, w)
		}
	}
	if len(words) == 0 || len(words) > b.Words {
		return Turn
	}
	lang := strings.ToLower(p.Language)
	if i := strings.IndexAny(lang, "-_"); i > 0 {
		lang = lang[:i] // ru-RU is ru
	}
	for _, w := range words {
		if !b.List[lang][w] && !b.List["*"][w] {
			return Turn
		}
	}
	return BackchannelVerdict
}

// errInterrupted is why an act in flight is cancelled: an input at
// interrupt came while it ran.
var errInterrupted = errors.New("interrupted")

// Phases of the thought in flight, as the attention sees it.
const (
	phaseIdle     = iota // no thought
	phaseThinking        // the model asked, or its answer in and not yet acted
	phaseActing          // the act on the body in flight
)

// attention is the state between the loop, which hears, and the thought in
// flight, which waits to act: whether the thought is held, what the judge
// decided, how to cancel the act in flight.
type attention struct {
	mu        sync.Mutex
	phase     int
	held      bool
	heldSince time.Time
	heldFor   time.Duration
	// judged is closed when the judge has decided on a hold; withdraw is
	// what it decided.
	judged   chan struct{}
	withdraw bool
	// cancelAct cancels the act in flight, nil when there is none.
	cancelAct context.CancelCauseFunc
	saying    string
	everHeld  bool
	// yields: the act in flight gives way; gave is what came since the thought
	// began that one not yet begun gives way to, in words (giveway.go).
	yields bool
	gave   func() string
}

// begin marks a new thought in flight.
func (a *attention) begin() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.phase, a.held, a.everHeld, a.heldFor, a.withdraw, a.cancelAct, a.saying, a.gave = phaseThinking, false, false, 0, false, nil, "", nil
}

// end marks the thought done.
func (a *attention) end() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.held {
		close(a.judged)
	}
	a.phase, a.held, a.cancelAct = phaseIdle, false, nil
}

// hold holds the thought in flight, unless it is acting or already held or
// withdrawn; true when it now is held anew.
func (a *attention) hold(now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.phase != phaseThinking || a.held || a.withdraw {
		return false
	}
	a.held, a.everHeld, a.heldSince, a.judged = true, true, now, make(chan struct{})
	return true
}

// isHeld: the thought in flight is held, waiting for the judge.
func (a *attention) isHeld() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.held
}

// decide ends a hold with the judge's word.
func (a *attention) decide(now time.Time, withdraw bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.held {
		return
	}
	a.held, a.withdraw = false, withdraw
	a.heldFor += now.Sub(a.heldSince)
	close(a.judged)
}

// overtake withdraws the thought in flight, held or not, without a judge;
// false when it is acting, already withdrawn, or there is none.
func (a *attention) overtake(now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.phase != phaseThinking || a.withdraw {
		return false
	}
	a.withdraw = true
	if a.held {
		a.held = false
		a.heldFor += now.Sub(a.heldSince)
		close(a.judged)
	}
	return true
}

// interrupt cancels the act in flight; true when there was one. why is told of
// one that gives way.
func (a *attention) interrupt(why func() string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.phase != phaseActing || a.cancelAct == nil {
		return false
	}
	if a.yields {
		a.cancelAct(brokenOff(why()))
	} else {
		a.cancelAct(errInterrupted)
	}
	a.cancelAct = nil
	return true
}

// mayAct is asked by the thought once its answer is in: it waits while the
// thought is held, and says whether it may act (false: withdrawn). Allowed,
// the thought is acting from then on: nothing holds it any more.
func (a *attention) mayAct(ctx context.Context, saying string) bool {
	for {
		a.mu.Lock()
		a.saying = saying
		if a.withdraw {
			a.mu.Unlock()
			return false
		}
		if !a.held {
			a.phase = phaseActing
			a.mu.Unlock()
			return true
		}
		ch := a.judged
		a.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return false
		}
	}
}

// busy is a realtime seat's phase: acting while its act is done, else idle,
// so that nothing holds or withdraws a turn there and an input at interrupt
// still stops an act.
func (a *attention) busy(acting bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.phase, a.held, a.withdraw, a.gave = phaseIdle, false, false, nil; acting {
		a.phase = phaseActing
	}
}

// acting sets how to cancel the act in flight, and whether it gives way; nil
// when it is over. One that gives way to what has come already is cancelled.
func (a *attention) acting(cancel context.CancelCauseFunc, yields bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cancelAct, a.yields = cancel, yields
	if cancel != nil && yields && a.gave != nil {
		cancel(brokenOff(a.gave()))
		a.cancelAct = nil
	}
}

// doing is what the brain does now, for the judge.
func (a *attention) doing() Doing {
	a.mu.Lock()
	defer a.mu.Unlock()
	d := Doing{Phase: "thinking", Saying: a.saying}
	switch {
	case a.phase == phaseActing:
		d.Phase = "acting"
	case a.saying != "":
		d.Phase = "holding"
	}
	return d
}

// withdrawn: the judge withdrew the thought.
func (a *attention) withdrawn() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.withdraw
}

// heldMs is how long the thought was held, in milliseconds.
func (a *attention) heldMs() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.heldFor.Milliseconds()
}

// wasHeld: the thought was held at least once.
func (a *attention) wasHeld() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.everHeld
}
