package consolidation

import (
	"context"
	"errors"
	"fmt"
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

// PassedOver is a stretch of somebody the model gave nothing readable of.
type PassedOver struct {
	Source string `json:"source"`
	From   int    `json:"from"`
	To     int    `json:"to"`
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
	Waited     int          `json:"waited_seconds"` // for the model's door, in all
	Made       int          `json:"cards_made"`
	Changed    int          `json:"cards_changed"`
	Unchanged  int          `json:"cards_unchanged"`
	Lines      Tally        `json:"lines"`
	PassedOver []PassedOver `json:"passed_over"`
	StartedAt  time.Time    `json:"started_at"`
	EndedAt    *time.Time   `json:"ended_at,omitempty"`
}

const (
	portion   = 2000 // entries gone through before the owner's own card closes them
	conflicts = 3    // times a card may change under our hands
	muteAfter = 3    // subjects in a row with no readable answer: it is the model, not them
)

var (
	errChanging = errors.New("a card kept being changed by somebody else")
	errMute     = errors.New("the model answers, and nothing of it can be read")
)

// run is one going through of one owner's journal.
type run struct {
	req     Request
	journal journal
	memory  memory
	mind    *mind
	reader  *reader
	senses  []string // whoever a card is begun for is found by these, besides those it was met by
	ref     string   // the journal as memory names it

	mute  int  // subjects in a row with no readable answer
	heard bool // the model has been read at least once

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
	card, at, err := r.find(ctx, self)
	if err != nil {
		return err
	}
	if card != nil {
		for _, m := range card.Marks {
			r.reader.is[m.Value] = true // its own voice, its own body: nobody else
		}
	}
	end, err := r.journal.end(ctx, r.req.Thread)
	if err != nil {
		return err
	}
	r.note(func(s *State) { s.From, s.Through, s.To = at+1, at, end })
	for at < end {
		es, err := r.journal.entries(ctx, r.req.Thread, at, end, portion)
		if err != nil {
			return err
		}
		es = es[:settled(es)]
		if len(es) == 0 {
			return nil
		}
		last := es[len(es)-1].Seq
		if err := r.goThroughPortion(ctx, self, r.reader.read(es), at, last); err != nil {
			return err
		}
		at = last
		r.note(func(s *State) { s.Through = at })
	}
	return nil
}

func (r *run) goThroughPortion(ctx context.Context, self *subject, ls []line, after, last int) error {
	subjects := met(ls, r.reader.is)
	cards, err := r.memory.all(ctx)
	if err != nil {
		return err
	}
	subjects = r.known(subjects, cards, ls)
	order(subjects)
	for _, s := range append(subjects, self) {
		if err := r.thinkOver(ctx, s, ls, after, last); err != nil {
			return err
		}
	}
	return nil
}

// known puts together the sources one card is found by, gives each the name the owner has for
// it, and adds whoever has a card and was only spoken of.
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
			of[i] = s
		}
		out = append(out, s)
	}
	for i, c := range cards {
		name := ""
		if c.Now != nil {
			name = c.Now.Name
		}
		s := of[i]
		if s == nil {
			s = &subject{senses: map[string]bool{}}
			for _, m := range c.Marks {
				if m.Sense == "self" || r.reader.is[m.Value] {
					s = nil
					break
				}
				if !s.is(m.Value) && lasting(m.Value) {
					s.sources = append(s.sources, m.Value)
					s.names = append(s.names, nameOf(m.Value))
				}
			}
			if s == nil || len(s.sources) == 0 {
				continue
			}
			if name != "" {
				s.names = append(s.names, name)
			}
			for _, l := range ls {
				if l.kind == told && s.named(l.text) {
					if s.weight == 0 {
						s.first = l.from
					}
					s.weight++
				}
			}
			if s.weight > 0 {
				out = append(out, s)
			}
			continue
		}
		if name != "" {
			s.names = append(s.names, name)
		}
	}
	return out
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

