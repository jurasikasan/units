package consolidation

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sync"
	"time"
)

// Request is what a run is asked for.
type Request struct {
	Thread   string            `json:"thread"`
	Name     string            `json:"name"`
	Subject  string            `json:"subject,omitempty"`
	Is       []string          `json:"is,omitempty"`
	Language string            `json:"language,omitempty"`
	Voice    string            `json:"voice,omitempty"`
	Senders  map[string]string `json:"senders,omitempty"`
	Model    *Door             `json:"model,omitempty"`
	Budget   Budget            `json:"budget"`
}

// PassedOver is a stretch of somebody the model gave nothing readable of. Again tells that the next
// run comes back to it; what is unread then too is left for good.
type PassedOver struct {
	Source string `json:"source"`
	From   int    `json:"from"`
	To     int    `json:"to"`
	Again  bool   `json:"again"`
}

// State is how a run goes. It tells no words of what is remembered.
type State struct {
	Owner      string       `json:"owner"`
	Thread     string       `json:"thread"`
	State      string       `json:"state"` // going, done, stopped
	Reason     string       `json:"reason,omitempty"`
	Error      string       `json:"error,omitempty"`
	From       int          `json:"from"`    // the first entry to go through
	To         int          `json:"to"`      // the last there was when it began
	Through    int          `json:"through"` // all is gone through up to here
	Model      string       `json:"model"`
	Budget     Budget       `json:"budget"`
	Spent      Budget       `json:"spent"`
	Reasoning  int          `json:"reasoning_tokens"` // of those spent, the model's thoughts, where its door tells
	Waited     int          `json:"waited_seconds"`   // for the model's door, in all
	Made       int          `json:"cards_made"`
	Changed    int          `json:"cards_changed"`
	Unchanged  int          `json:"cards_unchanged"`
	Lines      Tally        `json:"lines"`
	PassedOver []PassedOver `json:"passed_over"`
	Unreadable Unreadable   `json:"unreadable"` // answers nothing could be read of
	Salvaged   int          `json:"salvaged"`   // answers cut short of which the whole items were taken
	StartedAt  time.Time    `json:"started_at"`
	EndedAt    *time.Time   `json:"ended_at,omitempty"`
}

const (
	portion   = 2000 // entries gone through before the owner's own card closes them
	conflicts = 3    // times a card may change under our hands
)

var (
	errChanging  = errors.New("a card kept being changed by somebody else")
	errMeanwhile = errors.New("a card was changed by somebody else")
	errMute      = errors.New("the model answers, and nothing of it can be read")
)

// run is one going through of one owner's journal.
type run struct {
	req      Request
	journal  journal
	memory   memory
	mind     *mind
	reader   *reader
	senses   []string  // whoever a card is begun for is found by these, besides those it was met by
	ref      string    // the journal as memory names it
	recalled int       // up to this entry what the owner said by its acts is remembered
	still    []attempt // stretches come back to and unread again, before anything was read

	mu     sync.Mutex
	state  State
	cancel context.CancelFunc
	done   chan struct{}
}

func (r *run) snapshot() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.state
	s.PassedOver = slices.Clone(s.PassedOver)
	return s
}

func (r *run) note(f func(*State)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f(&r.state)
}

func (r *run) selfMark() Mark { return Mark{Sense: "self", Value: r.memory.owner} }

