package body

import (
	"context"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Waiting for a pause (UNIT-295, CONTRACT §2.3): a phrase called while
// somebody else is speaking waits, on a body with barge_in and a PauseWait,
// for their input to end and a short pause after it, instead of being lost
// whole.

// The pause: pauseMin and a random part, so that two who wait for the same
// one do not begin together. The random part is up to pauseSpread, twice as
// much after each time they did all the same, up to pauseSpreadMax.
const (
	pauseMin       = 300 * time.Millisecond
	pauseSpread    = time.Second
	pauseSpreadMax = 4 * time.Second
)

// openInput is another's speech input open on the ear.
type openInput struct {
	source string
	since  time.Time
}

// turn is one phrase's wait for a pause: one bound for all of it.
type turn struct {
	wait   time.Duration // 0: it does not wait
	until  time.Time
	spread time.Duration
	again  bool     // it began over another and nothing of it went out: a pause first, whoever speaks now
	who    []string // who was speaking when last somebody was
}

func (b *Body) newTurn() *turn {
	t := &turn{spread: pauseSpread}
	if b.Cfg.BargeIn && b.Cfg.PauseWait > 0 {
		t.wait, t.until = b.Cfg.PauseWait, time.Now().Add(b.Cfg.PauseWait)
	}
	return t
}

// collided is the phrase cut before anything of it went out: whether it may
// wait again.
func (t *turn) collided() bool {
	t.again = true
	t.spread = min(2*t.spread, pauseSpreadMax)
	return time.Now().Before(t.until)
}

func (t *turn) pause() time.Duration { return pauseMin + rand.N(t.spread) }

// ssrc is a source that is only a number on the line, no one's name.
var ssrc = regexp.MustCompile(`^[0-9a-f]{8}$`)

// noPause is why the phrase was not said, in plain words.
func (t *turn) noPause() string {
	var names []string
	for _, s := range t.who {
		if s = strings.TrimRight(s, ":/."); s == "" || ssrc.MatchString(s) {
			s = "somebody"
		}
		if !slices.Contains(names, s) {
			names = append(names, s)
		}
	}
	slices.Sort(names)
	who, was := strings.Join(names, " and "), " was"
	if who == "" {
		who = "somebody"
	}
	if len(names) > 1 {
		was = " were"
	}
	return "not said, nobody heard it: " + who + was + " speaking, and no pause came in " + t.wait.String()
}

// inputs is who is speaking now, by their inputs open on the ear; what is
// closed when one opens or ends; and when the first of them is forgotten.
func (b *Body) inputs() (who []string, changed <-chan struct{}, forget time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.turned == nil {
		b.turned = make(chan struct{})
	}
	bound := b.inputBound()
	forget = bound
	for id, in := range b.talking {
		left := bound - time.Since(in.since)
		if left < 0 {
			delete(b.talking, id)
			continue
		}
		who = append(who, in.source)
		forget = min(forget, left)
	}
	return who, b.turned, forget
}

// inputsTurned tells who waits that an input opened or ended; b.mu is held.
func (b *Body) inputsTurned() {
	if b.turned != nil {
		close(b.turned)
		b.turned = nil
	}
}

// awaitPause waits until nobody has been speaking for a pause. "" is that
// it came, or that the bound did with nobody speaking; else the phrase's
// completion_cause: barge-in, no pause in time; cancelled, by its caller or
// with the body let go.
func (b *Body) awaitPause(ctx context.Context, t *turn) string {
	b.handsMu.Lock()
	life := b.lifeCtx
	b.handsMu.Unlock()
	if life == nil {
		life = context.Background()
	}
	began := time.Now()
	b.Log.Info("mouth: waits for a pause", "at_most_ms", time.Until(t.until).Milliseconds())
	bound := time.NewTimer(time.Until(t.until))
	defer bound.Stop()
	for {
		who, changed, forget := b.inputs()
		next := forget + time.Millisecond
		if len(who) > 0 {
			t.who = who
		} else {
			next = t.pause()
		}
		timer := time.NewTimer(next)
		select {
		case <-changed:
			timer.Stop()
			continue
		case <-timer.C:
			if len(who) > 0 {
				continue // an input whose end never came is forgotten
			}
		case <-bound.C:
			timer.Stop()
			if len(who) > 0 {
				b.Log.Info("mouth: no pause in time, the phrase is not said", "speaking", who, "waited_ms", time.Since(began).Milliseconds())
				return "barge-in"
			}
		case <-ctx.Done():
			timer.Stop()
			b.Log.Info("mouth: the phrase was cancelled while it waited for a pause")
			return "cancelled"
		case <-life.Done():
			timer.Stop()
			b.Log.Info("mouth: the body is let go while a phrase waited for a pause")
			return "cancelled"
		}
		b.Log.Info("mouth: a pause", "waited_ms", time.Since(began).Milliseconds())
		return ""
	}
}
