package body

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// What the body's own sense is told of the body (CONTRACT §2.1), and what the
// senses say is so now (body://now, §2.3).

// NowURI is the resource a head reads what is so now from.
const NowURI = "body://now"

// currentState ends the type of an event that says what is so now, whole,
// until the next of its session.
const currentState = ".current-state"

const (
	// nowWait is how long a reading of body://now waits for a sense to word
	// what has just changed; then it is left out: silence, not what was.
	nowWait = 500 * time.Millisecond
	// keptChanges bounds the changes kept for a sense that is not there.
	keptChanges = 16
)

// Now is what one sense says is so now.
type Now struct {
	Channel string    `json:"channel"`
	Text    string    `json:"text"`
	Since   time.Time `json:"since"`
}

// inHand is a held thing as the body's own sense is told it.
type inHand struct{ ID, Description string }

// change is what came to the hands or left them by no act of the body's own,
// or what the body felt of itself, in words.
type change struct {
	At    time.Time
	What  string // put, taken; description
	Thing inHand
	By    string
	Words string // a description's
}

// felt is one SenML record for the body's own sense (proprioception CONTRACT
// §2); by is a field of ours beside SenML's.
type felt struct {
	BaseName string  `json:"bn"`
	BaseTime float64 `json:"bt"`
	Name     string  `json:"n"`
	V        *int    `json:"v,omitempty"`
	VB       *bool   `json:"vb,omitempty"`
	VS       *string `json:"vs,omitempty"`
	By       string  `json:"by,omitempty"`
}

// howItIs is the pack that says what the body is doing and what the hands hold
// since at, nil when nobody told the body, and what changed by no act of its own.
func (b *Body) howItIs(at time.Time, state *State, held []inHand, changes []change) []felt {
	when := func(t time.Time) float64 { return float64(t.UnixMilli()) / 1000 }
	doing := ""
	if state != nil {
		doing = state.Text
	}
	self := "urn:body:" + b.Cfg.Name + ":"
	hands := felt{BaseName: self, BaseTime: when(at), Name: "hands"}
	if held == nil {
		hands.VB = new(bool)
	} else {
		n := len(held)
		hands.V = &n
	}
	pack := []felt{{BaseName: self, BaseTime: when(at), Name: "state", VS: &doing}, hands}
	for _, h := range held {
		pack = append(pack, felt{BaseName: ThingURN(h.ID), BaseTime: when(at), Name: "held", VS: &h.Description})
	}
	for _, c := range changes {
		if c.Words != "" {
			pack = append(pack, felt{BaseName: self, BaseTime: when(c.At), Name: c.What, VS: &c.Words})
			continue
		}
		pack = append(pack, felt{BaseName: ThingURN(c.Thing.ID), BaseTime: when(c.At), Name: c.What, VS: &c.Thing.Description, By: c.By})
	}
	return pack
}

// changed marks what the hands hold, or what the body is doing, as new, for
// its own sense; with changes, those not of its own doing. Under handsMu. Each marking has a
// time of its own, by which what the sense says is known to be of it.
func (b *Body) changed(cs ...change) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	if !now.After(b.changedAt) {
		now = b.changedAt.Add(time.Millisecond)
	}
	b.changedAt = now
	if b.within == nil {
		return
	}
	for _, c := range cs {
		c.At = now
		b.changes = append(b.changes, c)
	}
	if n := len(b.changes) - keptChanges; n > 0 {
		b.changes = b.changes[n:]
	}
	poke(b.feel)
}

// feeling tells the body's own sense how the body is, whole, at each session's
// start and each change, one telling at a time, until ctx ends.
func (b *Body) feeling(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-b.feel:
		}
		at, gone := b.within.now()
		url := at[b.within.ready]
		if url == "" {
			continue // told when it opens
		}
		b.handsMu.Lock()
		sent := b.changes
		pack := b.howItIs(b.changedAt, b.state, b.inHands(), sent)
		b.changes = nil
		b.handsMu.Unlock()
		lost, err := b.tellWithin(ctx, url, pack)
		if err == nil && !lost {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		if len(sent) > 0 { // before what came meanwhile
			b.handsMu.Lock()
			b.changes = append(sent, b.changes...)
			b.handsMu.Unlock()
		}
		if lost {
			wake(gone) // the new session is told
			continue
		}
		b.Counts.Errors.Add(1)
		b.Log.Warn("sense: not told of the body, telling again", "sense", b.within.channel, "err", err.Error())
		select {
		case <-ctx.Done():
			return
		case <-time.After(b.Cfg.Retry):
			poke(b.feel)
		}
	}
}

// tellWithin posts one pack; gone: the sense has no such session.
func (b *Body) tellWithin(ctx context.Context, url string, pack any) (gone bool, err error) {
	raw, _ := json.Marshal(pack)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/senml+json")
	resp, err := b.HTTP.Do(req)
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
	if sessionGone(resp.StatusCode, answer) {
		return true, nil
	}
	if resp.StatusCode >= 300 {
		return false, fmt.Errorf("%d %s", resp.StatusCode, bytes.TrimSpace(answer))
	}
	return false, nil
}

// inHands is what the hands hold as the sense is told it, nil when nobody
// told the body. Under handsMu.
func (b *Body) inHands() []inHand {
	if !b.told {
		return nil
	}
	out := []inHand{}
	for _, id := range b.heldIDs() {
		out = append(out, inHand{ID: id, Description: b.held[id].described()})
	}
	return out
}

// says keeps what a sense's open session says is so now.
func (s *sense) says(session, data string) {
	var d struct {
		Text      string    `json:"text"`
		StartedAt time.Time `json:"started_at"`
	}
	if json.Unmarshal([]byte(data), &d) != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != session {
		return
	}
	s.state = &Now{Channel: s.channel, Text: strings.TrimSpace(d.Text), Since: d.StartedAt}
	if s.said != nil {
		close(s.said)
		s.said = nil
	}
}

// state is what the open session last said is so, and a channel closed when
// it says anew; open: there is a session.
func (s *sense) current() (now *Now, next <-chan struct{}, open bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.said == nil {
		s.said = make(chan struct{})
	}
	return s.state, s.said, s.session != ""
}

// Now is what the body's senses say is so now: never what was so before the
// last change the body itself knows of.
func (b *Body) Now(ctx context.Context) []Now {
	ctx, cancel := context.WithTimeout(ctx, nowWait)
	defer cancel()
	out := []Now{}
	for _, s := range b.senses() {
		var since time.Time
		if s == b.within {
			b.handsMu.Lock()
			since = b.changedAt
			b.handsMu.Unlock()
		}
		for {
			now, next, open := s.current()
			if now != nil && !now.Since.Before(since) {
				if now.Text != "" {
					out = append(out, *now)
				}
				break
			}
			if s != b.within || !open {
				break
			}
			select {
			case <-next:
				continue
			case <-ctx.Done():
			}
			break
		}
	}
	return out
}