// go through the journal, portion by portion: whoever was met first, the owner last. The
// owner's card closes a portion, its made_of being where the next run begins.
func (r *run) goThrough(ctx context.Context) error {
	self := &subject{self: true, names: []string{r.req.Name}}
	card, at, _, err := r.find(ctx, self)
	if err != nil {
		return err
	}
	if card != nil {
		for _, m := range card.Marks {
			r.reader.is[m.Value] = true // its own voice, its own body: nobody else
		}
	}
	if err := r.comeBack(ctx, self); err != nil {
		return err
	}
	r.mind.mute = 0 // what was unread before says nothing of the new day: it will show whether the model is mute
	end, err := r.journal.end(ctx, r.req.Thread)
	if err != nil {
		return err
	}
	r.note(func(s *State) { s.From, s.Through, s.To = at+1, at, end })
	if at < end {
		if err := r.remember(ctx, at); err != nil {
			return err
		}
	}
	for at < end {
		es, err := r.journal.entries(ctx, r.req.Thread, at, end, portion)
		if err != nil {
			return err
		}
		es = es[:settled(es)]
		if len(es) == 0 {
			break
		}
		last := es[len(es)-1].Seq
		if err := r.goThroughPortion(ctx, self, r.reader.read(es), at, last); err != nil {
			return err
		}
		at = last
		r.note(func(s *State) { s.Through = at })
	}
	return r.giveUp(ctx)
}

// remember reads what the owner said by its acts up to an entry, in the nights before this one too:
// without it a page of its own, read again, would be what it saw.
func (r *run) remember(ctx context.Context, upTo int) error {
	for r.recalled < upTo {
		es, err := r.journal.entries(ctx, r.req.Thread, r.recalled, upTo, portion)
		if err != nil {
			return err
		}
		if len(es) == 0 {
			return nil
		}
		r.reader.remember(es)
		r.recalled = es[len(es)-1].Seq
	}
	return nil
}

// giveUp passes over for good what was unread twice, by a model that read the rest.
func (r *run) giveUp(ctx context.Context) error {
	for _, a := range r.still {
		if !r.mind.heard {
			return nil
		}
		card, _, left, err := r.find(ctx, a.s)
		if err != nil {
			return err
		}
		if card == nil {
			continue
		}
		a.card, a.left, a.lines = card, left, nil
		if err := r.attempt(ctx, a); errors.Is(err, errMeanwhile) {
			continue // the next run will
		} else if err != nil {
			return err
		}
		r.note(func(st *State) {
			st.PassedOver = append(st.PassedOver, PassedOver{a.s.source(), a.from, a.through, false})
		})
	}
	return nil
}

func (r *run) goThroughPortion(ctx context.Context, self *subject, ls []line, after, last int) error {
	cards, err := r.memory.all(ctx)
	if err != nil {
		return err
	}
	gather(ls, cards)
	subjects := r.known(met(ls, r.reader.is), cards, ls)
	order(subjects)
	for _, s := range append(subjects, self) {
		if err := r.thinkOver(ctx, s, ls, after, last); err != nil {
			return err
		}
	}
	return nil
}

// known puts together the sources one card is found by, gives each the name the owner has for
// it, and adds whoever has a card and was only spoken of, by a name that is nobody else's.
func (r *run) known(subjects []*subject, cards []Card, ls []line) []*subject {
	byMark := map[Mark]int{}
	for i, c := range cards {
		for _, m := range c.Marks {
			byMark[m] = i
		}
	}
	of := map[int]*subject{}
	var out []*subject
	for _, s := range subjects {
		var i int
		found := false
		for _, m := range r.marks(s) {
			if i, found = byMark[m]; found {
				break
			}
		}
		if found && of[i] != nil {
			o := of[i]
			o.sources = append(o.sources, s.sources...)
			o.names = append(o.names, s.names...)
			o.weight += s.weight
			o.first = min(o.first, s.first)
			for c := range s.senses {
				o.senses[c] = true
			}
			continue
		}
		if found {
			of[i], s.card = s, cards[i].ID
		}
		out = append(out, s)
	}
	absent := map[*subject]bool{}
	others := []string{r.req.Name}
	for x := range r.reader.is {
		others = append(others, nameOf(x))
	}
	for i, c := range cards {
		name := ""
		if c.Now != nil {
			name = c.Now.Name
		}
		s := of[i]
		if s == nil {
			s = &subject{senses: map[string]bool{}, card: c.ID}
			for _, m := range c.Marks {
				if m.Sense == "self" || r.reader.is[m.Value] {
					s = nil
					break
				}
				if !s.is(m.Value) && lasting(m.Value) {
					s.sources = append(s.sources, m.Value)
					if n := nameOf(placeOf(m.Value)); !slices.Contains(s.names, n) {
						s.names = append(s.names, n)
					}
				}
			}
			if s == nil || len(s.sources) == 0 {
				continue
			}
			absent[s] = true
			out = append(out, s)
		}
		if name != "" {
			s.names = append(s.names, name)
		}
	}
	callOut(out, others...)
	return slices.DeleteFunc(out, func(s *subject) bool {
		if !absent[s] {
			return false
		}
		for _, l := range ls {
			if l.kind == told && s.named(l.words) {
				if s.weight == 0 {
					s.first = l.from
				}
				s.weight++
			}
		}
		return s.weight == 0
	})
}

