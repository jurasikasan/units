package body

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

// A phrase whose speaking died under it (UNIT-293, CONTRACT §2.3): nobody
// will report its end, so while one is being said the body asks speaking,
// every SenseCheck, whether it still has the session. How long a phrase takes,
// its synthesis too, says nothing of that: speaking answers all the while.

const (
	// voiceSilent is how many times running speaking may leave the question
	// unanswered before the phrase is given up.
	voiceSilent = 3
	// lastWord is how long a phrase found lost waits for its speak-complete
	// all the same: it may have been reported and still be on its way.
	lastWord = time.Second
)

// voiceWatch is the watch over one phrase; only the loop that waits for the
// phrase touches it.
type voiceWatch struct {
	b       *Body
	session string
	tick    *time.Ticker
	asking  bool
	due     bool // the next question's time came while one waited
	answers chan error
	silent  int              // questions running that got no answer
	over    <-chan time.Time // set once it is lost
	why     string
}

func (b *Body) watchVoice(session string) *voiceWatch {
	return &voiceWatch{b: b, session: session, tick: time.NewTicker(b.Cfg.SenseCheck), answers: make(chan error, 1)}
}

func (v *voiceWatch) stop() { v.tick.Stop() }

// ask puts the question, one at a time: an append to no request, which
// changes nothing. Speaking that has the session refuses it as not_open, one
// that has not as unknown_session.
func (v *voiceWatch) ask() {
	if v.over != nil {
		return
	}
	if v.asking {
		v.due = true
		return
	}
	v.asking = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), checkWait)
		defer cancel()
		v.answers <- v.b.speaking.Call(ctx, "append",
			map[string]any{"session_id": v.session, "request_id": "", "text": "", "more": true}, "", nil)
	}()
}

// answered takes the answer to the question, or that none came; one whose time
// came meanwhile is put now.
func (v *voiceWatch) answered(err error) {
	v.asking = false
	v.heard(err)
	if v.due {
		v.due = false
		v.ask()
	}
}

// heard takes what speaking answered, to the question or to anything else
// said of the phrase.
func (v *voiceWatch) heard(err error) {
	switch {
	case v.over != nil:
	case IsCode(err, "unknown_session"):
		v.lost("it no longer has the session")
	case answer(err):
		v.silent = 0
	default:
		if v.silent++; v.silent >= voiceSilent {
			v.lost("it does not answer")
		}
	}
}

// answer is whether err is something speaking said. A JSON-RPC error is, when
// it is about the call (no such tool, bad params); the SDK makes one of a
// broken connection too, which is not.
func answer(err error) bool {
	var refused *ToolError
	var wire *jsonrpc.Error
	return err == nil || errors.As(err, &refused) ||
		(errors.As(err, &wire) && (wire.Code == jsonrpc.CodeMethodNotFound || wire.Code == jsonrpc.CodeInvalidParams))
}

func (v *voiceWatch) lost(why string) {
	v.why = why
	v.over = time.After(lastWord)
}

// voiceLost gives the phrase up: those told in words that it began are told
// its end, and the act's error says what of it is known to have been spoken.
// The session is let be: the next phrase asks for it, and finds it gone, or,
// where speaking was only out of reach, still there with this phrase before it.
func (b *Body) voiceLost(session, requestID, why string) error {
	said := b.wordsLost(session, requestID, time.Now())
	b.Log.Warn("mouth: speaking is gone in the middle of a phrase", "session", session, "request_id", requestID, "why", why, "spoken", said)
	return fmt.Errorf("speaking: gone in the middle of the phrase (%s); known to have been spoken: %q", why, said)
}
