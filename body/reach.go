package body

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The body's own acts with its hands (CONTRACT §2.3): whether there is room
// is the body's to say, whether the thing moves is space's, so each is asked
// of it and answered with what came of it.

// spaceWait bounds one asking of space, which may itself ask another body.
const spaceWait = 20 * time.Second

// asking is a thing space is being asked to move for this body. Space may
// say something newer of it before its answer is read: that is what holds.
type asking struct {
	thing string
	take  bool // it comes to the hands: a place in them is kept for it
	put   bool // meanwhile told: held
	taken bool // meanwhile told: not held
}

// refusal is why an act was not done, in words for the one who acts.
type refusal string

func (r refusal) Error() string { return string(r) }

// PickUp takes a thing that lies where the body is into its hands.
func (b *Body) PickUp(ctx context.Context, id, traceparent string) error {
	b.handsMu.Lock()
	switch {
	case b.held[id] != nil:
		b.handsMu.Unlock()
		return refusal("You hold the " + id + " already.")
	case b.full():
		names := strings.Join(b.heldIDs(), ", ")
		b.handsMu.Unlock()
		return refusal("Your hands are full: you hold " + names + ".")
	}
	a := &asking{thing: id, take: true}
	b.asked = a
	b.handsMu.Unlock()

	var g Given
	err := b.askSpace(ctx, id, "take", map[string]string{"by": b.Cfg.Name}, traceparent, &g)
	b.handsMu.Lock()
	defer b.handsMu.Unlock()
	b.asked = nil
	if err != nil || a.taken {
		return err
	}
	g.ID, g.By = id, ""
	if err := g.check(); err != nil {
		return err
	}
	if _, err := b.have(g); err != nil {
		return err
	}
	b.handsChanged()
	return nil
}

// Drop puts a held thing down where the body is; Give gives it to another
// there.
func (b *Body) Drop(ctx context.Context, id, traceparent string) error {
	return b.part(ctx, id, "drop", map[string]string{"by": b.Cfg.Name}, traceparent)
}

func (b *Body) Give(ctx context.Context, id, to, traceparent string) error {
	return b.part(ctx, id, "give", map[string]string{"by": b.Cfg.Name, "to": to}, traceparent)
}

// part is a thing leaving the hands by the body's own act. A body nobody has
// told what it holds asks all the same: space knows.
func (b *Body) part(ctx context.Context, id, how string, in map[string]string, traceparent string) error {
	b.handsMu.Lock()
	if b.told && b.held[id] == nil {
		b.handsMu.Unlock()
		return refusal("You hold no " + id + ".")
	}
	a := &asking{thing: id}
	b.asked = a
	b.handsMu.Unlock()

	err := b.askSpace(ctx, id, how, in, traceparent, nil)
	b.handsMu.Lock()
	defer b.handsMu.Unlock()
	b.asked = nil
	if t := b.held[id]; err == nil && !a.put && t != nil {
		b.release(t)
		b.handsChanged()
	}
	return err
}

// askSpace asks space to move a thing. Its refusal (409) is in words for the
// one who acts, answered as they are. Once asked it is waited for, whoever
// called having gone or not: the thing may have moved.
func (b *Body) askSpace(ctx context.Context, id, how string, in any, traceparent string, out any) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), spaceWait)
	defer cancel()
	raw, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.Cfg.SpaceURL+"/things/"+url.PathEscape(id)+"/"+how, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("space: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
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
		return fmt.Errorf("space: %d %s", resp.StatusCode, bytes.TrimSpace(answer))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(answer, out); err != nil {
		return fmt.Errorf("space: %v", err)
	}
	return nil
}
