package brain

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/openai/openai-go/v3"
)

// A realtime seat (UNIT-165, CONTRACT §2.9): a person lives in the body as it
// goes. One turn is always held for them: a standing turn, asked for anew with
// all that is before the character whenever something is perceived, the body's
// tools change or an act begins or ends; the seat puts each request in the
// place of the last, so an answer is of one of them and is never lost between
// two. What is perceived goes to memory as it comes, answered or not. Acts are
// done one at a time, in the order they were asked for, and the turn is held
// meanwhile.
//
// While it lasts it takes the place of the loop's thoughts: Mind.Run hands it
// what is perceived through a passage and is told what was written.

const (
	// liveBeat is how long what is perceived waits for what comes with it.
	liveBeat = 150 * time.Millisecond
	// livePictures is how many pictures already shown are shown again.
	livePictures = 4
	// liveOld is how long a request that a later one has followed may go on.
	liveOld = 10 * time.Second
	// liveRefs is how many percepts a passport names.
	liveRefs = 64
	// liveTools is how often the body is asked whether its tools are still
	// those the turn offers.
	liveTools = time.Second
)

// passage is what passes between the loop and a realtime seat.
type passage struct {
	mu    sync.Mutex
	ps    []Percept // perceived, not yet taken
	wrote []written // written, not yet told to the loop
	anew  bool      // what is so now, or the body's tools, changed
	wake  chan struct{}
}

// written is an entry in memory: whose telling it is, if a state's, and its seq.
type written struct {
	telling *telling
	seq     int64
}

func newPassage(ps []Percept) *passage { return &passage{ps: ps, wake: make(chan struct{}, 1)} }

func poke(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (g *passage) put(p Percept) {
	g.mu.Lock()
	g.ps = append(g.ps, p)
	g.mu.Unlock()
	poke(g.wake)
}

func (g *passage) take() []Percept {
	g.mu.Lock()
	defer g.mu.Unlock()
	ps := g.ps
	g.ps = nil
	return ps
}

// written tells the loop that an entry is in memory.
func (g *passage) written(t *telling, seq int64) {
	g.mu.Lock()
	g.wrote = append(g.wrote, written{telling: t, seq: seq})
	g.mu.Unlock()
}

func (g *passage) changed() {
	g.mu.Lock()
	g.anew = true
	g.mu.Unlock()
	poke(g.wake)
}

func (g *passage) takeChanged() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	anew := g.anew
	g.anew = false
	return anew
}

func (g *passage) waiting() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.ps)
}

// liveBegins opens the passage when the policy is a realtime seat; a nil
// policy: it is not. The loop's own, as liveWrote and liveOver.
func (m *Mind) liveBegins(ctx context.Context) (context.Context, *Policy) {
	m.thoughtMu.Lock()
	defer m.thoughtMu.Unlock()
	p := m.Policy()
	if p == nil || !p.Realtime {
		return nil, nil
	}
	tctx, withdraw := context.WithCancelCause(ctx)
	m.withdraw = withdraw
	m.live = newPassage(byPerception(append(m.carried, m.bufs.Take()...)))
	m.carried, m.recognized, m.waiting, m.bufs.Missed = nil, false, time.Time{}, 0
	m.row = row{}
	m.answeredOwed() // it is before the person, in what is remembered
	m.att.busy(false)
	m.buffered.Store(int64(m.live.waiting()))
	return tctx, p
}

// liveWrote takes what was written since: a state told is a repeat by where it
// is in memory.
func (m *Mind) liveWrote() {
	if m.live == nil {
		return
	}
	m.live.mu.Lock()
	wrote := m.live.wrote
	m.live.wrote = nil
	m.live.mu.Unlock()
	for _, w := range wrote {
		if w.telling != nil {
			w.telling.waiting, w.telling.seq = false, w.seq
		}
		if w.seq > 0 {
			m.wrote = w.seq
		}
	}
	m.buffered.Store(int64(m.live.waiting()))
}