// source is how the state names a subject.
func (s *subject) source() string {
	if s.self {
		return "self"
	}
	return s.sources[0]
}

// marks are all a subject is to be found by. Sight and hearing both, whichever it was met by:
// who was seen today is heard tomorrow, and recollection asks by each alone.
func (r *run) marks(s *subject) []Mark {
	if s.self {
		return []Mark{r.selfMark()}
	}
	senses := slices.Clone(r.senses)
	for c := range s.senses {
		if !slices.Contains(senses, c) {
			senses = append(senses, c)
		}
	}
	slices.Sort(senses[len(r.senses):])
	var out []Mark
	for _, x := range s.sources {
		for _, c := range senses {
			out = append(out, Mark{Sense: c, Value: x})
		}
	}
	return out
}

// stands is how far into the journal a card has got, and what was unread on the way.
func (r *run) stands(ctx context.Context, c Card) (int, []Stretch, error) {
	vs, err := r.memory.versions(ctx, c.ID)
	if err != nil {
		return 0, nil, err
	}
	n, left := goneThrough(vs, r.ref)
	return n, left, nil
}

// find is the subject's card, if it has one, how far into the journal it has got, and what was
// unread on the way.
func (r *run) find(ctx context.Context, s *subject) (*Card, int, []Stretch, error) {
	want := r.marks(s)
	cards, err := r.memory.find(ctx, want)
	if err != nil || len(cards) == 0 {
		return nil, 0, nil, err
	}
	c := &cards[0]
	if len(cards) == 1 && !s.self {
		var lacking []Mark
		for _, m := range want[:min(len(want), 32)] {
			if !slices.Contains(c.Marks, m) {
				lacking = append(lacking, m)
			}
		}
		if len(lacking) > 0 && len(s.senses) > 0 {
			if err := r.memory.mark(ctx, c.ID, lacking); err != nil {
				return nil, 0, nil, err
			}
		}
	}
	n, left, err := r.stands(ctx, *c)
	return c, n, left, err
}

// attempt is one question, or what its lines need instead of one.
type attempt struct {
	s             *subject
	card          *Card
	left          []Stretch // of the card, unread before
	lines         []line
	from, through int
	times         int
	shorter       bool // a shorter question can be put instead
	since         int  // the last entry before what is gone through now
	back          bool // the stretch was unread in a run before
}

// thinkOver brings one card up to the portion's end, as many questions as its lines need. Each
// answer is a version, and says how far it got, so nothing answered is asked again. Of a stretch
// the model gives nothing readable of, it is asked in pieces; a piece it gives nothing of is left
// for the next run.
func (r *run) thinkOver(ctx context.Context, s *subject, ls []line, after, last int) error {
	pieces := 0 // up to here it is asked in pieces
	for busy := 0; ; {
		card, got, left, err := r.find(ctx, s)
		if err != nil {
			return err
		}
		got = max(got, after)
		if got >= last {
			return nil
		}
		a := attempt{s: s, card: card, left: left, from: got + 1, times: tries, since: after}
		rest := since(ls, got)
		a.lines, a.through = s.occurs(rest, last, maxEvidence)
		switch {
		case len(a.lines) == 0 && !s.self:
			return nil
		case got < pieces:
			a.lines, a.through = s.occurs(rest, last, maxPiece)
			a.times = tries - 1
		default:
			a.shorter = sizeOf(a.lines) > maxPiece
		}
		err = r.attempt(ctx, a)
		switch {
		case errors.Is(err, errRubbish):
			pieces = a.through
			continue
		case errors.Is(err, errMeanwhile):
			if busy++; busy == conflicts {
				return errChanging
			}
			continue
		case err != nil:
			return err
		}
		busy = 0
	}
}

