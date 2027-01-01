package brain

import (
	"strings"
	"time"
)

// Acts that give way (UNIT-324, CONTRACT §3.3): a tool may say of itself that
// what it does lasts and is broken off when somebody near speaks: reading a
// page, playing a tune. What the act is, the brain does not know; whether it
// gives way is in the tool's _meta, as the body lists it.

// GivesWay is the key in a tool's _meta; its value is true.
const GivesWay = "io.github.jurasikasan.units/gives-way"

// spokenFor is how long an act broken off by somebody's voice waits for their
// words before the row goes on from it: hearing's longest wait for words.
const spokenFor = 2 * time.Minute

// brokenOff is why an act that gives way is cancelled, in words for the model.
type brokenOff string

func (b brokenOff) Error() string        { return string(b) }
func (b brokenOff) Is(target error) bool { return target == errInterrupted }

// rising is an input that has begun and may yet break an act off.
type rising struct {
	why func() string
	// from is when it does, if its words have not come before.
	from time.Time
}

// breaksOff: an input an act that gives way gives way to. One that starts no
// thought does not: nobody would think of it after.
func (m *Mind) breaksOff(channel, inputType, from string, u Urgency) bool {
	if !m.startsThought(channel, u) {
		return false
	}
	if inputType == "speech" {
		return from == "" || from != m.ownVoice()
	}
	return u >= High
}

// ownVoice is how the brain's body is called where its voice is heard (space
// CONTRACT §4), or "" when its URL does not name it.
func (m *Mind) ownVoice() string {
	if m.Body == nil {
		return ""
	}
	if name := bodyName(strings.TrimSuffix(m.Body.URL, "/mcp")); name != "" {
		return "urn:body:" + name + ":"
	}
	return ""
}

// why tells in words what came; whole: somebody's speech, all of it. Told only
// when an act is broken off, so that nobody is named, or numbered, before.
func (m *Mind) why(inputType, from string, whole bool) func() string {
	return func() string { return m.cameOf(inputType, from, whole) }
}

func (m *Mind) cameOf(inputType, from string, whole bool) string {
	who := m.sources.Label(Percept{From: from, InputType: inputType})
	switch {
	case inputType != "speech" && who == "":
		return "something urgent happened"
	case inputType != "speech":
		return "something urgent came from " + who
	case who == "":
		who = "somebody"
	}
	if whole {
		return who + " spoke"
	}
	return who + " began to speak"
}

// rises takes the start of an input. Whether speech is a backchannel is known
// by its words only, so where there are backchannels it is waited for them, no
// longer than a start is believed.
func (m *Mind) rises(key string, ev Event, now time.Time) {
	from := now
	if ev.InputType == "speech" && ev.Urgency < High && m.Cfg.Backchannel.any() {
		from = now.Add(m.Cfg.MaxWait)
	}
	m.rising[key] = rising{why: m.why(ev.InputType, ev.From, false), from: from}
	m.giveWay()
}

// giveWay breaks off an act that gives way by what has begun meanwhile; what
// begins with nothing going on has nothing to break off.
func (m *Mind) giveWay() {
	if len(m.rising) == 0 {
		return
	}
	now := m.now()
	for key, r := range m.rising {
		if m.att.idle() {
			delete(m.rising, key)
		} else if !now.Before(r.from) && m.att.breakOff(r.why, false) {
			delete(m.rising, key)
			m.gaveWay(r.why())
		}
	}
}

// giveWayTo is giveWay to what is whole: an act that gives way and is chosen in
// the thought now in flight is not begun either.
func (m *Mind) giveWayTo(why func() string) {
	if m.att.breakOff(why, true) {
		m.gaveWay(why())
	}
}

func (m *Mind) gaveWay(why string) {
	m.Counts.Interrupted.Add(1)
	m.Log.Info("act broken off: it gives way", "why", why)
}

// speaking: somebody began to speak and their words have not come.
func (m *Mind) speaking() bool {
	now := m.now()
	for _, b := range m.begun {
		if b.speech && now.Sub(b.at) < spokenFor {
			return true
		}
	}
	return false
}

// idle: no thought is in flight, and at a realtime seat no act.
func (a *attention) idle() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.phase == phaseIdle
}

// breakOff cancels the act in flight if it gives way; false: there is none.
// keep: then the act this thought comes to, if it gives way, is not begun.
func (a *attention) breakOff(why func() string, keep bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.phase == phaseActing && a.cancelAct != nil && a.yields {
		a.cancelAct(brokenOff(why()))
		a.cancelAct = nil
		return true
	}
	if keep && a.phase != phaseIdle && a.gave == nil {
		a.gave = why
	}
	return false
}