// liveOver closes the passage: what nobody took is thought about next.
func (m *Mind) liveOver() {
	m.liveWrote()
	left := m.live.take()
	m.live, m.heard = nil, nil
	m.thoughtMu.Lock()
	if m.withdraw != nil {
		m.withdraw(nil)
		m.withdraw = nil
	}
	m.thoughtMu.Unlock()
	m.buffered.Store(0)
	m.carry(left)
}

// told is an entry that is before the person: of memory, or on its way there.
type told struct {
	entry Entry
	id    string
	seq   atomic.Int64 // 0: not written yet
	p     *Percept     // perceived since this seat began; nil: any other
	// turn is the first turn it was in, 0 for none yet; fresh: perceived
	// since the last answer.
	turn  int64
	fresh bool
}

// asked is a request that is out.
type asked struct {
	at     time.Time
	cancel context.CancelFunc
}

// reply is how a request ended.
type reply struct {
	n      int64
	answer Answer
	tools  []openai.ChatCompletionToolUnionParam
	err    error
}

// seated is a realtime seat while it lasts; its fields are liveAt's own, but
// for those of the requests' (mu).
type seated struct {
	m     *Mind
	ctx   context.Context // the brain's: acts and memory
	until context.Context // the policy's: requests
	pol   *Policy
	id    string

	past   []*told
	scribe *scribe

	n       int64
	out     map[int64]asked
	replies chan reply
	due     time.Time // when to ask next; zero: nothing new
	after   time.Time // not before, the door having failed
	fails   int

	answers []reply
	acting  *Act
	acted   chan struct{}
	before  *doneAct       // the act before the one being done
	span    map[string]any // the passport of the act being done

	// what came since the last answer, for the passport
	refs       []map[string]any
	came       int
	start, end time.Time

	mu    sync.Mutex
	body  *Body // a session of its own: a list that fails drops no act
	tools []openai.ChatCompletionToolUnionParam
	of    int64 // the turn that offers them, the last one made
	pics  map[string][]byte
}

// liveAt is a realtime seat from its beginning until the policy changes or the
// brain is let go. An act asked for before that is still done.
func (m *Mind) liveAt(until, ctx context.Context, pol *Policy) {
	s := &seated{m: m, ctx: ctx, until: until, pol: pol, id: uuid.NewString(), out: map[int64]asked{},
		replies: make(chan reply, 8), acted: make(chan struct{}, 1), pics: map[string][]byte{}}
	if m.Body != nil {
		s.body = &Body{URL: m.Body.URL, HTTP: m.Body.HTTP}
		defer s.body.Close()
		watched := make(chan struct{})
		go func() {
			s.watchTools(m.live)
			close(watched)
		}()
		defer func() { <-watched }()
	}
	m.Log.Info("realtime: somebody lives at the seat", "model", pol.Model.Name)
	s.scribe = newScribe(m)
	go s.scribe.run()

	// What it remembers comes first, for the first turn to be whole; memory
	// that does not answer is not waited for long.
	recalled := s.scribe.recalled
	select {
	case es := <-recalled:
		s.remembers(es)
		recalled = nil
	case <-time.After(time.Second):
	case <-until.Done():
	}
	s.need(m.now())
	for until.Err() == nil {
		s.perceive()
		s.act()
		s.ask()
		s.dropOld()
		timer := time.NewTimer(s.sleep())
		select {
		case <-until.Done():
		case <-m.live.wake:
		case es := <-recalled:
			s.remembers(es)
			recalled = nil
			s.need(m.now())
		case r := <-s.replies:
			s.answered(r)
		case <-s.acted:
			s.done()
		case <-timer.C:
		}
		timer.Stop()
	}

	// Over. An answer that made it in is still an act; the brain let go does
	// no more of them, but remembers what it perceived.
	for len(s.out) > 0 {
		s.answered(<-s.replies)
	}
	for s.acting != nil || len(s.answers) > 0 && ctx.Err() == nil {
		s.act()
		if s.acting != nil {
			<-s.acted
			s.done()
		}
	}
	patience := 10 * time.Second
	if ctx.Err() != nil {
		s.perceive()
		patience = 3 * time.Second
	} else {
		m.Counts.Withdrawn.Add(1)
	}
	s.scribe.close(patience)
	m.Log.Info("realtime: over", "turns", s.n)
}

