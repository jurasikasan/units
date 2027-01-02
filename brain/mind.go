package brain

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/openai/openai-go/v3"
)

// DefaultPrompt is the system prompt when BRAIN_PROMPT_FILE names none.
//
//go:embed prompt.txt
var DefaultPrompt string

// Config is the mind's: the gate, the buffers, the tick, recall, who is who.
type Config struct {
	// Closed channels: their events are dropped before the buffer.
	Closed map[string]bool
	// Quiet channels (BRAIN_TICK channel:no) never start a thought: their
	// percepts are buffered as any and go with the next thought.
	Quiet map[string]bool
	// Keep is each channel's term in perception time; KeepDefault any other's.
	Keep        map[string]time.Duration
	KeepDefault time.Duration
	// BufferMax bounds each channel's buffer, the oldest pushed out.
	BufferMax int
	// TellMissed: a thought is told in a line how many percepts were let go
	// unthought before those it has (MissedLine).
	TellMissed bool
	// Settle: a tick fires this long after the last event, with a
	// recognition buffered and no start-of-input open.
	Settle time.Duration
	// MaxWait: a tick fires once the oldest buffered percept has waited this long.
	MaxWait time.Duration
	// Bind: percepts of different channels this close in perception time are one moment.
	Bind time.Duration
	// Recall is how many entries of the thread are read back as context.
	Recall int
	// RecallLow is what a cut leaves of Recall entries (Window); 0, or
	// Recall: a window that slides.
	RecallLow int
	// Prompt is the system prompt.
	Prompt string
	// Form is how a percept is written to the model; nil: Line's own form.
	Form *Form
	// Self is the brain's subject id; Senders the senses', by channel.
	Self    uuid.UUID
	Senders map[string]uuid.UUID
	// ModelTimeout bounds one thought.
	ModelTimeout time.Duration
	// ActTimeout bounds one act on the body.
	ActTimeout time.Duration
	// ActsInRow is how many acts the brain may do with nothing new perceived
	// in between (BRAIN_ACTS_IN_ROW, CONTRACT §2.5): over 1, an act's answer
	// starts the next thought. 0 or 1: one act, and the next thought waits
	// for a percept.
	ActsInRow int
	// Attention is each channel's level (BRAIN_ATTENTION), keyed by
	// channel or channel.input_type; a channel not named is at next (or at
	// reframe under a policy that reframes).
	Attention map[string]Level
	// Backchannel is what the judge takes for one (BRAIN_BACKCHANNEL);
	// nil or no list: nothing is one.
	Backchannel *Backchannel
}

// Window is how much of the thread is read back.
func (c Config) Window() Window { return Window{High: c.Recall, Low: c.RecallLow} }

// SubjectFor gives the subject id a channel writes into memory as: the
// configured one, or one derived from the channel's name, the same on every
// start — a sense that comes by config needs no id to be written down.
func (c Config) SubjectFor(channel string) uuid.UUID {
	if id, ok := c.Senders[channel]; ok {
		return id
	}
	return DerivedSubject("channel:" + channel)
}

// DerivedSubject is a stable subject id for a name, when none is configured.
func DerivedSubject(name string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("urn:units:brain:"+name))
}

// Policy is who answers a thought now (CONTRACT §2.3): today a model at an
// OpenAI chat door. Timeout bounds one thought; zero: the config's.
// Reframe: a thought in flight is withdrawn when new percepts are due, and
// framed anew with the old percepts and the new (CONTRACT §2.7) — for a
// policy slow enough that the world moves on while it thinks; not a seat,
// which is a slow model for now and loses a person's half-typed answer to it.
//
// Images: the model is sent the frames as pictures; without, a percept goes
// in words only (CONTRACT §2.3). ImagesBy says how that was decided:
// "policy", "router", or "router: unknown".
type Policy struct {
	Model    Model
	Timeout  time.Duration
	Reframe  bool
	Images   bool
	ImagesBy string
	// Seat: the policy is a person at a seat — reframe is next for it, and
	// interrupt stops acts only, never a turn under their fingers (UNIT-163).
	Seat bool
	// Stream: the completion is streamed and speak_aloud's text handed to
	// the body as it is written (UNIT-243); never at a seat.
	Stream bool
	// ActsInRow is Config's for this policy, over it (UNIT-278); nil: the
	// config's.
	ActsInRow *int
	// Realtime: the person at the seat lives there as it goes (UNIT-165,
	// realtime.go): a turn is always held for them, what is perceived is
	// remembered as it comes. It is a seat's.
	Realtime bool
}

// Mind is the loop: events in, gate, buffers, tick, one thought at a time.
type Mind struct {
	Cfg    Config
	Store  Store
	Memory *Memory
	// Body is what the brain acts through; nil: it only thinks.
	Body   *Body
	Counts *Counts
	Log    *slog.Logger
	// Events is the brain's own stream (brain.thought, brain.no-thought,
	// CONTRACT §2.8); nil: nothing is published.
	Events Publisher
	// Acks takes the events that are done with (ledger.go); nil: nobody.
	Acks Acks
	// Now is the brain's clock; time.Now when nil.
	Now func() time.Time

	policy atomic.Pointer[Policy]
	zone   atomic.Pointer[time.Location] // nil: UTC
	// thoughtMu orders a policy change against a thought being started:
	// withdraw ends the thought in flight, nil when there is none.
	thoughtMu sync.Mutex
	withdraw  context.CancelCauseFunc
	ownMu     sync.Mutex
	own       *recent // traceparents of the brain's own acts
	buffered  atomic.Int64
	bufs      *Buffers
	sources   Sources // who sent what, as the model reads it
	// carried are the percepts of a thought withdrawn to be framed anew:
	// they go into the next thought whatever their channel's term.
	carried []Percept
	// missed is when it was last logged how many were let go, and how many
	// had been by then.
	missed struct {
		at  time.Time
		all int64
	}
	opens map[string]time.Time // channel + request_id of a start-of-input → when it came
	seen  *recent
	// last is, per channel and source, the last state it told: a state equal
	// to it is a repeat while the mind still has it (repeats.go). In the
	// process only.
	last map[string]*telling
	// newly counts what was perceived but for states told again; wrote is
	// the seq of the last entry written, writing how many more the thought
	// in flight writes at most.
	newly, wrote, writing int64
	// Since the last tick, of the events that start thoughts (startsThought):
	// a recognition came; when the last event came; when the oldest
	// buffered percept came.
	recognized bool
	lastEvent  time.Time
	waiting    time.Time

	// att is the thought in flight as attention sees it: held, judged,
	// acting (CONTRACT §3, Attention).
	att attention
	// triggers are the inputs open at reframe or interrupt: channel +
	// request_id of a start → when it came and its level.
	triggers map[string]trigger
	// begun are the inputs whose start came and whose recognition has not,
	// by channel + request_id; passed the triggers a thought started by an
	// event at critical does not wait for (§3.2).
	begun  map[string]*begun
	passed map[string]trigger
	// rising are the inputs that have begun and may yet break off an act that
	// gives way, by the same key (giveway.go).
	rising map[string]rising
	// heard is what ended while the thought was held, for the judge; nil
	// is a start forgotten with nothing heard.
	heard []*Percept
	// lastAct and lastThought are the spans, on the brain's clock, of the
	// last act done on the body and the last thought answered: a percept
	// that overlaps one is told so (UNIT-229). Written by the thought in
	// flight, read by the next: one thought at a time.
	lastAct     *doneAct
	lastThought struct{ start, end time.Time }

	// row is the acts in a row, the loop's own (row.go).
	row row
	// owed are the events of who spoke and waits for an answer (row.owes):
	// thought about, and not done with until they have it.
	owed []Ref

	// asleep: the body fell asleep and nothing was perceived since; slept: it
	// fell asleep and no thought was begun since (sleep.go).
	asleep, slept bool

	// live is what passes between the loop and a realtime seat, nil under any
	// other policy (realtime.go).
	live *passage
}