// find is the subject's card, if it has one, and how far into the journal it has got.
func (r *run) find(ctx context.Context, s *subject) (*Card, int, error) {
	want := r.marks(s)
	cards, err := r.memory.find(ctx, want)
	if err != nil || len(cards) == 0 {
		return nil, 0, err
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
				return nil, 0, err
			}
		}
	}
	vs, err := r.memory.versions(ctx, c.ID)
	if err != nil {
		return nil, 0, err
	}
	return c, goneThrough(vs, r.ref), nil
}

// thinkOver brings one card up to the portion's end, as many questions as its lines need. Each
// answer is a version, and says how far it got, so nothing answered is asked again.
func (r *run) thinkOver(ctx context.Context, s *subject, ls []line, after, last int) error {
	for busy := 0; ; {
		card, got, err := r.find(ctx, s)
		if err != nil {
			return err
		}
		got = max(got, after)
		if got >= last {
			return nil
		}
		rest := ls[len(ls):]
		for i, l := range ls {
			if l.from > got {
				rest = ls[i:]
				break
			}
		}
		lines, through := s.occurs(rest, last)
		if len(lines) == 0 && !s.self {
			return nil
		}
		var old []Line
		v := VersionInput{Name: s.names[0]}
		if card != nil && card.Now != nil {
			old, v.After, v.Name, v.Feeling = card.Now.Lines, card.Now.Number, card.Now.Name, card.Now.Feeling
			v.MadeOf = card.Now.MadeOf
		}
		v.Lines = old
		var tally Tally
		if len(lines) > 0 {
			q, ev := question(s, r.ref, r.req.Language, old, lines)
			var ss []statement
			system := systemFor(r.req.Name, r.req.Voice)
			err := r.mind.ask(ctx, system, q, func(text string) (ok bool) { ss, ok = parse(text); return })
			switch {
			case errors.Is(err, errRubbish):
				if r.mute++; r.mute >= muteAfter || s.self && !r.heard {
					return errMute
				}
				source := "self"
				if !s.self {
					source = s.sources[0]
				}
				r.note(func(st *State) {
					st.PassedOver = append(st.PassedOver, PassedOver{source, got + 1, last})
				})
				if !s.self {
					return nil
				}
				through = last // the owner's card closes the portion whatever it says
			case err != nil:
				return err
			default:
				r.mute, r.heard = 0, true
				v.Lines = rewrite(old, ev, ss, s.self, &tally)
				if were, fresh := part(old, v.Lines); len(were) > 0 && len(fresh) > 0 {
					who := "yourself"
					if !s.self {
						who = s.names[0]
					}
					var es []ending
					err := r.mind.ask(ctx, system, whatEnded(who, were, fresh), func(text string) (ok bool) { es, ok = parseEndings(text); return })
					if err != nil && !errors.Is(err, errRubbish) {
						return err
					}
					v.Lines = end(v.Lines, were, fresh, es, &tally) // not readable: all stay
				}
			}
		}
		v.MadeOf = join(append(slices.Clone(v.MadeOf), Stretch{r.ref, got + 1, through}), maxMadeOf)
		made := card == nil
		if made {
			c, err := r.memory.create(ctx, r.marks(s))
			if err == nil {
				card = &c
			} else if !isStatus(err, http.StatusConflict) {
				return err
			}
		}
		if card != nil {
			err = r.memory.write(ctx, card.ID, v)
		}
		// Changed meanwhile, forgotten meanwhile, or begun by somebody else: it is read and
		// thought over anew, as it is now.
		if card == nil || isStatus(err, http.StatusConflict) || isStatus(err, http.StatusNotFound) {
			if busy++; busy == conflicts {
				return errChanging
			}
			continue
		}
		if err != nil {
			return err
		}
		busy = 0
		r.note(func(st *State) {
			switch {
			case made:
				st.Made++
			case tally.Written > 0:
				st.Changed++
			default:
				st.Unchanged++
			}
			st.Lines.add(tally)
		})
		if through >= last {
			return nil
		}
	}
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