// remembers puts what memory holds before what has come since.
func (s *seated) remembers(es []Entry) {
	s.m.sources.Recalled(sendersOf(es, s.m.Cfg.Self.String()))
	var old []*told
	for _, e := range es {
		t := &told{entry: e, id: "seq-" + strconv.FormatInt(e.Seq, 10)}
		for _, b := range e.Content {
			var note perceptNote
			if b.Type == "data" && b.Schema == perceptSchema && json.Unmarshal(b.Data, &note) == nil && note.ID != "" {
				t.id = note.ID
			}
		}
		t.seq.Store(e.Seq)
		if s.told(t.id) != nil { // read again after a restart
			continue
		}
		old = append(old, t)
	}
	s.past = append(old, s.past...)
}

// need asks for a turn at t, or sooner if one is due sooner.
func (s *seated) need(t time.Time) {
	if s.due.IsZero() || t.Before(s.due) {
		s.due = t
	}
}

// sleep is how long there is nothing to do by the clock.
func (s *seated) sleep() time.Duration {
	next := s.m.now().Add(time.Second)
	if !s.due.IsZero() && len(s.out) < 2 {
		due := s.due
		if s.after.After(due) {
			due = s.after
		}
		if due.Before(next) {
			next = due
		}
	}
	return max(next.Sub(s.m.now()), time.Millisecond)
}

// perceive takes what has come: each percept in its words, once, before the
// person and into memory.
func (s *seated) perceive() {
	if s.m.live.takeChanged() {
		s.need(s.m.now().Add(liveBeat))
	}
	zone := s.m.zone.Load()
	for _, p := range s.m.live.take() {
		p.Label = s.m.sources.Label(p)
		p.While = s.m.overlap(p)
		p.Line = s.m.Cfg.Form.Line(p, zone)
		note := noteOf(p)
		if t := s.told(note.ID); t != nil { // remembered before a restart
			s.m.live.written(p.telling, t.seq.Load())
			s.m.done(p.Ref)
		} else {
			s.write(&told{entry: s.m.perceptEntry(p, note), id: note.ID, p: &p, fresh: true}, p.telling)
		}
		s.came++
		if len(s.refs) < liveRefs {
			s.refs = append(s.refs, s.m.takenRefs([]Percept{p})...)
		}
		if s.start.IsZero() || p.Started.Before(s.start) {
			s.start = p.Started
		}
		if p.Ended.After(s.end) {
			s.end = p.Ended
		}
		s.need(s.m.now().Add(liveBeat))
	}
}

func (s *seated) write(t *told, state *telling) {
	s.past = append(s.past, t)
	s.scribe.put(line{t: t, telling: state})
}

// told is what is before the person by this id, nil for nothing.
func (s *seated) told(id string) *told {
	for _, t := range s.past {
		if t.id == id {
			return t
		}
	}
	return nil
}

// mine is an entry of the brain's own, named for the feed.
func (s *seated) mine(blocks []Block, start, end time.Time) *told {
	id := uuid.NewString()
	if b, ok := (perceptNote{ID: id}).block(); ok {
		blocks = append(blocks, b)
	}
	return &told{id: id, entry: Entry{Sender: s.m.Cfg.Self.String(), Kind: "create", Content: blocks,
		Occurred: &Occurred{Start: start, End: &end}}}
}

// answered takes how a request ended: an answer to act on, a turn whose place
// a later one took, or a door that failed, asked again after a while.
func (s *seated) answered(r reply) {
	out := s.out[r.n]
	out.cancel()
	delete(s.out, r.n)
	now := s.m.now()
	switch {
	case r.err == nil:
		s.fails = 0
		s.answers = append(s.answers, r)
		for _, t := range s.past {
			if t.turn > 0 {
				t.fresh = false
			}
		}
		s.need(now)
	case s.until.Err() != nil || replaced(r.err):
	default:
		for _, t := range s.past { // it may never have been shown
			if t.turn == r.n {
				t.turn = 0
			}
		}
		s.need(now)
		if now.Sub(out.at) >= 5*time.Second { // it was held: only its time ran out
			s.fails = 0
			if heldOut(r.err) {
				return
			}
		}
		s.m.Counts.ModelErrors.Add(1)
		s.after = now.Add(min(time.Second<<min(s.fails, 4), 10*time.Second))
		s.fails++
		s.m.Log.Warn("realtime: the seat did not hold the turn, asking again", "err", r.err.Error(), "in_ms", s.after.Sub(now).Milliseconds())
	}
}

