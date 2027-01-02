package brain

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
)

// What the brain has read and not yet done with stays pending in its group on
// the stream (UNIT-322, CONTRACT §2.1): a brain that stops, however it does, is
// given it again. So the buffers outlive a restart with nothing kept beside them.
//
// An event is done with when nothing will come of it any more: it was dropped,
// or what it was thought about is in, before any of it is acted. Killed in the
// middle of an act the brain does not do it twice. Whoever spoke, when it
// goes on after an act, is done with once answered (row.go).

// Ref is where on a stream an event was read.
type Ref struct{ Stream, ID string }

// Acks takes the events that are done with.
type Acks interface {
	// Done takes note of them; they are acknowledged soon.
	Done(refs ...Ref)
	// Flush has all noted acknowledged before it returns, or says why not.
	Flush(ctx context.Context) error
}

// Ledger acknowledges on the brain's group. What could not be acknowledged is
// tried again.
type Ledger struct {
	Client *redis.Client
	Group  string
	Log    *slog.Logger

	mu   sync.Mutex
	done map[string][]string // by stream
	wake chan struct{}
	// one flush at a time: a second waits for what the first took.
	flushing sync.Mutex
}

// NewLedger is a ledger of one group.
func NewLedger(c *redis.Client, group string, log *slog.Logger) *Ledger {
	return &Ledger{Client: c, Group: group, Log: log, done: map[string][]string{}, wake: make(chan struct{}, 1)}
}

// Done implements Acks.
func (l *Ledger) Done(refs ...Ref) {
	l.mu.Lock()
	for _, r := range refs {
		if r.Stream != "" {
			l.done[r.Stream] = append(l.done[r.Stream], r.ID)
		}
	}
	l.mu.Unlock()
	poke(l.wake)
}

// Flush implements Acks.
func (l *Ledger) Flush(ctx context.Context) error {
	l.flushing.Lock()
	defer l.flushing.Unlock()
	l.mu.Lock()
	done := l.done
	l.done = map[string][]string{}
	l.mu.Unlock()
	var failed error
	for stream, ids := range done {
		if err := l.Client.XAck(ctx, stream, l.Group, ids...).Err(); err != nil {
			failed = err
			l.mu.Lock()
			l.done[stream] = append(l.done[stream], ids...)
			l.mu.Unlock()
		}
	}
	return failed
}

// Run acknowledges what is noted as it comes, until ctx ends.
func (l *Ledger) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.wake:
		}
		if err := l.flushSoon(ctx); err != nil && ctx.Err() == nil {
			l.Log.Warn("streams: ack failed, trying again", "err", err.Error())
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
				poke(l.wake)
			}
		}
	}
}

// flushSoon is a Flush that outlives ctx, and takes a second at most.
func (l *Ledger) flushSoon(ctx context.Context) error {
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	return l.Flush(actx)
}

// done tells the ledger, when there is one, what is done with.
func (m *Mind) done(refs ...Ref) {
	if m.Acks != nil && len(refs) > 0 {
		m.Acks.Done(refs...)
	}
}

// doneNow is done, and waits until it is so: before an act.
func (m *Mind) doneNow(ctx context.Context, refs ...Ref) {
	if m.Acks == nil {
		return
	}
	m.Acks.Done(refs...)
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	if err := m.Acks.Flush(actx); err != nil {
		m.Log.Warn("streams: not acknowledged before the act, trying again beside it", "err", err.Error())
	}
}

func refsOf(ps []Percept) []Ref {
	out := make([]Ref, len(ps))
	for i, p := range ps {
		out[i] = p.Ref
	}
	return out
}
