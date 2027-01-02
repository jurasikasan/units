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
	"time"
)

// The body's own acts with its hands and on its feet (CONTRACT §2.3): where
// things are, and the body, is space's alone to know, so each act is asked of it
// and answered with what came of it, and what the hands hold is asked of it too.

// spaceWait bounds one asking of space, which may itself ask another body.
const spaceWait = 20 * time.Second

// askWait bounds one asking of what the hands hold: space may be waiting for it.
const askWait = 5 * time.Second

// refusal is why an act was not done, in words for the one who acts.
type refusal string

func (r refusal) Error() string { return string(r) }

// PickUp takes a thing that lies where the body is into its hands; Drop puts a
// held one down there; Give gives it to another there.
func (b *Body) PickUp(ctx context.Context, id, traceparent string) error {
	return b.move(ctx, id, "take", map[string]string{"by": b.Cfg.Name}, traceparent)
}

func (b *Body) Drop(ctx context.Context, id, traceparent string) error {
	return b.move(ctx, id, "drop", map[string]string{"by": b.Cfg.Name}, traceparent)
}

func (b *Body) Give(ctx context.Context, id, to, traceparent string) error {
	return b.move(ctx, id, "give", map[string]string{"by": b.Cfg.Name, "to": to}, traceparent)
}

// move is a thing moved by the body's own act: space does it or says why not,
// and is asked what the hands hold after it, done or refused.
func (b *Body) move(ctx context.Context, id, how string, in map[string]string, traceparent string) error {
	b.moving(id)
	defer b.moving("")
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), spaceWait)
	defer cancel()
	err := b.callSpace(sctx, http.MethodPost, "/things/"+url.PathEscape(id)+"/"+how, in, traceparent, nil)
	var no refusal
	if err != nil && !errors.As(err, &no) {
		poke(b.askAgain) // it may have been done
		return err
	}
	b.Told(ctx)
	return err
}

// moving is the thing the body is moving by an act of its own: that it comes or
// goes is no news to it.
func (b *Body) moving(id string) {
	b.handsMu.Lock()
	defer b.handsMu.Unlock()
	b.own = id
}

// holding is a thing in the hands as space has it: By gave it, and it is there
// since Since.
type holding struct {
	Given
	Since time.Time `json:"since"`
}

// AskHands asks space what the hands hold, and that is what they hold: the body
// has no other word for it. In no world, nobody says. One asking at a time, so
// what is heard of a change is what was so after it. While space does not answer
// nothing moves either, and what it answered last stands.
func (b *Body) AskHands(ctx context.Context) error {
	b.askLock.Lock()
	defer b.askLock.Unlock()
	var all struct {
		Things []holding `json:"things"`
	}
	err := b.callSpace(ctx, http.MethodGet, "/occupants/"+b.Cfg.Name+"/held", nil, "", &all)
	var out nowhere
	switch {
	case errors.As(err, &out):
		b.Untell()
		return nil
	case err != nil:
		return err
	case all.Things == nil:
		return errors.New("space: it does not say what the hands hold")
	}
	return b.holds(all.Things)
}

// Told is the word that the hands hold something else now: space is asked what.
// When it does not say, it is asked again.
func (b *Body) Told(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), askWait)
	defer cancel()
	if err := b.AskHands(ctx); err != nil {
		b.Log.Warn("hands: space does not say what they hold, asking again", "err", err.Error())
		poke(b.askAgain)
	}
}

// keepHands asks space what the hands hold when the body is made, and again and
// again until ctx ends: whatever word of it was lost, by either one's restart too.
func (b *Body) keepHands(ctx context.Context) {
	silent := false
	for {
		actx, cancel := context.WithTimeout(ctx, askWait)
		err := b.AskHands(actx)
		cancel()
		if ctx.Err() != nil {
			return
		}
		wait := b.Cfg.ThingCheck
		if err != nil {
			wait = b.Cfg.Retry
			b.Counts.Errors.Add(1)
			if !silent {
				b.Log.Warn("hands: space does not say what they hold, asking until it does", "err", err.Error())
			}
		}
		silent = err != nil
		select {
		case <-ctx.Done():
			return
		case <-b.askAgain:
			if silent { // not at once: it has just not answered
				select {
				case <-ctx.Done():
					return
				case <-time.After(b.Cfg.Retry):
				}
			}
		case <-time.After(wait):
		}
	}
}

// whereabouts is the location the body is in, as space has it now: the body
// keeps none of its own.
func (b *Body) whereabouts(ctx context.Context, traceparent string) (string, error) {
	var at struct {
		Location string `json:"location"`
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), spaceWait)
	defer cancel()
	err := b.callSpace(ctx, http.MethodGet, "/occupants/"+b.Cfg.Name, nil, traceparent, &at)
	return at.Location, err
}

// Go goes through an exit of from, the location the step was made in. Through
// it, what the body was doing is over, unless it is doing something else by
// now: put to sleep meanwhile, it sleeps. Refused, it does what it did.
func (b *Body) Go(ctx context.Context, from, exit, traceparent string) error {
	was := b.State()
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), spaceWait)
	defer cancel()
	if err := b.callSpace(sctx, http.MethodPost, "/occupants/"+b.Cfg.Name+"/go", map[string]string{"from": from, "exit": exit}, traceparent, nil); err != nil {
		return err
	}
	if b.State() == was {
		_, _ = b.SetState(ctx, "")
	}
	return nil
}

// nowhere is space's answer about a body that is in no world.
type nowhere struct{ error }

// callSpace is one call of space. Its refusal (409) is in words for the one
// who acts, answered as they are. An act once asked is waited for, whoever called
// having gone or not: the thing, or the body, may have moved.
func (b *Body) callSpace(ctx context.Context, method, path string, in any, traceparent string, out any) error {
	var raw []byte
	if in != nil {
		raw, _ = json.Marshal(in)
	}
	req, err := http.NewRequestWithContext(ctx, method, b.Cfg.SpaceURL+path, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("space: %v", err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if traceparent != "" {
		req.Header.Set("traceparent", traceparent)
	}
	resp, err := b.space.Do(req)
	if err != nil {
		return fmt.Errorf("space: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("space: %v", err)
	}
	if resp.StatusCode >= 300 {
		var no struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(answer, &no)
		if resp.StatusCode == http.StatusConflict && no.Error != "" {
			return refusal(no.Error)
		}
		err := fmt.Errorf("space: %d %s", resp.StatusCode, bytes.TrimSpace(answer))
		if resp.StatusCode == http.StatusNotFound && strings.HasPrefix(no.Error, "not_found") {
			return nowhere{err}
		}
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(answer, out); err != nil {
		return fmt.Errorf("space: %v", err)
	}
	return nil
}