// act begins the next act asked for, when none is being done.
func (s *seated) act() {
	m := s.m
	for s.acting == nil && len(s.answers) > 0 && s.ctx.Err() == nil {
		r := s.answers[0]
		s.answers = s.answers[1:]
		now := m.now()
		text, stripped := m.Cfg.Form.StripStamps(r.answer.Text, m.sources.Labels()...)
		r.answer.Text = text
		act, args := m.choose(r.answer, r.tools)
		var blocks []Block
		if text != "" && (act == nil || !act.Spoken) { // words that are the act are remembered as the call
			blocks = append(blocks, Block{Type: "text", Text: text})
		}
		if act != nil {
			blocks = append(blocks, Block{Type: "tool_call", ID: act.ID, Name: act.Name, Args: act.Args})
		}
		start, end := s.start, s.end
		if s.came == 0 {
			start, end = now, now
		}
		if len(blocks) > 0 {
			s.write(s.mine(blocks, start, end), nil)
		}
		m.Counts.Thoughts.Add(1)
		m.Log.Info("thought", "thought", text, "realtime", true, "percepts", s.came, "span_start", start, "span_end", end,
			"stamps_stripped", stripped, "tools", len(r.tools), "calls", len(r.answer.Calls), "acts_waiting", len(s.answers))
		refs := s.refs
		if refs == nil {
			refs = []map[string]any{}
		}
		s.span = map[string]any{"realtime": true, "started_by": refs, "percepts": s.came, "span_start": start, "span_end": end,
			"model": s.pol.Model.Name}
		s.refs, s.came, s.start, s.end = nil, 0, time.Time{}, time.Time{}
		s.need(now)
		if act == nil {
			m.publish(s.ctx, TypeThought, "", s.span)
			continue
		}
		act.GivesWay = s.body != nil && s.body.GivesWay(act.Name)
		s.acting, s.before = act, m.lastAct
		if args != nil {
			// What is perceived meanwhile is told against it, not over yet.
			m.lastAct = actDone(act)
			m.lastAct.end = act.Started.Add(24 * time.Hour)
		}
		ignored := max(len(r.answer.Calls)-1, 0)
		go func() {
			m.att.busy(true)
			m.perform(s.ctx, act, args, ignored)
			m.att.busy(false)
			s.acted <- struct{}{}
		}()
	}
}

// done takes what came of the act.
func (s *seated) done() {
	m, act := s.m, s.acting
	s.acting = nil
	m.lastAct = s.before
	data := s.span
	data["act"] = act.Name
	if act.Traceparent != "" {
		m.lastAct = actDone(act)
		data["traceparent"] = act.Traceparent
	}
	t := &told{entry: m.answerEntry(act)}
	s.write(t, nil)
	m.publish(s.ctx, TypeThought, act.Traceparent, data)
	s.need(m.now())
}

