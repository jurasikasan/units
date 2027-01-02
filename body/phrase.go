package body

import (
	"context"
	"errors"
	"sync"
	"time"
	"unicode"
)

// A phrase that grows (UNIT-242): speak_aloud's text in pieces, as a head
// that streams its model's answer has it. The calls of one phrase carry the
// same _meta.phrase id; the first opens it, those with more feed it, the one
// without more closes it and is answered once it is spoken. The phrase is one
// act: it takes the body's one-act turn when its turn comes, and calls under
// its id do not wait for it — what they bring is kept until speaking has the
// phrase.

// phraseMeta is a call's _meta.phrase.
type phraseMeta struct {
	ID   string
	More bool
	// Stop closes the phrase and stops it, as a cancelled call does: for a
	// head that has no call of the phrase in flight when it wants it stopped.
	Stop bool
}

// metaPhrase reads _meta.phrase from a call; ok false when there is none.
func metaPhrase(meta map[string]any) (phraseMeta, bool) {
	m, _ := meta["phrase"].(map[string]any)
	if m == nil {
		return phraseMeta{}, false
	}
	id, _ := m["id"].(string)
	if id == "" {
		return phraseMeta{}, false
	}
	more, _ := m["more"].(bool)
	stop, _ := m["stop"].(bool)
	return phraseMeta{ID: id, More: more && !stop, Stop: stop}, true
}

// phraseKeep is how long a phrase's answer is kept after it is over, for a
// call of it that comes late.
const phraseKeep = time.Minute

type phrase struct {
	id     string
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	text    string // all the text brought so far
	sent    int    // bytes of text handed to speaking
	closed  bool   // the call without more came: no more text
	changed chan struct{}

	done   chan struct{} // closed once the phrase is answered
	result Spoken
	err    error
}

func newPhrase(id string) *phrase {
	ctx, cancel := context.WithCancel(context.Background())
	return &phrase{id: id, ctx: ctx, cancel: cancel, changed: make(chan struct{}), done: make(chan struct{})}
}

// wholePhrase is a phrase whose text is all there: one speak_aloud call.
func wholePhrase(text string) *phrase {
	p := newPhrase("")
	p.text, p.closed = text, true
	return p
}

// add brings text; more false closes the phrase. Text after the close is
// not taken.
func (p *phrase) add(text string, more bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	p.text += text
	p.closed = !more
	close(p.changed)
	p.changed = make(chan struct{})
}

// all is the text brought so far.
func (p *phrase) all() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.text
}

// take is the text not yet handed to speaking, marked handed, whether the
// phrase is closed, and what to wait on for more.
func (p *phrase) take() (string, bool, <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.text[p.sent:]
	p.sent = len(p.text)
	return s, p.closed, p.changed
}

// rewind is the phrase not begun after all: its text is to be handed to
// speaking from the start.
func (p *phrase) rewind() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = 0
}

// peek is the text so far, whether it is closed, and what to wait on.
func (p *phrase) peek() (string, bool, <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.text, p.closed, p.changed
}

func (p *phrase) finish(s Spoken, err error) {
	p.mu.Lock()
	p.result, p.err = s, err
	p.mu.Unlock()
	close(p.done)
}

// answer is what a call of the phrase gets now: its answer when it is over,
// else that it is still open.
func (p *phrase) answer() (Spoken, error) {
	select {
	case <-p.done:
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.result, p.err
	default:
		return Spoken{Open: true}, nil
	}
}

// sayable is whether text has something a voice says: a letter or a digit.
// A phrase is not opened at speaking before it has one (speaking refuses a
// speak with none); a phrase closed with none is speaking's to refuse.
func sayable(text string) bool {
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return true
		}
	}
	return false
}

// speakPhrase is a call of a phrase that grows: the first opens it and starts
// its act; each brings its text; one with more is answered at once, the
// closing one once the phrase is spoken. A call cancelled, or one with stop,
// stops the phrase.
func (b *Body) speakPhrase(ctx context.Context, m phraseMeta, text, traceparent string) (Spoken, error) {
	b.mu.Lock()
	if b.phrases == nil {
		b.phrases = map[string]*phrase{}
	}
	p := b.phrases[m.ID]
	if p == nil {
		p = newPhrase(m.ID)
		b.phrases[m.ID] = p
		p.add(text, m.More)
		text = ""
		go func() {
			res, err := b.actGrowing(p.ctx, "speak_aloud", speakIn{Text: p.all()}, traceparent, func() (any, any, error) {
				s, err := b.sayPhrase(p.ctx, p, traceparent)
				return s, speakIn{Text: p.all()}, err
			})
			s, _ := res.(Spoken)
			if errors.Is(err, errGivenUp) { // who stopped it is there to be told
				s, err = Spoken{CompletionCause: "cancelled", Listeners: b.listeners()}, nil
			}
			p.finish(s, err)
			p.cancel()
			time.AfterFunc(phraseKeep, func() {
				b.mu.Lock()
				if b.phrases[m.ID] == p {
					delete(b.phrases, m.ID)
				}
				b.mu.Unlock()
			})
		}()
	}
	b.mu.Unlock()
	p.add(text, m.More)
	if m.Stop || ctx.Err() != nil {
		p.cancel()
	}
	if m.More {
		return p.answer()
	}
	select {
	case <-p.done:
	case <-ctx.Done():
		// The closing call cancelled: the phrase is stopped and its answer
		// still waited for, so the act says what was said.
		p.cancel()
		<-p.done
	}
	return p.answer()
}

// hasPhrase is whether a phrase with this id is open, or over a short while.
func (b *Body) hasPhrase(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.phrases[id]
	return ok
}
