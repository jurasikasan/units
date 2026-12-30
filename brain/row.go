package brain

import (
	"github.com/openai/openai-go/v3"
)

// Acts in a row (UNIT-273, CONTRACT §2.5): under BRAIN_ACTS_IN_ROW over 1 an
// act's answer is news, and starts the next thought with nothing perceived.
// Everything here but still belongs to the loop; a thought is given its turn
// and gives back its act.

// SkipTurn is the body's tool for doing nothing on purpose: it ends a row.
const SkipTurn = "skip_turn"

// row is where the brain is in its acts.
type row struct {
	// from is the act whose answer waits to be gone on from; nil: none.
	from *Act
	// acts done since something new was perceived.
	acts int
	// last is the last act done on the body that was not a skip_turn, which
	// brings nothing about: what comes after may be its outcome.
	last *doneAct
	// spoke: it has spoken since a percept last started a thought.
	spoke bool
}

// turn is a thought's place in a row.
type turn struct {
	// from is the act it goes on from; nil: a percept started it.
	from *Act
	// nth is which act in the row this thought's would be, from 1; 0 when
	// the brain does not go on after an act.
	nth int
	// mute: it goes on, and has spoken already: the floor is the others'.
	mute bool
}

func (m *Mind) goesOn() bool { return m.Cfg.ActsInRow > 1 }

// nextTurn is the turn of a thought about to be made of ps. Percepts that
// start thoughts make it an ordinary one, whatever the act before it.
func (m *Mind) nextTurn(ps []Percept) turn {
	if !m.goesOn() {
		return turn{}
	}
	if anyOf(ps, m.news) {
		m.row.acts = 0
	}
	on := turn{from: m.row.from}
	m.row.from = nil
	if anyOf(ps, m.starts) {
		on.from, m.row.spoke = nil, false
	}
	on.nth, on.mute = m.row.acts+1, on.from != nil && m.row.spoke
	return on
}

// news: p starts thoughts and is not what the last act brought about, as far
// as time tells: what begins while the brain speaks may be its own voice come
// back; what begins during another act, or within BRAIN_MAX_WAIT after it, may
// be its outcome (the scene after look_around, a refusal). Such a percept
// starts a thought as any; it only does not begin the count of acts anew, or
// an act that brings a percept each time would go on for ever.
func (m *Mind) news(p Percept) bool {
	if !m.starts(p) {
		return false
	}
	a := m.row.last
	if a == nil || p.Started.Before(a.start) {
		return true
	}
	until := a.end
	if a.tool != Mouth {
		until = until.Add(m.Cfg.MaxWait)
	}
	return !p.Started.Before(until)
}

// rowAfter takes what a thought did: whether its act's answer starts the next.
func (m *Mind) rowAfter(on turn, act *Act, withdrawn bool) {
	if !m.goesOn() {
		return
	}
	if withdrawn { // not thought: what it went on from, if anything, still waits
		m.row.from = on.from
		return
	}
	if act == nil || act.Name == SkipTurn {
		return
	}
	m.row.acts++
	if act.Traceparent != "" {
		m.row.last = actDone(act)
	}
	if act.Name == Mouth && !act.IsError {
		m.row.spoke = true
	}
	if act.Interrupted || actDone(act).partial {
		return // somebody cut in: what they say starts the next thought
	}
	if m.row.acts >= m.Cfg.ActsInRow {
		m.Counts.RowsBounded.Add(1)
		m.Log.Info("still: acts in a row with nothing new perceived, waiting for a percept", "acts", m.row.acts)
		return
	}
	m.row.from = act
	if !m.bufs.Any(m.starts) {
		m.lastEvent = m.now()
	}
}

// still ends a row before the model is asked: nothing is left to go on from,
// and the percepts of quiet channels the thought took go back to wait.
func (m *Mind) still(why string, on *turn) {
	m.Log.Info("still: "+why, "acts", on.nth-1, "after", on.from.Name)
	on.from = nil
}

// attrs are a turn's in the thought's log line.
func (t turn) attrs() []any {
	if t.nth == 0 {
		return nil
	}
	return []any{"row", t.nth, "went_on", t.from != nil}
}

// tell adds a turn to a thought's passport (§2.8).
func (t turn) tell(data map[string]any) {
	if t.nth > 0 {
		data["row"], data["went_on"] = t.nth, t.from != nil
	}
}

// endsWith: the brain's last entry recalled is the answer to callID, so the
// request ends with it.
func endsWith(es []Entry, self, callID string) bool {
	for i := len(es) - 1; i >= 0; i-- {
		if es[i].Kind == "create" && es[i].Sender == self {
			return resultFor(es, i, callID, self) != nil
		}
	}
	return false
}

// without is tools with the one of this name left out.
func without(tools []openai.ChatCompletionToolUnionParam, name string) []openai.ChatCompletionToolUnionParam {
	var out []openai.ChatCompletionToolUnionParam
	for _, t := range tools {
		if t.OfFunction == nil || t.OfFunction.Function.Name != name {
			out = append(out, t)
		}
	}
	return out
}
