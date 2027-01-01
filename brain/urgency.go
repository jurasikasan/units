package brain

import (
	"encoding/json"
	"time"
)

// Urgency is how soon an event calls for a reaction, as its sender claims it
// in data.urgency (CONTRACT §3.2): the sender knows a siren from a rustle,
// the mind decides what it does about it. An event that says nothing, or a
// word that is none of these, is at Normal: its channel's tick and attention
// say what becomes of it.
type Urgency int

const (
	// Low: waits for the next thought and starts none, whatever its channel.
	Low Urgency = iota - 1
	// Normal: as BRAIN_TICK and BRAIN_ATTENTION say of its channel.
	Normal
	// High: starts a thought, starts one in flight over; an act goes on.
	High
	// Critical: as High, waiting for no open phrase and no settling, and
	// cancels an act in flight.
	Critical
)

func (u Urgency) String() string {
	switch u {
	case Low:
		return "low"
	case High:
		return "high"
	case Critical:
		return "critical"
	}
	return "normal"
}

// parseUrgency reads data.urgency; said is whether it named one.
func parseUrgency(raw json.RawMessage) (u Urgency, said bool) {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return Normal, false
	}
	switch s {
	case "low":
		return Low, true
	case "normal":
		return Normal, true
	case "high":
		return High, true
	case "critical":
		return Critical, true
	}
	return Normal, false
}

// begunFor is how long a start is remembered for its recognition: a phrase
// may last far longer than BRAIN_MAX_WAIT.
const begunFor = 10 * time.Minute

// begun is an input whose start came and whose recognition has not.
type begun struct {
	at      time.Time
	urgency Urgency
	said    bool
	// passed: a thought an event at critical started is in flight, and this
	// input was open before it: it does not hold that thought.
	passed bool
	// speech: somebody is speaking.
	speech bool
}

// begin remembers a start for its recognition.
func (m *Mind) begin(key string, ev Event, now time.Time) {
	for k, b := range m.begun {
		if now.Sub(b.at) > begunFor {
			delete(m.begun, k)
		}
	}
	m.begun[key] = &begun{at: now, urgency: ev.Urgency, said: ev.UrgencySaid, speech: ev.InputType == "speech"}
}

// urgencyOf is an input's urgency once recognised: what its start had, that
// the recognition may raise and not lower. One with no start, its own.
func urgencyOf(ev Event, b *begun) Urgency {
	switch {
	case b == nil:
		return ev.Urgency
	case !ev.UrgencySaid:
		return b.urgency
	case !b.said && ev.Urgency < Normal:
		return Normal
	}
	return max(b.urgency, ev.Urgency)
}

// attentionOf is the level an input takes: its channel's (levelOf), raised or
// put aside by its own urgency. Low is next whatever the channel; high is at
// least reframe, critical interrupt. A seat takes no reframe.
func (m *Mind) attentionOf(channel, inputType string, u Urgency, pol *Policy) Level {
	l := levelOf(m.Cfg.Attention, channel, inputType, pol)
	switch u {
	case Low:
		return Next
	case Critical:
		return Interrupt
	case High:
		if pol == nil || !pol.Seat {
			l = max(l, Reframe)
		}
	}
	return l
}

// startsThought: an event of this channel and urgency starts a thought.
func (m *Mind) startsThought(channel string, u Urgency) bool {
	if u != Normal {
		return u > Normal
	}
	return !m.Cfg.Quiet[channel]
}

// starts: this percept starts a thought; one that does not waits for the next.
func (m *Mind) starts(p Percept) bool { return m.startsThought(p.Channel, p.Urgency) }

func critical(p Percept) bool { return p.Urgency == Critical }

// anyCritical: a percept at critical waits, buffered or carried.
func (m *Mind) anyCritical() bool { return m.bufs.Any(critical) || anyOf(m.carried, critical) }

func anyOf(ps []Percept, which func(Percept) bool) bool {
	for _, p := range ps {
		if which(p) {
			return true
		}
	}
	return false
}

// passOpen lets a thought an event at critical started go past every input
// open now: their ends do not hold it, or it would wait for the phrase it
// was not to wait for.
func (m *Mind) passOpen() {
	for _, b := range m.begun {
		b.passed = true
	}
	m.passed = m.triggers
	m.triggers = map[string]trigger{}
}

// unpass gives the inputs still open their hold back once that thought is
// over: the next thought is held by them as any.
func (m *Mind) unpass() {
	for _, b := range m.begun {
		b.passed = false
	}
	for k, tr := range m.passed {
		if m.now().Sub(tr.at) <= m.Cfg.MaxWait {
			m.triggers[k] = tr
		}
	}
	m.passed = nil
}

// overtake withdraws the thought in flight at once, for an event at critical:
// no hold, no judge. Nothing when no thought waits for its answer.
func (m *Mind) overtake() {
	if !m.att.overtake(m.now()) {
		return
	}
	m.heard = nil
	m.thoughtMu.Lock()
	if m.withdraw != nil {
		m.withdraw(errReframed)
	}
	m.thoughtMu.Unlock()
	m.Log.Info("thought overtaken: an event at critical came")
}