func since(ls []line, got int) []line {
	for i, l := range ls {
		if l.from > got {
			return ls[i:]
		}
	}
	return nil
}

// attempt asks and writes what came of it. errRubbish: nothing readable, and a shorter question
// is to be put; errMeanwhile: the card was changed under our hands.
func (r *run) attempt(ctx context.Context, a attempt) error {
	s := a.s
	var old []Line
	v := VersionInput{Name: s.names[0]}
	if a.card != nil && a.card.Now != nil {
		old, v.After, v.Name, v.Feeling = a.card.Now.Lines, a.card.Now.Number, a.card.Now.Name, a.card.Now.Feeling
		v.MadeOf = a.card.Now.MadeOf
	}
	v.Lines = old
	var tally Tally
	// What was unread is told by the newest version that speaks of it, which a hand's may not be.
	v.MadeOf = append(without(v.MadeOf, unread(r.ref), 1, math.MaxInt), without(a.left, unread(r.ref), a.from, a.through)...)
	read := Stretch{r.ref, a.from, a.through}
	if len(a.lines) > 0 {
		s.now = stretchOfDay{journal: r.ref, since: a.since,
			there: slices.ContainsFunc(a.lines, func(l line) bool { return !l.mine && s.is(l.about) })}
		q, ev := question(s, r.ref, r.req.Language, old, a.lines)
		var ss []statement
		system := systemFor(r.req.Name, r.req.Voice)
		err := r.mind.ask(ctx, system, q, a.times, a.shorter, func(text string) (ok bool) { ss, ok = parse(text); return })
		switch {
		case errors.Is(err, errRubbish):
			if a.shorter {
				return err
			}
			if !r.mind.heard && s.self && !a.back {
				return errMute // all were asked, and nothing was read
			}
			if a.back && !r.mind.heard {
				r.still = append(r.still, a) // is it the stretch, or the model tonight? The day will show
				return nil
			}
			again := !a.back
			if again {
				read.Journal = unread(r.ref)
			}
			r.note(func(st *State) {
				st.PassedOver = append(st.PassedOver, PassedOver{s.source(), a.from, a.through, again})
			})
		case err != nil:
			return err
		default:
			v.Lines = rewrite(old, ev, ss, s, &tally)
			if were, fresh := part(old, v.Lines, s.self); len(were) > 0 && len(fresh) > 0 {
				who := "yourself"
				if !s.self {
					who = s.names[0]
				}
				var es []ending
				err := r.mind.ask(ctx, system, whatEnded(who, were, fresh), tries, false, func(text string) (ok bool) { es, ok = parseEndings(text); return })
				if err != nil && !errors.Is(err, errRubbish) {
					return err
				}
				v.Lines = end(v.Lines, were, fresh, es, s, &tally) // not readable: all stay
			}
		}
	}
	v.MadeOf = join(append(v.MadeOf, read), maxMadeOf)
	made := a.card == nil
	if made {
		c, err := r.memory.create(ctx, r.marks(s))
		if isStatus(err, http.StatusConflict) {
			return errMeanwhile // begun by somebody else
		}
		if err != nil {
			return err
		}
		a.card = &c
	}
	err := r.memory.write(ctx, a.card.ID, v)
	// Changed meanwhile, or forgotten: it is read and thought over anew, as it is now.
	if isStatus(err, http.StatusConflict) || isStatus(err, http.StatusNotFound) {
		return errMeanwhile
	}
	if err != nil {
		return err
	}
	r.note(func(st *State) {
		switch {
		case made:
			st.Made++
		case tally.Written+tally.Replaced > 0:
			st.Changed++
		default:
			st.Unchanged++
		}
		st.Lines.add(tally)
	})
	return nil
}

