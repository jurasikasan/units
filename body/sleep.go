package body

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode"
)

// Sleep (CONTRACT §2.10): a state that means something to the body itself.
// Asleep, its percepts do not reach its stream, so its head is asked nothing
// and remembers nothing, and it does nothing but wake up.

const (
	fellAsleep = "body.fell-asleep"
	woke       = "body.woke"
)

// Who put a body to sleep, and what woke it.
const (
	byItself = "itself" // its head, by its act
	byHost   = "host"   // whoever runs the host, over HTTP
	byWords  = "words"  // one of its wake words, said aloud by somebody else
	byHand   = "hand"   // a thing given to it or taken from it
	byThing  = "thing"  // what a held thing shows
)

// wakeUp is the one act of a sleeper; asleepWords begins what others see.
const (
	wakeUp      = "wake_up"
	asleepWords = "asleep"
)

var errAsleep = errors.New("asleep: you are asleep and can do nothing but wake_up")

// waking is what woke a body: by, one of the above; who or what did it, as a
// percept names a source; and why, words that end "You wake up: …".
type waking struct{ by, source, why string }

// CheckSleep is how a sleeper is seen: that it is asleep, for everybody, and
// how, when that was said.
func CheckSleep(how string) (string, error) {
	how = strings.Join(strings.Fields(how), " ")
	if n := len(asleepWords); len(how) >= n && strings.EqualFold(how[:n], asleepWords) && (len(how) == n || strings.ContainsAny(how[n:n+1], " ,.;:")) {
		how = strings.TrimLeft(how[n:], " ,.;:") // said already
	}
	if how = strings.TrimRight(how, ". "); how == "" {
		return asleepWords, nil
	}
	return CheckState(asleepWords + ", " + how)
}

// asleep is whether the body sleeps now.
func (b *Body) asleep() bool {
	s := b.State()
	return s != nil && s.Asleep
}

// FallAsleep puts the body to sleep, seen as text (CheckSleep) says; one
// asleep already sleeps on as it was.
func (b *Body) FallAsleep(ctx context.Context, text, by string) *State {
	b.stateLock.Lock()
	defer b.stateLock.Unlock()
	b.handsMu.Lock()
	if b.state != nil && b.state.Asleep {
		defer b.handsMu.Unlock()
		return b.state
	}
	was, now := b.become(text, true)
	b.handsMu.Unlock()
	b.record(ctx, stateChanged, map[string]any{"state": now, "was": was})
	b.record(ctx, fellAsleep, map[string]any{"since": now.Since, "by": by})
	b.Log.Info("sleep: fell asleep", "by", by, "state", text)
	return now
}

// Wake wakes the body; false: it was awake.
func (b *Body) Wake(ctx context.Context, w waking) bool {
	b.stateLock.Lock()
	defer b.stateLock.Unlock()
	b.handsMu.Lock()
	told := b.wakes(w)
	b.handsMu.Unlock()
	if told == nil {
		return false
	}
	told(ctx)
	return true
}

// wakes ends a sleep, with what its own sense is to be told of it; what it
// gives back puts it on the stream, nil when the body was awake. Under
// stateLock and handsMu; what it gives back is called without the second.
func (b *Body) wakes(w waking) func(context.Context) {
	if b.state == nil || !b.state.Asleep {
		return nil
	}
	slept := time.Since(b.state.Since)
	words := "You wake up by yourself."
	if w.by != byItself {
		words = "You wake up."
	}
	if w.why != "" {
		words = "You wake up: " + w.why + "."
	}
	words += " You slept for " + howLong(slept) + "; what went on around you meanwhile you do not know."
	was, _ := b.become("", false, change{What: "description", Words: words})
	return func(ctx context.Context) {
		b.record(ctx, stateChanged, map[string]any{"state": nil, "was": was})
		data := map[string]any{"since": was.Since, "by": w.by, "text": words}
		if w.source != "" {
			data["source"] = w.source
		}
		b.record(ctx, woke, data)
		b.Log.Info("sleep: woke", "by", w.by, "source", w.source, "slept_ms", slept.Milliseconds())
	}
}

