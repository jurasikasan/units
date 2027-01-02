package brain

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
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
	// max is acts_in_row as it is now, the policy's or the spec's; 1 or
	// less: an act's answer starts nothing.
	max int
	// from is the act whose answer waits to be gone on from; nil: none.
	from *Act
	// acts done since something new was perceived.
	acts int
	// done are the last acts done on the body, doneKept at most, but
	// skip_turn, which brings nothing about: what comes after may be their
	// outcome.
	done []*doneAct
	// doubted are the sources, by channel, a percept of which may have been
	// an outcome and was taken for news.
	doubted map[string]bool
	// spoke: it has spoken since a percept last started a thought.
	spoke bool
	// owes: somebody spoke, and since then it has neither spoken, nor skipped
	// its turn, nor had a last act to do one of the two with.
	owes bool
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
	// last: the row ends with this act and it owes an answer: it may speak or
	// skip its turn, no more.
	last bool
	// owes: somebody who spoke waits for an answer.
	owes bool
	// first, when set, tells the tools that are not for before the answer:
	// those that give way.
	first func(tool string) bool
	// putOff: such a tool was called and refused: what it then does instead,
	// skip_turn too, is gone on from.
	putOff bool
	// bare: it goes on with nothing perceived at all, not even by a quiet
	// channel.
	bare bool
	// owing are the events of who waits, those of thoughts before it too.
	owing []Ref
	// missed is how many percepts were let go unthought since the last thought
	// that was answered; the thought sets it to 0 when it is.
	missed int
	// wrote is the seqs of the entries the thought wrote.
	wrote []int64
}

func (m *Mind) goesOn() bool { return m.row.max > 1 }

// readRow takes acts_in_row as the policy has it now, else the spec's: the
// loop reads it once a turn. Turned off, the row is let go.
func (m *Mind) readRow() {
	n := m.Cfg.ActsInRow
	if p := m.Policy(); p != nil && p.ActsInRow != nil {
		n = *p.ActsInRow
	}
	if n <= 1 {
		m.row = row{}
	}
	m.row.max = n
}

// nextTurn is the turn of a thought about to be made of ps. Percepts that
// start thoughts make it an ordinary one, whatever the act before it.
func (m *Mind) nextTurn(ps []Percept) turn {
	if !m.goesOn() {
		return turn{}
	}
	if m.begins(ps) {
		m.row.acts = 0
	}
	on := turn{from: m.row.from}
	m.row.from = nil
	if anyOf(ps, m.starts) {
		on.from, m.row.spoke = nil, false
	}
	for _, p := range ps {
		if p.InputType == "speech" && !p.IsState && m.starts(p) {
			m.row.owes = true
			m.owed = append(withoutRefs(m.owed, []Ref{p.Ref}), p.Ref)
		}
	}
	if over := len(m.owed) - m.Cfg.BufferMax; over > 0 && m.Cfg.BufferMax > 0 { // no more than could wait
		m.done(m.owed[:over]...)
		m.owed = m.owed[over:]
	}
	on.owing = slices.Clone(m.owed)
	on.nth, on.mute = m.row.acts+1, on.from != nil && m.row.spoke
	on.owes = m.row.owes
	on.last = on.owes && on.nth >= m.row.max
	on.bare = on.from != nil && len(ps) == 0
	return on
}

// answeredOwed: nobody waits for an answer any more, or never will have it, and
// what they said is done with. Not while a thought of it is in flight.
func (m *Mind) answeredOwed() {
	if !m.row.owes && len(m.owed) > 0 {
		m.done(m.owed...)
		m.owed = nil
	}
}

func withoutRefs(refs, those []Ref) []Ref {
	return slices.DeleteFunc(refs, func(r Ref) bool { return slices.Contains(those, r) })
}

// brought: whether an act may have brought a percept about.
type brought int

const (
	notBrought    brought = iota // it is news
	maybeBrought                 // it may be either
	surelyBrought                // it is the act's outcome
)

// doneKept is how many acts done a percept is held against: one that comes
// late began, maybe, within reach of an act before the last.
const doneKept = 8

// begins: ps begin the count of acts anew: one of them starts thoughts and is
// news. One that may be either is news the first time its source tells one,
// and an outcome from then on until something is news for certain: better a few
// calls too many than somebody left unanswered, and a loop still ends.
func (m *Mind) begins(ps []Percept) bool {
	certain, fresh := false, false
	var doubted []string
	for _, p := range ps {
		if !m.starts(p) {
			continue
		}
		switch m.brought(p) {
		case notBrought:
			certain = true
		case maybeBrought:
			doubted = append(doubted, p.Channel+"\x00"+p.From)
		}
	}
	if certain || m.row.doubted == nil {
		m.row.doubted = map[string]bool{}
	}
	for _, key := range doubted {
		fresh = fresh || !m.row.doubted[key]
		m.row.doubted[key] = true
	}
	return certain || fresh
}

// brought is the most any of the last acts may have to do with p. An act
// reaches what begins while it is done and within BRAIN_MAX_WAIT after it; a
// phrase only what begins while it is said. A sense stamps to the millisecond:
// what comes in the act's first one is not before it.
func (m *Mind) brought(p Percept) brought {
	most := notBrought
	for _, a := range m.row.done {
		until := a.end
		if a.tool != Mouth {
			until = until.Add(m.Cfg.MaxWait)
		}
		if !p.Started.Before(a.start.Truncate(time.Millisecond)) && p.Started.Before(until) {
			most = max(most, a.brings(p))
		}
	}
	return most
}

