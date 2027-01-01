package body

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// What the body is doing now, in words, as others see it (CONTRACT §2.9): a
// fact about the body, said by its head or by whoever runs the host. The body
// reads nothing in the words; that it is asleep is beside them (sleep.go).

const stateChanged = "body.state-changed"

// maxState bounds a state's words: they are told to whoever looks, each time
// they change, and to the one whose body it is before each thought.
const maxState = 200

// State is what the body is doing, and since when.
type State struct {
	Text  string    `json:"text"`
	Since time.Time `json:"since"`
	// Asleep: it means it to the body too (sleep.go), and to machines.
	Asleep bool `json:"asleep,omitempty"`
}

// CheckState is a state's words as they are kept: on one line, with no full
// stop, for whoever tells them puts them in a sentence of its own.
func CheckState(text string) (string, error) {
	text = strings.TrimRight(strings.Join(strings.Fields(text), " "), ". ")
	if n := utf8.RuneCountInString(text); n > maxState {
		return "", fmt.Errorf("bad_argument: text: %d characters, %d at most: what the body is doing, in a few words", n, maxState)
	}
	return text, nil
}

// State is what the body is doing now; nil: nothing is said of it.
func (b *Body) State() *State {
	b.handsMu.Lock()
	defer b.handsMu.Unlock()
	return b.state
}

// SetState says what the body is doing from now on, text as CheckState keeps
// it; empty: nothing. The same again changes nothing. One asleep is asleep
// until it wakes: errAsleep.
func (b *Body) SetState(ctx context.Context, text string) (*State, error) {
	b.stateLock.Lock() // its changes stand on the stream in the order they were made
	defer b.stateLock.Unlock()
	b.handsMu.Lock()
	was := b.state
	if was != nil && was.Asleep {
		b.handsMu.Unlock()
		return was, errAsleep
	}
	if was == nil && text == "" || was != nil && was.Text == text {
		b.handsMu.Unlock()
		return was, nil
	}
	was, now := b.become(text, false)
	b.handsMu.Unlock()
	b.record(ctx, stateChanged, map[string]any{"state": now, "was": was})
	return now, nil
}

// become puts another state in the place of the one there was, and has the
// body's own sense told, with cs. Under stateLock and handsMu.
func (b *Body) become(text string, asleep bool, cs ...change) (was, now *State) {
	if text != "" {
		now = &State{Text: text, Since: time.Now().UTC().Truncate(time.Millisecond), Asleep: asleep}
	}
	was, b.state = b.state, now
	b.changed(cs...)
	return was, now
}