// reaches is whether a sense's event goes on to the body's stream. Awake, all
// do. Asleep, a percept does only when it wakes the body, which it then has
// done: one of its wake words said by somebody else, or what a thing in its
// hands shows. What is no percept (a session closed, what is so now) does.
func (b *Body) reaches(ctx context.Context, typ, data string) bool {
	over := strings.HasSuffix(typ, ".recognition-complete")
	if !over && !strings.HasSuffix(typ, ".start-of-input") || !b.asleep() {
		return true
	}
	if !over {
		return false
	}
	var d struct {
		Text    string `json:"text"`
		Source  string `json:"source"`
		IsState bool   `json:"is_state"`
	}
	_ = json.Unmarshal([]byte(data), &d)
	switch typ {
	case endOfSpeech:
		said := b.calledBy(d.Text)
		if said == "" || d.IsState || b.ownVoice(d.Source) {
			return false
		}
		b.Wake(ctx, waking{by: byWords, source: d.Source, why: fmt.Sprintf("%s said “%s”", nameOf(d.Source), said)})
		return true
	case "sightrecog.recognition-complete":
		id := b.heldAs(d.Source)
		if id == "" {
			return false
		}
		b.Wake(ctx, waking{by: byThing, source: d.Source, why: "the " + id + " in your hand shows something"})
		return true
	}
	return false
}

// heldAs is the id of the thing in the body's hands a source names, or "".
func (b *Body) heldAs(source string) string {
	id := strings.TrimSuffix(strings.TrimPrefix(source, "urn:thing:"), ":")
	b.handsMu.Lock()
	defer b.handsMu.Unlock()
	if source != ThingURN(id) || b.held[id] == nil {
		return ""
	}
	return id
}

// maxWakeWords bounds a spec's list: every phrase heard asleep is held to it.
const maxWakeWords = 64

// CheckWakeWords refuses a wake word nothing said could match.
func CheckWakeWords(words []string) error {
	if len(words) > maxWakeWords {
		return fmt.Errorf("wake_words: %d, %d at most", len(words), maxWakeWords)
	}
	for _, w := range words {
		if len(wordsOf(w, true)) == 0 {
			return fmt.Errorf("wake_words: %q has no letter or digit", w)
		}
	}
	return nil
}

// calledBy is the part of text that is one of the body's wake words, "" when
// none is: whole words, whatever their case, '*' any run of letters.
func (b *Body) calledBy(text string) string {
	wake := b.Cfg.WakeWords
	if wake == nil {
		wake = []string{b.Cfg.Name}
	}
	said := wordsOf(text, false)
	for _, w := range wake {
		want := wordsOf(w, true)
		if len(want) == 0 {
			continue
		}
		for i := 0; i+len(want) <= len(said); i++ {
			if matches(want, said[i:]) {
				return strings.Join(said[i:i+len(want)], " ")
			}
		}
	}
	return ""
}

func matches(want, said []string) bool {
	for i, w := range want {
		// Of what wordsOf leaves only '*' is special to Match.
		if ok, _ := path.Match(strings.ToLower(w), strings.ToLower(said[i])); !ok {
			return false
		}
	}
	return true
}

// wordsOf is text's runs of letters and digits, and of '*' in a pattern.
func wordsOf(text string, pattern bool) []string {
	return strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && (!pattern || r != '*')
	})
}

// nameOf is a source as it is called in words: the last part of its name.
func nameOf(source string) string {
	s := strings.TrimRight(source, ":/.")
	if i := strings.LastIndexByte(s, ':'); i >= 0 && i+1 < len(s) {
		return s[i+1:]
	}
	return "somebody"
}

// howLong is a length of time in words, to the minute.
func howLong(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	switch {
	case d < time.Minute:
		return "less than a minute"
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m%60 == 0:
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}