// doneAct is the last act as a percept's overlap tells it: its span, its
// tool, and for the mouth what was to be said, how far it got and why it
// stopped.
type doneAct struct {
	start, end           time.Time
	tool, text           string
	spoken, cause        string
	interrupted, partial bool
}

// trigger is an input open at reframe or interrupt.
type trigger struct {
	at    time.Time
	level Level
}

// errPolicyChanged is why a thought in flight is withdrawn: its policy was
// replaced while it waited for the answer.
var errPolicyChanged = errors.New("the policy changed")

// errReframed is why a thought in flight is withdrawn under a policy that
// reframes: new percepts are due, and the thought is framed anew with them.
var errReframed = errors.New("new percepts, framed anew")

// SetPolicy changes who answers; nil: nobody, and the brain perceives and
// does not think. A change ends the thought in flight, whoever the old
// policy was: its request is withdrawn, its percepts go back to their
// buffers, and the next thought goes to the new policy (CONTRACT §2.7). The
// same policy again is no change, and so is one that differs only in
// Reframe, Images or ActsInRow (they apply from now on). Memory is not touched.
func (m *Mind) SetPolicy(p *Policy) {
	m.thoughtMu.Lock()
	defer m.thoughtMu.Unlock()
	if old := m.policy.Swap(p); samePolicy(old, p) {
		return
	}
	if m.withdraw != nil {
		m.withdraw(errPolicyChanged)
	}
}

func samePolicy(a, b *Policy) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Model.URL == b.Model.URL && a.Model.Key == b.Model.Key && a.Model.Name == b.Model.Name && a.Timeout == b.Timeout && a.Realtime == b.Realtime
}

// SetZone changes the time zone percepts are written in; nil: UTC. It
// applies from the next thought framed: the one in flight goes on, and
// memory keeps every line as it was written.
func (m *Mind) SetZone(loc *time.Location) { m.zone.Store(loc) }

// Policy is who answers now, or nil.
func (m *Mind) Policy() *Policy { return m.policy.Load() }

// Buffered is how many percepts wait for a tick now.
func (m *Mind) Buffered() int { return int(m.buffered.Load()) }