// comeBack asks once more, in pieces, of what was unread in the runs before. What is unread
// again is passed over for good.
func (r *run) comeBack(ctx context.Context, self *subject) error {
	cards, err := r.memory.all(ctx)
	if err != nil {
		return err
	}
	for _, c := range cards {
		_, left, err := r.stands(ctx, c)
		if err != nil {
			return err
		}
		for _, l := range left {
			err := r.comeBackTo(ctx, self, c, cards, l)
			if errors.Is(err, errMute) {
				return nil // the rest of them another night
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *run) comeBackTo(ctx context.Context, self *subject, c Card, cards []Card, l Stretch) error {
	if err := r.remember(ctx, l.From-1); err != nil {
		return err
	}
	var ls []line
	for at := l.From - 1; at < l.To; {
		es, err := r.journal.entries(ctx, r.req.Thread, at, l.To, portion)
		if err != nil {
			return err
		}
		if len(es) == 0 {
			break
		}
		at = es[len(es)-1].Seq
		ls = append(ls, r.reader.read(es)...)
	}
	gather(ls, cards)
	s := self
	if !slices.ContainsFunc(c.Marks, func(m Mark) bool { return m == r.selfMark() }) {
		s = nil
		for _, x := range r.known(met(ls, r.reader.is), cards, ls) {
			if x.card == c.ID {
				s = x
			}
		}
		if s == nil {
			return nil // its marks were moved: nobody of these lines is on it
		}
	}
	for got, busy := l.From-1, 0; got < l.To; {
		card, _, left, err := r.find(ctx, s)
		if err != nil {
			return err
		}
		if card == nil {
			return nil
		}
		a := attempt{s: s, card: card, left: left, from: got + 1, times: tries - 1, since: l.From - 1, back: true}
		a.lines, a.through = s.occurs(since(ls, got), l.To, maxPiece)
		err = r.attempt(ctx, a)
		switch {
		case errors.Is(err, errMeanwhile):
			if busy++; busy == conflicts {
				return errChanging
			}
			continue
		case err != nil:
			return err
		}
		got, busy = a.through, 0
	}
	return nil
}

func (t *Tally) add(o Tally) {
	t.Written += o.Written
	t.Replaced += o.Replaced
	t.Malformed += o.Malformed
	t.Unfounded += o.Unfounded
	t.Repeated += o.Repeated
	t.ToldOfSelf += o.ToldOfSelf
	t.NoRoom += o.NoRoom
	t.GuessesGone += o.GuessesGone
	t.Unfelt += o.Unfelt
	t.Past += o.Past
	t.Outranked += o.Outranked
	t.Held += o.Held
	t.PlansGone += o.PlansGone
	t.Passing += o.Passing
	t.OfTheDay += o.OfTheDay
}

// reason names why a run stopped short.
func reason(err error) string {
	var st *statusError
	switch {
	case errors.Is(err, errBudget):
		return "budget"
	case errors.Is(err, errSilent):
		return "model_silent"
	case errors.Is(err, errBusy):
		return "model_busy"
	case errors.Is(err, errRefused):
		return "model_refused"
	case errors.Is(err, errMute):
		return "model_unreadable"
	case errors.Is(err, errChanging):
		return "card_changing"
	case errors.Is(err, context.Canceled):
		return "asked"
	case errors.As(err, &st):
		return "neighbour_refused"
	}
	return "neighbour_silent"
}

func (r *run) start(ctx context.Context) {
	defer close(r.done)
	defer r.cancel()
	err := func() (err error) {
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("panic: %v", p)
			}
		}()
		return r.goThrough(ctx)
	}()
	now := time.Now().UTC()
	r.note(func(s *State) {
		s.EndedAt = &now
		s.State = "done"
		if err != nil {
			s.State, s.Reason, s.Error = "stopped", reason(err), err.Error()
		}
	})
}