// ask asks for a turn when one is due: something is new, the one held grows
// old, or none is held.
func (s *seated) ask() {
	now := s.m.now()
	timeout := s.pol.Timeout
	if timeout <= 0 {
		timeout = s.m.Cfg.ModelTimeout
	}
	if o, held := s.out[s.n]; !held || now.Sub(o.at) >= timeout*9/10 {
		s.need(now)
	}
	// Two at most are out, the held and the one to take its place.
	if s.due.IsZero() || now.Before(s.due) || now.Before(s.after) || len(s.out) >= 2 {
		return
	}
	s.due = time.Time{}
	s.n++
	s.trim()
	ctx, cancel := context.WithCancel(s.until)
	s.out[s.n] = asked{at: now, cancel: cancel}
	s.m.Counts.Turns.Add(1)
	f := s.frame()
	s.m.Log.Debug("realtime: a turn", "n", s.n, "messages", len(f.msgs), "acting", s.acting != nil)
	go func() {
		r := reply{n: f.standing.N}
		r.tools = s.offered(ctx, r.n)
		s.paint(ctx, &f)
		if s.body != nil {
			for _, now := range s.m.soNow(ctx, s.body) {
				f.msgs = append(f.msgs, openai.UserMessage(now.Text))
				f.standing.IDs = append(f.standing.IDs, now.id())
			}
		}
		r.answer, r.err = f.model.ThinkStanding(ctx, f.msgs, r.tools, f.standing)
		s.replies <- r
	}()
}

// dropOld ends a request that the one after it did not take the place of: a
// door that is no realtime seat, or a connection that is dead.
func (s *seated) dropOld() {
	last, held := s.out[s.n]
	if !held || s.m.now().Sub(last.at) < liveOld {
		return
	}
	for n, o := range s.out {
		if n != s.n {
			o.cancel()
		}
	}
}

// trim lets go of what the next turn has no place for: the entries out of the
// recall, but none that no turn has shown yet.
func (s *seated) trim() {
	var last int64
	for _, t := range s.past {
		if seq := t.seq.Load(); seq > 0 {
			last = seq
		} else {
			last++ // where it will be
		}
	}
	first := s.m.Cfg.Window().First(last)
	seq := last - int64(len(s.past))
	calls := map[string]bool{}
	s.past = slices.DeleteFunc(s.past, func(t *told) bool {
		seq++
		if n := t.seq.Load(); n > 0 {
			seq = n
		}
		answer := false
		for _, b := range t.entry.Content {
			answer = answer || b.Type == "tool_result" && !calls[b.CallID]
		}
		doing := false
		for _, b := range t.entry.Content {
			doing = doing || b.Type == "tool_call" && s.acting != nil && b.ID == s.acting.ID
		}
		if answer || seq < first && !doing && (t.turn > 0 || t.p == nil) {
			return true // an answer goes with its call
		}
		for _, b := range t.entry.Content {
			if b.Type == "tool_call" {
				calls[b.ID] = true
			}
		}
		return false
	})
}

// framed is a request in the making.
type framed struct {
	model    Model
	msgs     []openai.ChatCompletionMessageParamUnion
	standing Standing
	pictures map[int]*Percept // by message, the pictures to be put in
	images   bool
}

// frame is the turn as it is now: the system prompt, and all that is before
// the person, a message each, named.
func (s *seated) frame() framed {
	m := s.m
	pol := s.pol
	if p := m.Policy(); p != nil && p.Realtime { // images may have been changed alive
		pol = p
	}
	f := framed{model: s.pol.Model, images: pol.Images, pictures: map[int]*Percept{},
		msgs:     []openai.ChatCompletionMessageParamUnion{openai.SystemMessage(promptIn(m.Cfg.Prompt, m.zone.Load()))},
		standing: Standing{ID: s.id, N: s.n, IDs: []string{""}}}
	es := make([]Entry, len(s.past))
	for i, t := range s.past {
		es[i] = t.entry
	}
	doing := ""
	if s.acting != nil {
		doing = s.acting.ID
	}
	msgs, of := m.messagesOf(es, doing)
	shown := 0
	for i := len(msgs) - 1; i >= 0; i-- {
		t := s.past[of[i]]
		if t.p == nil || t.p.Frame == nil || !t.fresh && t.turn > 0 {
			continue
		}
		if t.turn == 0 || shown < livePictures {
			f.pictures[i+1] = t.p
			shown++
		}
	}
	for i, msg := range msgs {
		f.msgs = append(f.msgs, msg)
		f.standing.IDs = append(f.standing.IDs, s.past[of[i]].id)
	}
	for _, t := range s.past {
		if t.turn == 0 {
			t.turn = s.n
		}
	}
	return f
}