func (m *Mind) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// Run takes events until ctx ends or events is closed, and thinks.
func (m *Mind) Run(ctx context.Context, events <-chan Event) {
	m.bufs = &Buffers{Keep: m.Cfg.Keep, KeepDefault: m.Cfg.KeepDefault, Max: m.Cfg.BufferMax, Counts: m.Counts, Done: m.done}
	m.opens = map[string]time.Time{}
	m.seen = newRecent(4096)
	m.last = map[string]*telling{}
	m.triggers = map[string]trigger{}
	m.begun = map[string]*begun{}
	m.rising = map[string]rising{}

	poll := m.Cfg.Settle / 5
	if poll < 5*time.Millisecond {
		poll = 5 * time.Millisecond
	}
	if poll > 100*time.Millisecond {
		poll = 100 * time.Millisecond
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	// A thought ends by giving back the percepts it did not think: those of
	// a thought withdrawn by a policy change, or to be framed anew (back is
	// nil when it was thought). act is what it did, on its turn in a row.
	type ended struct {
		back     []Percept
		reframed bool
		act      *Act
		on       turn
		ps       []Percept
	}
	done := make(chan ended, 1)
	thinking := false

	for {
		select {
		case <-ctx.Done():
			if thinking {
				<-done
			}
			return
		case ev, ok := <-events:
			if !ok {
				events = nil // drain what is buffered, then stop when ctx ends
				continue
			}
			m.take(ev)
		case e := <-done:
			thinking = false
			if m.live != nil {
				m.liveOver()
				continue
			}
			m.att.end()
			m.heard = nil
			m.unpass()
			if m.writing = 0; e.back == nil {
				m.remembered(e.ps, e.on.wrote)
			}
			m.readRow()
			// Given back they are not thought about yet, and wait as any.
			m.owed = withoutRefs(m.owed, refsOf(e.back))
			if m.slept { // in the middle of this thought
				m.bufs.Missed += e.on.missed
				m.letGo(e.back)
				continue
			}
			m.bufs.Missed += e.on.missed // 0 when it was told
			m.rowAfter(e.on, e.act, e.back != nil)
			if p := m.Policy(); e.reframed || p != nil && p.Realtime { // nothing is let go for who lives there
				m.carry(e.back)
			} else {
				m.giveBack(e.back)
			}
		case <-ticker.C:
		}
		if thinking {
			m.judge()
			m.giveWay()
		}
		m.readRow()
		if !thinking {
			m.answeredOwed()
		}
		m.liveWrote()
		m.logMissed()
		if !thinking {
			if tctx, p := m.liveBegins(ctx); p != nil {
				thinking = true
				go func() {
					m.liveAt(tctx, ctx, p)
					done <- ended{}
				}()
			}
		}
		if !thinking && m.Policy() == nil {
			m.nobody()
		} else if !thinking && m.due() {
			m.thoughtMu.Lock()
			p := m.Policy()
			if p == nil { // taken away just now
				m.thoughtMu.Unlock()
				continue
			}
			tctx, withdraw := context.WithCancelCause(ctx)
			m.withdraw = withdraw
			m.thoughtMu.Unlock()
			ps := m.bufs.Take()
			if len(m.carried) > 0 {
				ps = m.bufs.Bound(byPerception(append(m.carried, ps...)))
				m.carried = nil
			}
			m.buffered.Store(0)
			m.recognized, m.waiting = false, time.Time{}
			on := m.nextTurn(ps)
			if len(ps) == 0 {
				if on.from == nil {
					m.thoughtMu.Lock()
					m.withdraw = nil
					m.thoughtMu.Unlock()
					withdraw(nil)
					continue
				}
				ps = []Percept{} // not nil: given back, it is still a thought withdrawn
			}
			on.missed, m.bufs.Missed = m.bufs.Missed, 0
			thinking, m.slept = true, false
			m.writing = int64(len(ps)) + 2 // each percept, the thought, its act's answer
			m.att.begin()
			m.heard = nil
			// An input at reframe still open as the thought starts (max
			// wait fired past it) holds it from the start — but not a
			// thought an event at critical started.
			if anyOf(ps, critical) {
				m.passOpen()
			}
			for _, tr := range m.triggers {
				m.onset(tr.level, p, nil) // no act is in flight
			}
			go func() {
				back, act := m.think(tctx, ctx, ps, p, &on)
				m.thoughtMu.Lock()
				m.withdraw = nil
				m.thoughtMu.Unlock()
				reframed := back != nil && (errors.Is(context.Cause(tctx), errReframed) || m.att.withdrawn())
				withdraw(nil)
				done <- ended{back, reframed, act, on, ps}
			}()
		}
	}
}

// letGo drops percepts that no thought will have: not remembered, and a state
// among them is told again when it comes again.
func (m *Mind) letGo(ps []Percept) {
	m.bufs.drop(&m.Counts.Unthought, ps...)
}

// nobody is the loop's turn while there is no policy. What is perceived waits
// as it does during a long thought, for whoever takes over: the first thought
// of a policy is due at once if anything that starts thoughts waits, settled as
// ever. An act's answer is not gone on from by another mind, and an input whose
// end never came is forgotten.
func (m *Mind) nobody() {
	now := m.now()
	m.waiting, m.row.from = now, nil
	for k, at := range m.opens {
		if now.Sub(at) > m.Cfg.MaxWait {
			delete(m.opens, k)
		}
	}
	for k, tr := range m.triggers {
		if now.Sub(tr.at) > m.Cfg.MaxWait {
			delete(m.triggers, k)
		}
	}
}

// logMissed says how many percepts were let go unthought since it last did,
// once a minute at most: a flood is one line.
func (m *Mind) logMissed() {
	expired, overflow, unthought := m.Counts.Expired.Load(), m.Counts.Overflow.Load(), m.Counts.Unthought.Load()
	all, now := expired+overflow+unthought, m.now()
	if all == m.missed.all || now.Sub(m.missed.at) < time.Minute {
		return
	}
	m.Log.Info("percepts let go unthought", "since_last", all-m.missed.all, "expired", expired, "overflow", overflow, "unthought", unthought)
	m.missed.at, m.missed.all = now, all
}

// MissedLine tells a mind how many percepts were let go before those it is
// given (CONTRACT §2.3).
func MissedLine(n int) string {
	if n == 1 {
		return "(1 thing happened before this that you were not conscious of)"
	}
	return "(" + strconv.Itoa(n) + " things happened before this that you were not conscious of)"
}

// giveBack puts the percepts of a withdrawn thought back into their
// buffers: those still within their channel's term wait for the next
// thought; the rest are dropped and counted (expired, overflow), as any.
func (m *Mind) giveBack(ps []Percept) {
	if len(ps) == 0 {
		return
	}
	before := m.bufs.Len()
	if !m.bufs.Any(m.starts) {
		m.waiting = m.now()
	}
	for _, p := range ps {
		m.bufs.Add(p)
	}
	m.recognized = m.bufs.Any(m.starts)
	m.buffered.Store(int64(m.bufs.Len()))
	m.Log.Info("percepts given back", "percepts", len(ps), "dropped", before+len(ps)-m.bufs.Len(), "buffered", m.bufs.Len())
}

// carry keeps the percepts of a thought withdrawn to be framed anew for
// the next thought, beside what is buffered: they were taken into a thought
// already, so their channel's term no longer drops them; the cap still does.
func (m *Mind) carry(ps []Percept) {
	if len(ps) == 0 { // it went on from an act: rowAfter keeps that
		return
	}
	if len(m.carried) == 0 && !m.bufs.Any(m.starts) {
		m.waiting = m.now()
	}
	m.recognized = true
	m.carried = append(m.carried, ps...)
	m.buffered.Store(int64(m.bufs.Len() + len(m.carried)))
	m.Log.Info("percepts carried into the next thought", "percepts", len(ps), "buffered", m.bufs.Len())
}

// markOwn remembers a traceparent as one of the brain's own acts; isOwn
// tells one.
func (m *Mind) markOwn(tp string) {
	m.ownMu.Lock()
	defer m.ownMu.Unlock()
	if m.own == nil {
		m.own = newRecent(256)
	}
	m.own.add(tp)
}

func (m *Mind) isOwn(tp string) bool {
	m.ownMu.Lock()
	defer m.ownMu.Unlock()
	return tp != "" && m.own != nil && m.own.set[tp]
}

// take takes one event; one that no thought is to have is done with.
func (m *Mind) take(ev Event) {
	if !m.kept(ev) {
		m.done(ev.Ref)
	}
}

// kept passes one event through the gate into the buffers; false when it is
// not there.
func (m *Mind) kept(ev Event) bool {
	if ev.Kind == Ignored {
		m.Counts.Ignored.Add(1)
		return false
	}
	if ev.Kind == Current {
		// Read with each thought; only a turn that stands has to be told.
		if m.live != nil && !m.Cfg.Closed[ev.Channel] {
			m.live.changed()
		}
		return false
	}
	if ev.Kind == BodyAct && m.isOwn(ev.Traceparent) {
		// The brain's own act: it remembers it itself (§2.4).
		m.Counts.OwnActs.Add(1)
		return false
	}
	if !m.seen.add(ev.Key()) {
		m.Counts.Duplicates.Add(1)
		return false
	}
	if ev.Kind == FellAsleep {
		m.fellAsleep()
		return false
	}
	if ev.Kind == BodyAct && m.asleep {
		// Somebody else put it to sleep, or tried its hands since.
		m.Counts.Ignored.Add(1)
		return false
	}
	if ev.Kind == Recognition {
		m.asleep = false // asleep nothing is perceived: this woke it
	}
	if m.Cfg.Closed[ev.Channel] {
		m.Counts.Gated.Add(1)
		return false
	}
	now := m.now()
	key := ev.Channel + "\x00" + ev.RequestID
	b := m.begun[key]
	urgency := ev.Urgency
	if ev.Kind != Start {
		urgency = urgencyOf(ev, b)
	}
	starts := m.startsThought(ev.Channel, urgency)
	if starts {
		// An event that starts no thought neither holds nor settles the tick.
		m.lastEvent = now
	}
	pol := m.Policy()
	if ev.Kind == Start {
		m.begin(key, ev, now)
		if starts {
			m.opens[key] = now
		}
		if l := m.attentionOf(ev.Channel, ev.InputType, urgency, pol); l > Next {
			m.triggers[key] = trigger{at: now, level: l}
			m.onset(l, pol, m.why(ev.InputType, ev.From, false))
		}
		if m.breaksOff(ev.Channel, ev.InputType, ev.From, urgency) {
			m.rises(key, ev, now)
		}
		return false
	}
	delete(m.opens, key)
	_, opened := m.triggers[key]
	delete(m.triggers, key)
	delete(m.passed, key)
	delete(m.begun, key)
	delete(m.rising, key)
	p := *ev.Percept
	p.Urgency = urgency
	m.Log.Info("percept", "channel", p.Channel, "source", p.From, "type", p.Type, "request_id", p.RequestID,
		"started_at", p.Started, "ended_at", p.Ended, "ce_time", p.Sent, "received", p.Received,
		"lag_ms", p.Received.Sub(p.Ended).Milliseconds(), "frame", p.Frame != nil, "empty", p.Empty(),
		"urgency", p.Urgency.String())
	if p.Empty() {
		m.Counts.Empty.Add(1)
		return false
	}
	if m.repeat(&p) {
		m.Counts.Repeats.Add(1)
		m.Log.Debug("percept: a repeat, dropped", "channel", p.Channel, "source", p.From, "request_id", p.RequestID)
		return false
	}
	if b != nil && b.passed && p.Urgency < High {
		// Open before the thought an event at critical started: its end does
		// not hold that thought; it goes with the next.
		m.Log.Debug("percept: open before a thought at critical, holds nothing", "request_id", p.RequestID)
	} else if l := m.attentionOf(p.Channel, p.InputType, p.Urgency, pol); opened || l > Next {
		// What ends an input at reframe or interrupt — or is one, when it
		// came with no start (a one-shot) — goes to the judge.
		if p.Urgency == Critical && (pol == nil || !pol.Seat) {
			m.overtake()
		}
		if !opened {
			m.onset(l, pol, m.why(p.InputType, p.From, true))
		}
		if m.att.isHeld() {
			heard := p
			m.heard = append(m.heard, &heard)
		}
	}
	if m.breaksOff(p.Channel, p.InputType, p.From, p.Urgency) && (p.Urgency >= High ||
		!p.IsState && m.Cfg.Backchannel.Judge(p, m.att.doing()) == Turn) {
		m.giveWayTo(m.why(p.InputType, p.From, true))
	}
	if m.live != nil {
		m.live.put(p)
		m.buffered.Store(int64(m.live.waiting()))
		return true
	}
	if starts {
		if !m.bufs.Any(m.starts) {
			m.waiting = now
		}
		m.recognized = true
	}
	m.bufs.Add(p)
	m.buffered.Store(int64(m.bufs.Len()))
	return true
}

// onset: an input at reframe or interrupt has begun (its start, or a
// one-shot's recognition). At interrupt an act in flight is cancelled at
// once; at either a thought in flight, or its answer not yet acted, is held
// until the judge decides — but not at a seat, where interrupt stops acts
// only. why is what it is, in words.
func (m *Mind) onset(l Level, pol *Policy, why func() string) {
	if l == Interrupt && m.att.interrupt(why) {
		m.Counts.Interrupted.Add(1)
		m.Log.Info("act interrupted: an input at interrupt came, the act cancelled")
		return
	}
	if l == Interrupt && pol != nil && pol.Seat {
		return
	}
	if l >= Reframe && m.att.hold(m.now()) {
		m.Counts.Held.Add(1)
		m.Log.Info("thought held: an input began, its answer is not acted until it ends", "level", l.String())
	}
}

// judge decides a hold once every input at reframe or interrupt has ended:
// its recognition came, or its start was forgotten after BRAIN_MAX_WAIT (a
// turn: what was said is not known). All backchannels: the thought goes on
// and its answer is acted; the percepts stay buffered for the next thought.
// Anything else: the thought is withdrawn and framed anew with them, as a
// reframe (§2.7).
func (m *Mind) judge() {
	now := m.now()
	for k, tr := range m.triggers {
		if now.Sub(tr.at) > m.Cfg.MaxWait {
			delete(m.triggers, k)
			if m.att.isHeld() {
				m.heard = append(m.heard, nil)
			}
		}
	}
	if !m.att.isHeld() || len(m.triggers) > 0 {
		return
	}
	doing := m.att.doing()
	turn, backchannels := false, 0
	for _, p := range m.heard {
		if p == nil || p.Urgency >= High || m.Cfg.Backchannel.Judge(*p, doing) == Turn {
			turn = true
			continue
		}
		backchannels++
	}
	m.heard = nil
	m.Counts.Backchannels.Add(int64(backchannels))
	if turn {
		m.thoughtMu.Lock()
		if m.withdraw != nil {
			m.withdraw(errReframed)
		}
		m.thoughtMu.Unlock()
		m.att.decide(now, true)
		m.Log.Info("thought judged: they took a turn", "backchannels", backchannels)
		return
	}
	m.att.decide(now, false)
	m.Counts.Released.Add(1)
	m.Log.Info("thought released: a backchannel, the answer goes on", "backchannels", backchannels)
}

// due: a percept that starts thoughts is buffered, and either it is at
// critical, or such events have settled after a recognition, or the oldest
// such percept has waited BRAIN_MAX_WAIT. Percepts that start none (low, a
// quiet channel's) alone are never due: they go with the next thought.
func (m *Mind) due() bool {
	now := m.now()
	for k, at := range m.opens { // a start whose recognition never came holds nothing for ever
		if now.Sub(at) > m.Cfg.MaxWait {
			delete(m.opens, k)
		}
	}
	if !m.bufs.Any(m.starts) && len(m.carried) == 0 {
		// An act's answer to go on from settles as a percept does, so that
		// what the act brought is in the same thought; it waits for whoever
		// is speaking, for no longer than a start is believed; an act that gave
		// way to a voice waits for its words.
		return m.row.from != nil && len(m.opens) == 0 && (!m.row.from.Interrupted || !m.speaking()) && now.Sub(m.lastEvent) >= m.Cfg.Settle
	}
	if now.Sub(m.waiting) >= m.Cfg.MaxWait || m.anyCritical() {
		return true
	}
	return m.recognized && len(m.opens) == 0 && now.Sub(m.lastEvent) >= m.Cfg.Settle
}

// think makes one thought of ps: recall, the model, the log, memory. Until
// the model has answered the thought runs on thought, which a policy change
// ends: then nothing is remembered, and the percepts are given back for the
// next thought. The act and memory run on ctx, the brain's: an answer in is
// acted on and remembered whatever happens to the policy after it. on is its
// place in a row of acts: with on.from it goes on from that act's answer, and
// ps may be empty. did is its act, nil for none.
func (m *Mind) think(thought, ctx context.Context, ps []Percept, pol *Policy, on *turn) (back []Percept, did *Act) {
	ticked := m.now()
	start, end := Span(ps)
	if len(ps) == 0 { // about what came of the act it goes on from
		start, end = on.from.Started, on.from.Ended
	}
	// asked is when the model was asked, zero until it is: a thought that
	// did not happen tells what it cost (brain.no-thought, §2.8).
	var asked time.Time
	noThought := func(reason string, usage map[string]int64) {
		data := map[string]any{"reason": reason, "model": pol.Model.Name}
		if !asked.IsZero() {
			data["model_ms"] = m.now().Sub(asked).Milliseconds()
		}
		if usage != nil {
			data["usage"] = usage
		}
		if m.att.wasHeld() {
			data["held_ms"] = m.att.heldMs()
		}
		on.tell(data)
		m.publish(ctx, TypeNoThought, "", data)
	}
	reframed := func(usage map[string]int64) {
		m.Counts.Reframed.Add(1)
		m.Log.Info("no thought: new percepts, the thought withdrawn to be framed anew", "percepts", len(ps),
			"span_start", start, "span_end", end)
		noThought("reframed", usage)
	}
	fellAsleep := func(usage map[string]int64) {
		m.Counts.Withdrawn.Add(1)
		m.Log.Info("no thought: the body fell asleep, the thought withdrawn", "percepts", len(ps),
			"span_start", start, "span_end", end)
		noThought("withdrawn", usage)
	}
	// unacted: the answer, or some of it, is in, and is not to be acted.
	unacted := func(usage map[string]int64) {
		if errors.Is(context.Cause(thought), errAsleep) {
			fellAsleep(usage)
			return
		}
		reframed(usage)
	}
	withdrawn := func() bool {
		switch cause := context.Cause(thought); {
		case errors.Is(cause, errReframed):
			reframed(nil)
		case errors.Is(cause, errPolicyChanged):
			m.Counts.Withdrawn.Add(1)
			m.Log.Info("no thought: the policy changed, the thought withdrawn", "percepts", len(ps),
				"span_start", start, "span_end", end)
			noThought("withdrawn", nil)
		case errors.Is(cause, errAsleep):
			fellAsleep(nil)
		default:
			return false
		}
		return true
	}

	zone := m.zone.Load() // one for the whole thought
	msgs := []openai.ChatCompletionMessageParamUnion{openai.SystemMessage(promptIn(m.Cfg.Prompt, zone))}
	recall, err := m.Memory.Recall(thought, m.Cfg.Window())
	if err != nil {
		if withdrawn() {
			return ps, nil
		}
		m.Counts.MemoryErrs.Add(1)
		m.Log.Warn("memory: recall failed, thinking without it", "err", err.Error())
	}
	if on.from != nil && !endsWith(recall, m.Cfg.Self.String(), on.from.ID) {
		m.still("the act's answer is not in memory", on)
		return ps, nil
	}
	recall = inMemory(recall, ps)
	msgs = append(msgs, m.recallMessages(recall)...)
	m.sources.Recalled(sendersOf(recall, m.Cfg.Self.String()))
	for i := range ps {
		ps[i].Label = m.sources.Label(ps[i])
	}
	for i := range ps {
		ps[i].While = m.overlap(ps[i])
		// Written once: memory keeps the line the model was shown.
		ps[i].Line = m.Cfg.Form.Line(ps[i], zone)
	}
	if m.Cfg.TellMissed && on.missed > 0 {
		msgs = append(msgs, openai.UserMessage(MissedLine(on.missed)))
	}
	moments := Bind(ps, m.Cfg.Bind)
	images, withheld := 0, 0
	for _, moment := range moments {
		var parts []openai.ChatCompletionContentPartUnionParam
		for _, p := range moment {
			line := p.Line
			if p.Frame != nil && !pol.Images {
				// A model that takes no pictures gets the percept in words:
				// a worded picture's words are its description; a picture
				// with none is said to be there, so it is not invented.
				withheld++
				if p.Text == "" && p.Read == "" {
					line += " " + PictureUnseen
				}
			}
			parts = append(parts, openai.TextContentPart(line))
			if p.Frame == nil || !pol.Images {
				continue
			}
			raw, err := m.Store.Fetch(thought, p.Frame.SHA256)
			if err != nil {
				if withdrawn() {
					return ps, nil
				}
				m.Counts.FrameErrors.Add(1)
				m.Log.Warn("frame: not fetched, text only", "channel", p.Channel, "request_id", p.RequestID, "err", err.Error())
				parts = append(parts, openai.TextContentPart("(the frame of this could not be fetched)"))
				continue
			}
			images++
			parts = append(parts, openai.ImageContentPart(openai.ChatCompletionContentPartImageImageURLParam{
				URL: "data:" + p.Frame.ContentType + ";base64," + base64.StdEncoding.EncodeToString(raw)}))
		}
		msgs = append(msgs, openai.UserMessage(parts))
	}

	tools, answers := m.tools(thought)
	if withdrawn() {
		return ps, nil
	}
	tools = on.offered(tools)
	on.answersFirst(m.Body, pol, tools)
	if on.from != nil {
		if len(without(tools, SkipTurn)) == 0 {
			m.still("nothing is left to do", on)
			return ps, nil
		}
		m.Counts.WentOn.Add(1)
	}
	var now []string
	if answers {
		for _, s := range m.soNow(thought, m.Body) {
			now = append(now, s.Text)
		}
	}
	if withdrawn() {
		return ps, nil
	}
	for _, text := range now {
		// Last, so that all before it begins as the last request did.
		msgs = append(msgs, openai.UserMessage(text))
	}
	timeout := pol.Timeout
	if timeout <= 0 {
		timeout = m.Cfg.ModelTimeout
	}
	notes, letGo := m.journal(ctx)
	defer letGo()
	// settle is called once the thought is known to have been: before its act
	// begins, or when there is none. What it was about is done with, but who
	// spoke and is not answered by it; killed from here on, the brain does not
	// think it again.
	settle := func(act *Act, failed bool) {
		refs := refsOf(ps)
		if on.owes && offers(tools, Mouth) && (failed || act != nil && act.Name != Mouth && act.Name != SkipTurn) {
			refs = withoutRefs(refs, on.owing)
		} else {
			refs = append(refs, on.owing...)
		}
		m.doneNow(ctx, refs...)
	}
	mctx, cancel := context.WithTimeout(thought, timeout)
	asked = m.now()
	var answer Answer
	var sp *streamed
	modelFailed := false
	var spent map[string]int64
	for again := false; ; again = true {
		if pol.Stream && !pol.Seat {
			// Streamed (UNIT-243): speak_aloud's text goes to the body as it is
			// written, and the thought may be acting before the answer is in.
			sp = m.newStreamed(ctx, cancel, tools, ticked)
			sp.before = func(act *Act) {
				settle(act, false)
				notes.beside(m.perceptEntries(ps)) // the call is not whole yet
			}
			answer, err = pol.Model.ThinkStream(mctx, msgs, tools, sp.chunk)
			// cancelled by the brain (cut, withdrawn) is not the model failing
			modelFailed = err != nil && !errors.Is(mctx.Err(), context.Canceled)
		} else {
			answer, err = pol.Model.Think(mctx, msgs, tools)
			modelFailed = err != nil
		}
		if again || err != nil || len(answer.Calls) == 0 || !on.owed(answer.Calls[0].Function.Name) {
			break
		}
		// What it recalls is full of such calls: refused as a tool refuses, it
		// is asked once more, within the same timeout.
		spent = answer.Usage
		m.Counts.IgnoredCalls.Add(int64(len(answer.Calls)))
		m.Log.Info("act: refused, who spoke is to be answered first, asking once more", "called", answer.Calls[0].Function.Name)
		on.putOff = !on.last
		msgs = append(msgs, refusal(answer, tools, on.putOff)...)
	}
	cancel()
	for k, n := range spent {
		if answer.Usage == nil {
			answer.Usage = map[string]int64{}
		}
		answer.Usage[k] += n
	}
	var streamedAct *Act
	if sp != nil {
		streamedAct = sp.end(answer)
		if sp.withdrawn {
			if ctx.Err() != nil { // the brain let go
				return nil, nil
			}
			unacted(answer.Usage)
			return ps, nil
		}
	}
	if streamedAct == nil && err != nil && withdrawn() {
		return ps, nil
	}
	if streamedAct == nil && err != nil && ctx.Err() != nil {
		m.Log.Info("no thought: the brain is let go, what it was about comes again", "percepts", len(ps))
		return nil, nil
	}
	answered := m.now()
	sentFirst, sentLast := sentSpan(ps)
	attrs := []any{
		"span_start", start, "span_end", end,
		"lag_ms", answered.Sub(end).Milliseconds(), "model_ms", answered.Sub(asked).Milliseconds(),
		"percepts", len(ps), "moments", len(moments), "images", images, "images_withheld", withheld, "channels", channels(ps),
		"ce_time_first", sentFirst, "ce_time_last", sentLast, "tools", len(tools), "calls", len(answer.Calls),
		"recalled", len(recall), "missed", on.missed,
	}
	for _, k := range []string{"prompt_tokens", "cached_tokens"} {
		if n, told := answer.Usage[k]; told {
			attrs = append(attrs, k, n)
		}
	}
	if len(now) > 0 {
		attrs = append(attrs, "now", strings.Join(now, " "))
	}
	attrs = append(attrs, on.attrs()...)
	if sp != nil {
		if !sp.firstToken.IsZero() {
			attrs = append(attrs, "first_token_ms", sp.firstToken.Sub(ticked).Milliseconds())
		}
		if sp.started {
			attrs = append(attrs, "first_spoken_ms", sp.firstSpoken.Sub(ticked).Milliseconds())
		}
	}
	var act *Act
	if streamedAct != nil {
		// Its words are already out: whatever became of the stream, the
		// thought is what was written and the act what was said. A stream
		// that failed midway is not asked again — it would say it twice.
		if modelFailed {
			m.Counts.ModelErrors.Add(1)
			m.Log.Warn("the model failed midway; what was handed on stands", append(attrs, "err", err.Error())...)
		}
		err = nil
		stripped := 0
		answer.Text, stripped = m.Cfg.Form.StripStamps(answer.Text, m.sources.Labels()...)
		m.Counts.Thoughts.Add(1)
		m.lastThought.start, m.lastThought.end = ticked, answered
		if m.att.wasHeld() {
			attrs = append(attrs, "held_ms", m.att.heldMs())
		}
		m.Log.Info("thought", append([]any{"thought", answer.Text, "stamps_stripped", stripped}, attrs...)...)
		act = streamedAct
		notes.write(m.mine(answer.Text, act, start, end))
	} else if err != nil {
		m.Counts.ModelErrors.Add(1)
		m.Log.Warn("no thought: the model did not answer", append(attrs, "err", err.Error())...)
		noThought("model_error", answer.Usage)
		on.last, on.putOff = false, false // it had none: who spoke is still to be answered
		settle(nil, true)
		notes.write(m.perceptEntries(ps))
	} else {
		stripped := 0
		answer.Text, stripped = m.Cfg.Form.StripStamps(answer.Text, m.sources.Labels()...)
		// The answer is in; held, it waits for the judge: a turn withdraws
		// it, and nothing of it is acted or remembered (§3, Attention).
		may := m.att.mayAct(ctx, answer.Text)
		if ctx.Err() != nil { // the brain let go
			return nil, nil
		}
		if !may {
			unacted(answer.Usage)
			return ps, nil
		}
		m.Counts.Thoughts.Add(1)
		m.lastThought.start, m.lastThought.end = ticked, answered
		if m.att.wasHeld() {
			attrs = append(attrs, "held_ms", m.att.heldMs())
		}
		m.Log.Info("thought", append([]any{"thought", answer.Text, "stamps_stripped", stripped}, attrs...)...)
		// Written beside the act, which may last, and not wait for it: a brain
		// stopped in the middle of it remembers what it was doing, and why.
		before := func(act *Act) {
			settle(act, false)
			notes.beside(append(m.perceptEntries(ps), m.mine(answer.Text, act, start, end)...))
		}
		if act = m.actOn(ctx, answer, tools, *on, before); act == nil {
			before(nil)
		}
	}
	if act != nil {
		notes.write([]Entry{m.answerEntry(act)})
	}
	thread, written, seqs := notes.close()
	on.wrote = seqs
	if err == nil {
		on.missed = 0
		// The thought's passport, after memory is written (§2.8).
		data := map[string]any{
			"started_by": m.takenRefs(ps), "percepts": len(ps), "moments": len(moments),
			"span_start": start, "span_end": end, "model": pol.Model.Name,
			"model_ms": answered.Sub(asked).Milliseconds(),
		}
		if answer.Usage != nil {
			data["usage"] = answer.Usage
		}
		if m.att.wasHeld() {
			data["held_ms"] = m.att.heldMs()
		}
		if sp != nil {
			// When the first token came and the first words went to the
			// body, from the tick (UNIT-243).
			if !sp.firstToken.IsZero() {
				data["first_token_ms"] = sp.firstToken.Sub(ticked).Milliseconds()
			}
			if sp.started {
				data["first_spoken_ms"] = sp.firstSpoken.Sub(ticked).Milliseconds()
			}
		}
		tp := ""
		if act != nil {
			data["act"] = act.Name
			if act.Traceparent != "" {
				tp = act.Traceparent
				data["traceparent"] = tp
			}
		}
		on.tell(data)
		if thread != "" {
			data["thread"] = thread
			data["entries"] = written
		}
		m.publish(ctx, TypeThought, tp, data)
	}
	return nil, act
}

// tools lists the body's tools for this thought: listed each time, so a
// body whose list changed is seen as it is now. A body that does not answer
// leaves the thought without acts; answers: it did.
func (m *Mind) tools(ctx context.Context) (tools []openai.ChatCompletionToolUnionParam, answers bool) {
	if m.Body == nil {
		return nil, false
	}
	lctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tools, err := m.Body.Tools(lctx)
	if err != nil {
		if ctx.Err() != nil { // the thought ended, not the body
			return nil, false
		}
		m.Counts.BodyErrors.Add(1)
		m.Log.Warn("body: tools not listed, thinking without acting", "err", err.Error())
		return nil, false
	}
	return tools, true
}

// Act is one act on the body: the call the model made, and what came back.
type Act struct {
	ID, Name       string
	Args           json.RawMessage // a JSON object
	Result         string
	IsError        bool
	Started, Ended time.Time
	// Spoken: the act is the model's words with no call, said aloud.
	Spoken bool
	// Interrupted: an input at interrupt cancelled the call in flight
	// (MCP's notifications/cancelled); its Result is the body's answer if
	// one came first, else "cancelled", or what broke it off when it GivesWay.
	Interrupted bool
	// GivesWay: its tool is one that gives way (giveway.go).
	GivesWay bool
	// Traceparent is the brain's own, sent with the act (§2.5); empty when
	// the act was not called (bad arguments).
	Traceparent string
}

// errLetGo is why the act of a brain let go was not waited for to its end.
var errLetGo = errors.New("the brain is let go")

// PictureUnseen follows the line of a percept whose frame is not sent and
// that has no words of its own (CONTRACT §2.3).
const PictureUnseen = "(a picture you cannot see)"

// Mouth is the tool a body speaks with: the model's words with no call are
// said aloud through it (CONTRACT §2.5), as {"text": words}.
const Mouth = "speak_aloud"

// actOn takes the model's answer to one act: its first tool call is done on
// the body; any further one is ignored and counted. Words with no call are
// the model's answer into its body: said aloud through its mouth, an act
// like any other; with no mouth, or no words either, it is a skip. What the
// body answers is logged and remembered, never sent back to the model within
// this thought: the next turn sees what came of it through the senses, and
// through memory. A call of a tool withheld from the thought, on its turn in a
// row, is no act. before is called with the act chosen, before it is done.
func (m *Mind) actOn(ctx context.Context, a Answer, tools []openai.ChatCompletionToolUnionParam, on turn, before func(*Act)) *Act {
	if len(a.Calls) > 0 && on.withholds(a.Calls[0].Function.Name) {
		m.Counts.IgnoredCalls.Add(int64(len(a.Calls)))
		why := "it has spoken and the floor is the others'"
		if on.last {
			why = "on its last act it may answer who spoke, or skip its turn"
		} else if on.putOff {
			why = "who spoke is to be answered before what lasts"
		}
		m.Log.Info("act: none, "+why, "called", a.Calls[0].Function.Name)
		return nil
	}
	act, args := m.choose(a, tools)
	if act == nil {
		return nil
	}
	act.GivesWay = m.Body.GivesWay(act.Name)
	before(act)
	m.perform(ctx, act, args, max(len(a.Calls)-1, 0))
	if act.Traceparent != "" { // done on the body: what came meanwhile is told against it
		m.lastAct = actDone(act)
	}
	return act
}

// choose is the one act an answer asks for, not yet done, and its arguments:
// its first call, or its words with no call, said aloud; nil: none. Arguments
// that are no JSON object are nil, and the act's result already.
func (m *Mind) choose(a Answer, tools []openai.ChatCompletionToolUnionParam) (*Act, map[string]any) {
	if len(tools) == 0 { // no tools were given: a call is the model's own invention, not an act
		m.Counts.IgnoredCalls.Add(int64(len(a.Calls)))
		return nil, nil
	}
	var id, name, raw string
	spoken := false
	switch {
	case len(a.Calls) > 0:
		if extra := len(a.Calls) - 1; extra > 0 {
			m.Counts.IgnoredCalls.Add(int64(extra))
		}
		call := a.Calls[0]
		id, name, raw = call.ID, call.Function.Name, strings.TrimSpace(call.Function.Arguments)
	case a.Text != "" && offers(tools, Mouth):
		args, _ := json.Marshal(map[string]string{"text": a.Text})
		name, raw, spoken = Mouth, string(args), true
	default:
		m.Counts.Skips.Add(1)
		m.Log.Info("act: none, the model called no tool")
		return nil, nil
	}
	act := &Act{ID: id, Name: name, Args: json.RawMessage("{}"), Started: m.now(), Spoken: spoken}
	if act.ID == "" {
		act.ID = "call_" + uuid.NewString()
	}
	var args map[string]any
	if raw == "" {
		raw = "{}"
	}
	if json.Unmarshal([]byte(raw), &args) != nil || args == nil {
		act.Result, act.IsError = "bad_arguments: not a JSON object: "+truncate(raw, 200), true
		return act, nil
	}
	act.Args = json.RawMessage(raw)
	return act, args
}

// perform does an act chosen on the body and fills in what came of it; one
// with no arguments (nil) is not done. A brain let go meanwhile still learns
// how it ended: one that gives way is broken off at once, any other if it has
// not ended in lastDeed.
func (m *Mind) perform(ctx context.Context, act *Act, args map[string]any, ignored int) {
	if args != nil {
		timeout := m.Cfg.ActTimeout
		if timeout <= 0 {
			timeout = DefaultActTimeout
		}
		actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		ictx, interrupt := context.WithCancelCause(actx)
		if ctx.Err() != nil {
			interrupt(errLetGo)
		}
		letGo := context.AfterFunc(ctx, func() {
			if !act.GivesWay {
				select {
				case <-ictx.Done():
				case <-time.After(lastDeed):
				}
			}
			interrupt(errLetGo)
		})
		m.att.acting(interrupt, act.GivesWay)
		var result string
		var isError bool
		var err error
		if ictx.Err() == nil {
			tp := newTraceparent()
			m.markOwn(tp)
			act.Traceparent = tp
			result, isError, err = m.Body.Act(ictx, act.Name, args, tp)
		} else {
			if why := context.Cause(ictx); !errors.Is(why, errLetGo) { // what it gives way to has come already
				m.gaveWay(why.Error())
			}
			err = ictx.Err()
		}
		letGo()
		m.att.acting(nil, false)
		cause := context.Cause(ictx)
		stopped := errors.Is(cause, errLetGo)
		act.Interrupted = stopped || errors.Is(cause, errInterrupted)
		interrupt(nil)
		cancel()
		switch {
		case err != nil && stopped && act.Traceparent == "":
			result, isError = "Not begun: you were stopped.", true
		case err != nil && stopped && (act.GivesWay || act.Name == Mouth):
			result, isError = "Broken off before its end: you were stopped.", true
		case err != nil && stopped:
			result, isError = "Broken off: you were stopped before it was known how it ended.", true
		case err != nil && act.Interrupted && act.GivesWay && act.Traceparent == "":
			result, isError = "Not begun: "+cause.Error()+".", true
		case err != nil && act.Interrupted && act.GivesWay:
			result, isError = "Broken off before its end: "+cause.Error()+".", true
		case err != nil && act.Interrupted:
			result, isError = "cancelled", true
		case err != nil && act.GivesWay && errors.Is(cause, context.DeadlineExceeded):
			result, isError = "Broken off before its end: it took too long.", true
		case err != nil:
			result, isError = err.Error(), true
		}
		act.Result, act.IsError = result, isError
	}
	act.Ended = m.now()
	m.Counts.Acts.Add(1)
	if act.IsError && !act.Interrupted {
		m.Counts.ActErrors.Add(1)
	}
	m.Log.Info("act", "tool", act.Name, "call_id", act.ID, "args", string(act.Args), "result", act.Result,
		"is_error", act.IsError, "act_ms", act.Ended.Sub(act.Started).Milliseconds(), "ignored_calls", ignored,
		"words_spoken", act.Spoken, "interrupted", act.Interrupted)
}

// actDone is an act as an overlap tells it.
func actDone(a *Act) *doneAct {
	d := &doneAct{start: a.Started, end: a.Ended, tool: a.Name, interrupted: a.Interrupted}
	if a.Name != Mouth {
		return d
	}
	var args struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(a.Args, &args)
	d.text = args.Text
	var res struct {
		Spoken *string `json:"spoken"`
		Cause  string  `json:"completion_cause"`
	}
	if json.Unmarshal([]byte(a.Result), &res) == nil && res.Spoken != nil {
		d.spoken, d.cause = *res.Spoken, res.Cause
		d.partial = res.Cause != "" && res.Cause != "normal"
	}
	return d
}

// overlap is how a percept relates to what the brain was doing while it
// was perceived (CONTRACT §2.3): during its last act —
// `(while you were saying "…")`, `(while you were saying "…", cut after
// "…")`, `(while you were doing <tool>)` — or else during its last thought
// (`(while you were deciding what to do)`); empty for neither. The act's
// and the thought's spans are the brain's clock, the percept's the sense's:
// one host is assumed.
func (m *Mind) overlap(p Percept) string {
	if a := m.lastAct; a != nil && overlaps(p, a.start, a.end) {
		if a.tool != Mouth {
			return "(while you were doing " + a.tool + ")"
		}
		if a.partial {
			return `(while you were saying "` + clip(a.text) + `", cut after "` + clipEnd(a.spoken) + `")`
		}
		return `(while you were saying "` + clip(a.text) + `")`
	}
	if t := m.lastThought; !t.start.IsZero() && overlaps(p, t.start, t.end) {
		return "(while you were deciding what to do)"
	}
	return ""
}

// overlaps: p's perception span meets [start, end) — a point inside it
// does.
func overlaps(p Percept, start, end time.Time) bool {
	return p.Started.Before(end) && (p.Ended.After(start) || p.Ended.Equal(start) && p.Started.Equal(p.Ended))
}

// overlapChars is how much of a phrase an overlap tells.
const overlapChars = 80

// clip is the start of s, at most overlapChars characters, "…" when cut.
func clip(s string) string {
	r := []rune(s)
	if len(r) <= overlapChars {
		return s
	}
	return strings.TrimSpace(string(r[:overlapChars])) + "…"
}

// clipEnd is the end of s, at most overlapChars characters, "…" before it
// when cut: where a phrase stopped is at its end.
func clipEnd(s string) string {
	r := []rune(s)
	if len(r) <= overlapChars {
		return s
	}
	return "…" + strings.TrimSpace(string(r[len(r)-overlapChars:]))
}

// offers: a tool of this name is among those offered.
func offers(tools []openai.ChatCompletionToolUnionParam, name string) bool {
	for _, t := range tools {
		if t.OfFunction != nil && t.OfFunction.Function.Name == name {
			return true
		}
	}
	return false
}

// perceptEntries are a thought's percepts as memory keeps them.
func (m *Mind) perceptEntries(ps []Percept) []Entry {
	out := make([]Entry, 0, len(ps)+2)
	for _, p := range ps {
		e := m.perceptEntry(p, noteOf(p))
		e.Seq = p.seq
		out = append(out, e)
	}
	return out
}

// mine is the thought with its act's call, none when it had neither.
func (m *Mind) mine(thought string, act *Act, start, end time.Time) []Entry {
	var blocks []Block
	if thought != "" && (act == nil || !act.Spoken) { // words that are the act are remembered once, as the call (§2.4)
		blocks = append(blocks, Block{Type: "text", Text: thought})
	}
	if act != nil {
		blocks = append(blocks, Block{Type: "tool_call", ID: act.ID, Name: act.Name, Args: act.Args})
	}
	if len(blocks) == 0 {
		return nil
	}
	return []Entry{{Sender: m.Cfg.Self.String(), Kind: "create", Content: blocks, Occurred: &Occurred{Start: start, End: &end}}}
}

// perceptEntry is a percept as memory keeps it: its line, the brain's note
// beside it, its frame.
func (m *Mind) perceptEntry(p Percept, note perceptNote) Entry {
	content := []Block{{Type: "text", Text: p.Line}}
	if b, ok := note.block(); ok {
		content = append(content, b)
	}
	if p.Frame != nil {
		content = append(content, Block{Type: "image", URL: m.Store.RefURL(p.Frame.SHA256),
			MediaType: p.Frame.ContentType, SHA256: p.Frame.SHA256})
	}
	end := p.Ended
	return Entry{Sender: m.Cfg.SubjectFor(p.Channel).String(), Kind: "create",
		Content: content, Occurred: &Occurred{Start: p.Started, End: &end}}
}

// answerEntry is what came of an act, as memory keeps it.
func (m *Mind) answerEntry(act *Act) Entry {
	end := act.Ended
	return Entry{Sender: m.Cfg.Self.String(), Kind: "create",
		Content:  []Block{{Type: "tool_result", CallID: act.ID, Text: act.Result, IsError: act.IsError}},
		Occurred: &Occurred{Start: act.Started, End: &end}}
}

// recallMessages: the brain's own entries are what it thought and did
// (assistant), every other entry what it perceived (user). Only words come
// back: a recalled frame is its line of words, not its picture.
//
// An act is recalled as OpenAI has it: the assistant's message with its
// tool call, then the tool's message with what the body answered — whatever was
// perceived in between (at a realtime seat) after them. A call whose answer was
// not recalled (cut by the recall window, or never written) is said in
// words instead, and so is an answer whose call was not: a tool message
// without its call, or a call without its answer, is refused by the API.
//
// The first is always a user's: when it would be the brain's own, NotRecalled
// stands before it.
func (m *Mind) recallMessages(es []Entry) []openai.ChatCompletionMessageParamUnion {
	msgs, _ := m.messagesOf(es, "")
	if len(msgs) > 0 && msgs[0].OfUser == nil {
		msgs = append([]openai.ChatCompletionMessageParamUnion{openai.UserMessage(NotRecalled)}, msgs...)
	}
	return msgs
}

// NotRecalled begins a recall that would begin with the brain's own act or
// thought.
const NotRecalled = "(you do not remember what was before this)"

// messagesOf is recallMessages with, for each message, the entry it is of. A
// call still being done (doing, its id) stands as a call with no answer yet:
// only a seat is shown one.
func (m *Mind) messagesOf(es []Entry, doing string) (out []openai.ChatCompletionMessageParamUnion, of []int) {
	self := m.Cfg.Self.String()
	paired := map[int]bool{} // answers told beside their calls
	say := func(i int, msgs ...openai.ChatCompletionMessageParamUnion) {
		for _, msg := range msgs {
			out, of = append(out, msg), append(of, i)
		}
	}
	for i, e := range es {
		if e.Kind != "create" || paired[i] {
			continue
		}
		var texts []string
		var call *Block
		for k, b := range e.Content {
			switch {
			case b.Type == "text" && b.Text != "":
				texts = append(texts, b.Text)
			case b.Type == "tool_call" && call == nil && e.Sender == self:
				call = &e.Content[k]
			case b.Type == "tool_call":
				texts = append(texts, "(did "+b.Name+" "+argsText(b.Args)+")")
			case b.Type == "tool_result":
				texts = append(texts, "(what came of an act: "+b.Text+")")
			}
		}
		text := strings.Join(texts, "\n")
		if call != nil {
			at := answerAt(es, i+1, call.ID, self)
			if res := resultFor(es, at, call.ID, self); res != nil || call.ID == doing {
				msg := openai.ChatCompletionAssistantMessageParam{ToolCalls: []openai.ChatCompletionMessageToolCallUnionParam{{
					OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{ID: call.ID,
						Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{Name: call.Name, Arguments: argsText(call.Args)}}}}}
				if text != "" {
					msg.Content.OfString = openai.String(text)
				}
				say(i, openai.ChatCompletionMessageParamUnion{OfAssistant: &msg})
				if res != nil {
					say(i, openai.ToolMessage(res.Text, call.ID))
					paired[at] = true
				}
				continue
			}
			text = strings.TrimSpace(text + "\n(did " + call.Name + " " + argsText(call.Args) + "; what came of it is not remembered)")
		}
		if text == "" {
			continue
		}
		if e.Sender == self {
			say(i, openai.AssistantMessage(text))
		} else {
			say(i, openai.UserMessage(text))
		}
	}
	return out, of
}

// answerAt is where the answer to callID is from i on, len(es) for nowhere. A
// later call of the same id has it for its own: not every model's ids are
// unique.
func answerAt(es []Entry, i int, callID, self string) int {
	for ; i < len(es); i++ {
		if resultFor(es, i, callID, self) != nil {
			return i
		}
		for _, b := range es[i].Content {
			if b.Type == "tool_call" && b.ID == callID {
				return len(es)
			}
		}
	}
	return len(es)
}

// resultFor is the tool_result answering callID when the entry at i is the
// brain's and holds one.
func resultFor(es []Entry, i int, callID, self string) *Block {
	if i >= len(es) || es[i].Sender != self || es[i].Kind != "create" {
		return nil
	}
	for k, b := range es[i].Content {
		if b.Type == "tool_result" && b.CallID == callID {
			return &es[i].Content[k]
		}
	}
	return nil
}

// Memory's note of a percept for the brain itself, beside its line: a data
// block (threads CONTRACT §1) with the sender as the line names it, and, for a
// named sender, its source: whom that label names. Its id is the event's, by
// which one read again is known, and what names it at a realtime seat
// (realtime.go). It is never told to the model.
const perceptSchema = "urn:units:brain:percept:1"

type perceptNote struct {
	Sender string `json:"sender,omitempty"`
	Source string `json:"source,omitempty"`
	ID     string `json:"id,omitempty"`
}

// noteOf is a percept's note: which event it was and, when its sender is
// labelled, who.
func noteOf(p Percept) perceptNote {
	note := perceptNote{ID: uuid.NewSHA1(uuid.NameSpaceURL, []byte(p.Source+"\x00"+p.ID)).String(), Sender: p.Label}
	if p.Label != "" && senderName(p.From) != "" {
		note.Source = p.From
	}
	return note
}

// block is the note as an entry holds it; false when it says nothing.
func (note perceptNote) block() (Block, bool) {
	if note == (perceptNote{}) {
		return Block{}, false
	}
	raw, err := json.Marshal(note)
	return Block{Type: "data", Schema: perceptSchema, Data: raw}, err == nil
}

// lineHead is the head of a line written without a form, wherever it stands
// (what a percept overlapped goes before it); its group is what follows the time.
var lineHead = regexp.MustCompile(`\[\d{2}:\d{2}:\d{2}\.\d{3} ([^\]\n]*)\]`)

// sendersOf is the senders of recalled percepts as they were labelled: from their
// notes, and, for those written before there were notes, from the head of
// their line. What somebody said is never read for one.
func sendersOf(es []Entry, self string) []perceptNote {
	var out []perceptNote
	for _, e := range es {
		if e.Sender == self {
			continue
		}
		var line string
		var sender perceptNote
		for _, b := range e.Content {
			switch {
			case b.Type == "data" && b.Schema == perceptSchema:
				var note perceptNote
				if json.Unmarshal(b.Data, &note) == nil {
					sender = note
				}
			case b.Type == "text" && line == "":
				line = b.Text
			}
		}
		if sender.Sender == "" {
			if m := lineHead.FindStringSubmatch(line); m != nil {
				_, sender.Sender, _ = strings.Cut(m[1], ", ")
			}
		}
		if sender.Sender != "" {
			out = append(out, sender)
		}
	}
	return out
}

func argsText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "{}"
	}
	return string(raw)
}