// brings: whether p, within a's reach in time, is what a brought, by what it
// is and who tells it (body CONTRACT §2.8, space CONTRACT §3, §6.5):
//   - words said (not a state) are somebody's: news, but for a phrase, whose
//     own voice may come back;
//   - what a held thing shows (its state, with no visit, which what lies in a
//     place has) is news, but for an act through that same thing;
//   - an act of the body itself brings the states of the place (look_around)
//     and the place's own word (a refusal).
func (a *doneAct) brings(p Percept) brought {
	thing, _, through := strings.Cut(a.tool, "__")
	switch {
	case p.InputType == "speech" && !p.IsState:
		if a.tool == Mouth {
			return maybeBrought
		}
		return notBrought
	case p.IsState && p.Visit == "" && strings.HasPrefix(p.From, "urn:thing:"):
		if through && p.From == "urn:thing:"+thing+":" {
			return maybeBrought
		}
		return notBrought
	case a.tool == Mouth || through:
		return maybeBrought
	case p.IsState || strings.HasPrefix(p.From, "urn:space:"):
		return surelyBrought
	}
	return maybeBrought
}

// sameAct: the same call with the same answer.
func sameAct(a, b *Act) bool {
	if a.Name != b.Name || a.Result != b.Result || a.IsError != b.IsError {
		return false
	}
	var x, y any
	if json.Unmarshal(a.Args, &x) != nil || json.Unmarshal(b.Args, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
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
	if on.last || act == nil && on.putOff || act != nil && act.Name == SkipTurn {
		m.row.owes = false
	}
	if act == nil || act.Name == SkipTurn && !on.putOff {
		return
	}
	m.row.acts++
	if act.Traceparent != "" {
		m.row.done = append(m.row.done, actDone(act))
		m.row.done = m.row.done[max(0, len(m.row.done)-doneKept):]
	}
	if act.Name == Mouth && !act.IsError {
		m.row.spoke, m.row.owes = true, false
	}
	if act.Interrupted && !act.GivesWay || actDone(act).partial {
		return // somebody cut in: what they say starts the next thought
	}
	// One that gave way may have given way to a noise: then the row goes on
	// from it.
	if m.row.acts >= m.row.max {
		m.Counts.RowsBounded.Add(1)
		m.Log.Info("still: acts in a row with nothing new perceived, waiting for a percept", "acts", m.row.acts)
		return
	}
	if on.bare && sameAct(on.from, act) && m.row.owes {
		m.Log.Info("the same act answered the same: one act is left, to answer who spoke", "acts", m.row.acts, "after", act.Name)
		m.row.acts = m.row.max - 1
	} else if on.bare && sameAct(on.from, act) {
		m.Counts.RowsRepeated.Add(1)
		m.Log.Info("still: the same act answered the same, waiting for a percept", "acts", m.row.acts, "after", act.Name)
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

// offered is what of the body's tools the thought is offered. A body with no
// mouth cannot answer whoever spoke, and its last act is as any.
func (t *turn) offered(tools []openai.ChatCompletionToolUnionParam) []openai.ChatCompletionToolUnionParam {
	if t.last = t.last && offers(tools, Mouth); t.last {
		return slices.DeleteFunc(slices.Clone(tools), func(tl openai.ChatCompletionToolUnionParam) bool {
			return tl.OfFunction == nil || tl.OfFunction.Function.Name != Mouth && tl.OfFunction.Function.Name != SkipTurn
		})
	}
	if t.mute {
		return without(tools, Mouth)
	}
	return tools
}

// answersFirst has what gives way wait for the answer to who spoke: begun
// before it, it would leave them unanswered for as long as it lasts, and only a
// new voice would break it off. The list of tools stays as it is, for a prefix
// cache. A person at a seat knows what they do; a body with no mouth cannot answer.
func (t *turn) answersFirst(b *Body, pol *Policy, tools []openai.ChatCompletionToolUnionParam) {
	if t.owes && !t.last && b != nil && !pol.Seat && offers(tools, Mouth) {
		t.first = b.GivesWay
	}
}

// withholds: a tool of this name was kept from the thought.
func (t turn) withholds(name string) bool {
	return t.mute && name == Mouth || t.owed(name)
}

// owed: a tool of this name is not for now, as who spoke waits for an answer.
func (t turn) owed(name string) bool {
	return t.last && name != Mouth && name != SkipTurn || t.first != nil && t.first(name)
}

// refusal is a call that is not for now, as who spoke waits for an answer, and
// the answer it gets: for the model to choose again, told nowhere else. after:
// the call may be made again once they have been answered.
func refusal(a Answer, tools []openai.ChatCompletionToolUnionParam, after bool) []openai.ChatCompletionMessageParamUnion {
	call := a.Calls[0]
	id := call.ID
	if id == "" {
		id = "call_" + uuid.NewString()
	}
	msg := openai.ChatCompletionAssistantMessageParam{ToolCalls: []openai.ChatCompletionMessageToolCallUnionParam{{
		OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{ID: id,
			Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{Name: call.Function.Name, Arguments: call.Function.Arguments}}}}}
	if json.Unmarshal([]byte(call.Function.Arguments), &map[string]any{}) != nil { // some doors refuse a call that is no JSON
		msg.ToolCalls[0].OfFunction.Function.Arguments = "{}"
	}
	if a.Text != "" {
		msg.Content.OfString = openai.String(a.Text)
	}
	may := "Call " + Mouth + " to answer"
	if offers(tools, SkipTurn) {
		may += ", or " + SkipTurn + " to say nothing"
	}
	may += "."
	why := "it is not available now"
	if after {
		why = "it takes long"
		may += " After that you can call " + call.Function.Name + "."
	}
	return []openai.ChatCompletionMessageParamUnion{{OfAssistant: &msg},
		openai.ToolMessage("error: "+call.Function.Name+" was not done: "+why+". Who spoke to you is still waiting for an answer. "+may, id)}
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
