// Package recollection is the sense that perceives inwardly: it follows what a
// character's other senses tell, asks memory by the marks they tell it by, and
// tells what comes to mind as a percept like theirs (CONTRACT.md).
package recollection

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

const (
	// Channel is what a consumer names this sense by: its source's last segment.
	Channel = "recollection"
	// senseSelf marks, by memory's custom, its owner's card of itself.
	senseSelf = "self"
	// sourceSelf is whom a recollection of oneself is told as from.
	sourceSelf = "urn:recollection:yourself:"

	// atOnce is how many recollections are told within atOnceIn: a crowd comes
	// to mind by parts, as it goes on being perceived.
	atOnce   = 6
	atOnceIn = 10 * time.Second
	// memoryRest is how long memory is not asked after it failed.
	memoryRest = 5 * time.Second
)

// Mark is what one sense tells somebody or something by (memory CONTRACT §1).
type Mark struct {
	Sense string `json:"sense"`
	Value string `json:"value"`
}

// Percept is as much of another sense's event as is looked at.
type Percept struct {
	Mark
	At          time.Time // perception time, its end
	Traceparent string
}

// Memory finds an owner's cards by marks.
type Memory interface {
	ByMarks(ctx context.Context, owner uuid.UUID, marks []Mark) ([]Card, error)
}

// Recollection is what came to mind.
type Recollection struct {
	Source      string
	Text        string
	Visit       string
	At          time.Time
	Cards       []CardRef
	Traceparent string
}

// CardRef names the version of a card a recollection was made of.
type CardRef struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

// Counts is what a session did, for GET /health.
type Counts struct {
	Perceived, Asked, Told, MemoryErrors, Dropped atomic.Int64
}

// meeting is one source while it is near.
type meeting struct {
	visit  string
	last   time.Time // perception time of the latest percept of it
	senses []string  // those it was told by
	asked  time.Time // when memory was last asked; zero: it is to be
	text   string    // what was last told of it, and when
	told   time.Time
}

// mind is one session's state: who is near and which card came by whom. Only
// its own goroutine touches it.
type mind struct {
	owner    uuid.UUID
	memory   Memory
	tell     func(context.Context, Recollection) error
	away     time.Duration
	askEvery time.Duration
	now      func() time.Time
	log      *slog.Logger
	counts   *Counts

	near  map[string]*meeting
	by    map[string]string // card id → the source it is told under
	told  []time.Time       // the latest tellings, atOnce at most
	quiet time.Time         // memory is not asked before it
}

// perceive takes in one percept: whom it is of comes to mind, and oneself, who
// is there whenever anything is perceived.
func (m *mind) perceive(ctx context.Context, p Percept) {
	m.counts.Perceived.Add(1)
	m.meet(ctx, sourceSelf, Mark{senseSelf, m.owner.String()}, p)
	m.meet(ctx, p.Value, p.Mark, p)
}

func (m *mind) meet(ctx context.Context, source string, mark Mark, p Percept) {
	n := m.near[source]
	if n == nil || p.At.Sub(n.last) > m.away {
		n = &meeting{visit: uuid.NewString()[:8]}
		m.near[source] = n
	}
	if p.At.After(n.last) {
		n.last = p.At
	}
	known := false
	for _, s := range n.senses {
		known = known || s == mark.Sense
	}
	if !known {
		n.senses = append(n.senses, mark.Sense)
		n.asked = time.Time{}
	}
	now := m.now()
	if now.Sub(n.asked) < m.askEvery || now.Before(m.quiet) || m.crowded(now) {
		return
	}
	m.forget(p.At)
	marks := make([]Mark, len(n.senses))
	for i, s := range n.senses {
		marks[i] = Mark{s, mark.Value}
	}
	m.counts.Asked.Add(1)
	cards, err := m.memory.ByMarks(ctx, m.owner, marks)
	if err != nil {
		if ctx.Err() == nil {
			m.quiet = now.Add(memoryRest)
			m.counts.MemoryErrors.Add(1)
			m.log.Warn("memory: not asked, nothing comes to mind", "err", err.Error())
		}
		return
	}
	n.asked = now
	r := Recollection{Source: source, Visit: n.visit, Traceparent: p.Traceparent}
	var words []string
	for _, c := range m.mine(source, cards) {
		if w := c.words(source == sourceSelf); w != "" {
			words = append(words, w)
			r.Cards = append(r.Cards, CardRef{c.ID, c.Now.Number})
		}
	}
	if len(words) == 0 {
		return
	}
	r.Text = strings.Join(words, " ")
	if r.Text == n.text && now.Sub(n.told) < m.askEvery {
		return // another sense brought the same
	}
	if r.At = m.now(); r.At.Before(p.At) {
		r.At = p.At
	}
	if err := m.tell(ctx, r); err != nil {
		n.asked = time.Time{} // at the next percept of it
		m.log.Warn("events: a recollection not told", "err", err.Error())
		return
	}
	m.counts.Told.Add(1)
	m.told, n.text, n.told = append(m.told, now), r.Text, now
}

// mine is the cards to tell under source: one that came by another source still
// near is told under that one only.
func (m *mind) mine(source string, cards []Card) []Card {
	led := map[string]bool{}
	for _, c := range cards {
		led[c.ID] = true
	}
	for id, by := range m.by {
		if by == source && !led[id] {
			delete(m.by, id)
		}
	}
	var out []Card
	for _, c := range cards {
		if by, ok := m.by[c.ID]; ok && by != source {
			continue
		}
		m.by[c.ID] = source
		out = append(out, c)
	}
	return out
}

// forget lets go of those not perceived for as long as makes an absence.
func (m *mind) forget(at time.Time) {
	for source, n := range m.near {
		if at.Sub(n.last) > m.away {
			delete(m.near, source)
		}
	}
	for id, source := range m.by {
		if m.near[source] == nil {
			delete(m.by, id)
		}
	}
}

// crowded: as much as comes to mind at once has come.
func (m *mind) crowded(now time.Time) bool {
	for len(m.told) > 0 && now.Sub(m.told[0]) >= atOnceIn {
		m.told = m.told[1:]
	}
	return len(m.told) >= atOnce
}
