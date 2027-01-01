package brain

import "errors"

// Falling asleep (UNIT-319, CONTRACT §2.5). Asleep, a body has one tool, to
// wake up, and a head asked with that alone wakes at once. So nothing is asked
// from what was before: the next thought is of what wakes it.

// errAsleep is why a thought in flight is withdrawn: the body it was to act
// with fell asleep.
var errAsleep = errors.New("the body fell asleep")

// fellAsleep ends what was going on: the row of acts, a thought not yet
// answered, what waits for a thought and what was still beginning. The stream
// is in order, so all that waits now is from before. A thought that is acting
// (it may be the one which fell asleep) is finished, and nothing goes on from it
// (slept), but an act that gives way is broken off. A realtime seat keeps its turn: there a person wakes it.
func (m *Mind) fellAsleep() {
	m.giveWayTo(func() string { return "you fell asleep" })
	if p := m.Policy(); m.live != nil || p != nil && p.Realtime {
		return
	}
	m.asleep, m.slept = true, true
	m.thoughtMu.Lock()
	if m.withdraw != nil {
		m.withdraw(errAsleep)
	}
	m.thoughtMu.Unlock()
	m.att.overtake(m.now()) // its answer may be in, and held
	waiting := append(m.carried, m.bufs.Take()...)
	m.letGo(waiting)
	m.carried, m.heard, m.passed = nil, nil, nil
	m.recognized = false
	m.buffered.Store(0)
	clear(m.opens)
	clear(m.triggers)
	m.row = row{max: m.row.max}
	m.Log.Info("still: the body fell asleep, waiting for what wakes it", "let_go", len(waiting))
}