func channels(ps []Percept) []string {
	set := map[string]bool{}
	for _, p := range ps {
		set[p.Channel] = true
	}
	out := make([]string, 0, len(set))
	for c := range set {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func sentSpan(ps []Percept) (first, last time.Time) {
	for _, p := range ps {
		if p.Sent.IsZero() {
			continue
		}
		if first.IsZero() || p.Sent.Before(first) {
			first = p.Sent
		}
		if p.Sent.After(last) {
			last = p.Sent
		}
	}
	return first, last
}

// recent remembers the last n keys, to drop an event delivered twice.
type recent struct {
	keys []string
	set  map[string]bool
	next int
}

func newRecent(n int) *recent { return &recent{keys: make([]string, n), set: map[string]bool{}} }

// add is false when key was seen among the last n.
func (r *recent) add(key string) bool {
	if r.set[key] {
		return false
	}
	if old := r.keys[r.next]; old != "" {
		delete(r.set, old)
	}
	r.keys[r.next], r.set[key] = key, true
	r.next = (r.next + 1) % len(r.keys)
	return true
}

// newTraceparent is a W3C traceparent of the brain's own, sent with an act
// so that the body's record of it is known as the brain's.
func newTraceparent() string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return "00-" + hex.EncodeToString(b[:16]) + "-" + hex.EncodeToString(b[16:]) + "-01"
}
