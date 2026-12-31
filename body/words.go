package body

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// The mouth's ready bus (CONTRACT §2.7): a target with an in is told what the
// mouth says in words, SenML to a ready bus as another body's ear has. That
// it began, as the first of its sound goes out; its words once it is said, as
// much as was spoken. Speaking says both on its stream, so the pace, the cut
// and what was spoken are speaking's own, never reckoned here.

// The records it sends (hearing CONTRACT §4.2).
const (
	wordsBegan = "start-of-input"
	wordsSaid  = "speech"
)

// wordsPost is how long a target may take over one record.
const wordsPost = 5 * time.Second

// wordsLeft is how long a body let go waits for its last records to go out.
const wordsLeft = 2 * time.Second

// phraseWords is the phrase the mouth is saying, and who was there when it
// began: only they are told its words.
type phraseWords struct {
	mu               sync.Mutex
	session, request string
	said, sentence   string                   // of it: the sentences whose sound all went out, and the one going out
	lost             string                   // the last request given up (wordsLost): what comes of it late begins nothing
	to               map[string]*telling      // by target id
	last             map[string]chan struct{} // by in: closed when its last telling is over
	running          sync.WaitGroup
	gone             bool // the body was let go: no phrase begins any more
}

// telling is one phrase told to one target.
type telling struct {
	in, as string
	end    chan said // its one end
}

type said struct {
	words string
	at    time.Time
}

// checkIn holds a target's in to an http(s) URL, and its as to a name a
// record's can follow (RFC 8428 §4.5.1: names are put together as they are).
func checkIn(in, as string) error {
	u, err := url.Parse(in)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("bad_argument: in %q is not an http(s) URL", in)
	}
	if as == "" || !strings.ContainsAny(as[len(as)-1:], ":/.") {
		return fmt.Errorf("bad_argument: in wants an as that ends in a separator (urn:body:a:), not %q: words have to be somebody's", as)
	}
	return nil
}

// wordsBegin is the mouth's phrase beginning to sound: its targets of words
// now are told so. A marker of a phrase already begun is its next sentence,
// and says that the one before it all went out.
func (b *Body) wordsBegin(session, request, sentence string, at time.Time) {
	o := b.organs.mouth
	w := &b.words
	if o == nil || request == "" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.gone || request == w.lost {
		return
	}
	if w.session == session && w.request == request {
		w.said, w.sentence = strings.TrimSpace(w.said+" "+w.sentence), sentence
		return
	}
	w.endAll("", at) // one left open: its speak-complete was lost
	w.session, w.request, w.to = session, request, map[string]*telling{}
	w.said, w.sentence = "", sentence
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.open {
		return
	}
	for id, t := range o.targets {
		if t.in == "" {
			continue
		}
		tl := &telling{in: t.in, as: t.as, end: make(chan said, 1)}
		w.to[id] = tl
		if w.last == nil {
			w.last = map[string]chan struct{}{}
		}
		before, over := w.last[t.in], make(chan struct{})
		w.last[t.in] = over
		w.running.Add(1)
		go func() {
			defer w.running.Done()
			if before != nil {
				<-before // the phrase before this one is told to its end first
			}
			b.tellWords(o, tl, at)
			close(over)
			w.mu.Lock()
			if w.last[tl.in] == over {
				delete(w.last, tl.in)
			}
			w.mu.Unlock()
		}()
	}
}

// wordsEnd is the phrase over: spoken goes to each who was told it began.
func (b *Body) wordsEnd(session, request, spoken string, at time.Time) {
	w := &b.words
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.session != session || (request != "" && w.request != request) {
		return
	}
	w.endAll(spoken, at)
	w.session, w.request = "", ""
}

// wordsLost is the phrase given up with nobody to report its end: what is
// known to have been spoken of it, which is what those told it began are told.
func (b *Body) wordsLost(session, request string, at time.Time) string {
	w := &b.words
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lost = request
	if w.session != session || w.request != request {
		return "" // it had not begun to sound
	}
	w.endAll(w.said, at)
	w.session, w.request = "", ""
	return w.said
}

// wordsCut ends the phrase for all who hear it, with no words: they heard a
// voice and not what it said. The phrase may go on; it is told no further.
func (b *Body) wordsCut() {
	b.words.mu.Lock()
	defer b.words.mu.Unlock()
	b.words.endAll("", time.Now())
}

// wordsLeave is the same for a target taken away, or aimed elsewhere.
func (b *Body) wordsLeave(id string, was target) {
	w := &b.words
	w.mu.Lock()
	defer w.mu.Unlock()
	if tl := w.to[id]; tl != nil && tl.in == was.in && tl.as == was.as {
		tl.end <- said{at: time.Now()}
		delete(w.to, id)
	}
}

// wordsOver ends what is open as the body is let go, and waits a little for
// it to be told.
func (b *Body) wordsOver() {
	b.words.mu.Lock()
	b.words.gone = true
	b.words.endAll("", time.Now())
	b.words.mu.Unlock()
	done := make(chan struct{})
	go func() { b.words.running.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(wordsLeft):
	}
}

// endAll: w.mu is held.
func (w *phraseWords) endAll(words string, at time.Time) {
	for id, tl := range w.to {
		tl.end <- said{words, at}
		delete(w.to, id)
	}
}

// tellWords tells one target one phrase. One that refused its beginning (a
// closed ear, no sense behind it) is not told its words; one that gave no
// answer is, since it may have taken it.
func (b *Body) tellWords(o *organ, tl *telling, began time.Time) {
	err := b.postWords(o, tl, wordsBegan, "speech", began)
	end := <-tl.end
	if errors.Is(err, errRefused) {
		return
	}
	_ = b.postWords(o, tl, wordsSaid, end.words, end.at)
}

var errRefused = errors.New("refused")

// postWords sends one record, once: as sound that did not arrive, it is not
// sent again.
func (b *Body) postWords(o *organ, tl *telling, name, value string, at time.Time) error {
	raw, err := json.Marshal([]map[string]any{{"bn": tl.as, "bt": float64(at.UnixMilli()) / 1000, "n": name, "vs": value}})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), wordsPost)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tl.in, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/senml+json")
	resp, err := b.HTTP.Do(req)
	if err != nil {
		o.n.Errors.Add(1)
		b.Log.Warn("mouth: words not sent", "in", tl.in, "record", name, "err", err.Error())
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
	if resp.StatusCode >= 300 {
		o.n.WordsRefused.Add(1)
		b.Log.Info("mouth: words not taken", "in", tl.in, "record", name, "status", resp.StatusCode, "answer", strings.TrimSpace(string(answer)))
		return errRefused
	}
	o.n.WordsOut.Add(1)
	return nil
}