// watchTools has the turn made anew when the body's tools are no longer those
// it offers: a thing's come some time after it is in the hand, and go when it
// stops answering, with nothing perceived. They are asked for, and
// notifications/tools/list_changed not waited for: a body does not tell a new
// filter that way, and a stream of notifications that broke (the body made
// anew, its host restarted) is silent, the SDK saying nothing of it.
func (s *seated) watchTools(g *passage) {
	tick := time.NewTicker(liveTools)
	defer tick.Stop()
	for {
		select {
		case <-s.until.Done():
			return
		case <-tick.C:
		}
		lctx, cancel := context.WithTimeout(s.until, 2*time.Second)
		tools, err := s.body.Tools(lctx)
		cancel()
		if err != nil {
			continue // the last ones stand, as in a turn
		}
		s.mu.Lock()
		same := s.of == 0 || sameTools(s.tools, tools) // 0: the first turn is being made
		s.mu.Unlock()
		if !same {
			g.changed()
		}
	}
}

func sameTools(a, b []openai.ChatCompletionToolUnionParam) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return len(a) == len(b) && (len(a) == 0 || errX == nil && errY == nil && bytes.Equal(x, y))
}

// offered is the body's tools now, for turn n; a body that does not list them
// soon has those it listed last.
func (s *seated) offered(ctx context.Context, n int64) []openai.ChatCompletionToolUnionParam {
	if s.body == nil {
		return nil
	}
	lctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	tools, err := s.body.Tools(lctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	later := n > s.of
	s.of = max(s.of, n)
	if err != nil {
		if ctx.Err() == nil {
			s.m.Counts.BodyErrors.Add(1)
			s.m.Log.Warn("body: tools not listed, the last ones stand", "err", err.Error())
		}
		return s.tools
	}
	if later {
		s.tools = tools
	}
	return tools
}

// paint puts the pictures in, each fetched once while it is shown.
func (s *seated) paint(ctx context.Context, f *framed) {
	keep := map[string][]byte{}
	for i, p := range f.pictures {
		if !f.images {
			if p.Text == "" && p.Read == "" {
				f.msgs[i] = openai.UserMessage(p.Line + " " + PictureUnseen)
			}
			continue
		}
		s.mu.Lock()
		raw := s.pics[p.Frame.SHA256]
		s.mu.Unlock()
		parts := []openai.ChatCompletionContentPartUnionParam{openai.TextContentPart(p.Line)}
		if raw == nil {
			fctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			got, err := s.m.Store.Fetch(fctx, p.Frame.SHA256)
			cancel()
			if err != nil {
				s.m.Counts.FrameErrors.Add(1)
				s.m.Log.Warn("frame: not fetched, text only", "channel", p.Channel, "request_id", p.RequestID, "err", err.Error())
				f.msgs[i] = openai.UserMessage(append(parts, openai.TextContentPart("(the frame of this could not be fetched)")))
				continue
			}
			raw = got
		}
		keep[p.Frame.SHA256] = raw
		f.msgs[i] = openai.UserMessage(append(parts, openai.ImageContentPart(openai.ChatCompletionContentPartImageImageURLParam{
			URL: "data:" + p.Frame.ContentType + ";base64," + base64.StdEncoding.EncodeToString(raw)})))
	}
	s.mu.Lock()
	s.pics = keep
	s.mu.Unlock()
}

// scribe writes to memory beside the seat, in order: what is before the person
// does not wait for it, and an entry that did not get there is written again.
type scribe struct {
	m        *Mind
	ctx      context.Context
	cancel   context.CancelFunc
	recalled chan []Entry
	finished chan struct{}
	wake     chan struct{}

	mu      sync.Mutex
	lines   []line
	closing bool
	// had are the entries recalled at the start, by the ids noted in them.
	had map[string]int64
}

// line is an entry to be written.
type line struct {
	t       *told
	telling *telling
}

func newScribe(m *Mind) *scribe {
	ctx, cancel := context.WithCancel(context.Background()) // its own: the brain let go still remembers
	return &scribe{m: m, ctx: ctx, cancel: cancel, recalled: make(chan []Entry, 1), finished: make(chan struct{}), wake: make(chan struct{}, 1)}
}

func (c *scribe) put(l line) {
	c.mu.Lock()
	c.lines = append(c.lines, l)
	c.mu.Unlock()
	poke(c.wake)
}

// close waits for what is left to be written, no longer than patience.
func (c *scribe) close(patience time.Duration) {
	c.mu.Lock()
	c.closing = true
	c.mu.Unlock()
	poke(c.wake)
	select {
	case <-c.finished:
	case <-time.After(patience):
		c.cancel()
		<-c.finished
	}
	c.cancel()
	if n := len(c.lines); n > 0 {
		c.m.Log.Warn("memory: entries of a realtime seat not written", "entries", n)
	}
}

// pause waits before memory is tried again; false: it is not to be.
func (c *scribe) pause(fails int, what string, err error) bool {
	c.m.Counts.MemoryErrs.Add(1)
	c.m.Log.Warn("memory: "+what+", trying again", "err", err.Error())
	select {
	case <-c.ctx.Done():
		return false
	case <-time.After(min(500*time.Millisecond<<min(fails, 5), 10*time.Second)):
		return true
	}
}

func (c *scribe) run() {
	defer close(c.finished)
	for fails := 0; ; fails++ {
		es, err := c.m.Memory.Recall(c.ctx, c.m.Cfg.Window())
		if err == nil {
			c.had = map[string]int64{}
			for _, e := range es {
				if id := entryID(e); id != "" {
					c.had[id] = e.Seq
				}
			}
			c.recalled <- es
			break
		}
		if !c.pause(fails, "recall failed", err) {
			return
		}
	}
	for {
		c.mu.Lock()
		if len(c.lines) == 0 {
			closing := c.closing
			c.mu.Unlock()
			if closing {
				return
			}
			select {
			case <-c.wake:
			case <-c.ctx.Done():
				return
			}
			continue
		}
		l := c.lines[0]
		c.mu.Unlock()
		if !c.write(l) {
			return
		}
		c.mu.Lock()
		c.lines = c.lines[1:]
		c.mu.Unlock()
	}
}

// write writes one entry until it is there; false: it was let go.
func (c *scribe) write(l line) bool {
	for fails := 0; ; fails++ {
		seq := c.had[entryID(l.t.entry)]
		var err error
		if fails > 0 { // the last try may have got there, its answer lost
			seq, err = c.find(l.t.entry)
		}
		if err == nil && seq == 0 {
			_, seq, err = c.m.Memory.Append(c.ctx, l.t.entry)
		}
		if err == nil {
			l.t.seq.Store(seq)
			c.m.live.written(l.telling, seq)
			if l.t.p != nil {
				c.m.done(l.t.p.Ref)
			}
			return true
		}
		if !c.pause(fails, "append failed", err) {
			return false
		}
	}
}

// find is the seq of e among the last entries of the thread, 0 for none: by
// the id noted in it, or, an act's answer, by its call's.
func (c *scribe) find(e Entry) (int64, error) {
	es, err := c.m.Memory.last(c.ctx, 20)
	if err != nil {
		return 0, err
	}
	for i := len(es) - 1; i >= 0; i-- {
		for _, b := range es[i].Content {
			for _, w := range e.Content {
				if b.Type == "tool_result" && w.Type == b.Type && w.CallID == b.CallID {
					return es[i].Seq, nil
				}
				if b.Type == "data" && w.Type == b.Type && noteID(b) != "" && noteID(b) == noteID(w) {
					return es[i].Seq, nil
				}
			}
		}
	}
	return 0, nil
}

// entryID is the id noted in an entry, or "".
func entryID(e Entry) string {
	for _, b := range e.Content {
		if id := noteID(b); id != "" {
			return id
		}
	}
	return ""
}

// noteID is the id in the brain's note, or "".
func noteID(b Block) string {
	var note perceptNote
	if b.Schema != perceptSchema || json.Unmarshal(b.Data, &note) != nil {
		return ""
	}
	return note.ID
}
