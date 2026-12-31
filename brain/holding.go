package brain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// What the body's hands hold (UNIT-274, CONTRACT §2.5): a state of now, read
// before each thought as the tools are, told as the request's last message and
// written nowhere.

// handsURI is the body's resource that tells it (body CONTRACT §2.3).
const handsURI = "body://hands"

// Hands is all they hold, and since when; a nil one: the body does not tell.
type Hands struct {
	Things []struct {
		ID          string `json:"id"`
		Description string `json:"description"`
	} `json:"things"`
	Since time.Time `json:"since"`
}

// Line is what the model is told of them: each thing by the id the body's
// acts take, and what it looks like; "" when the body does not tell.
func (h *Hands) Line() string {
	if h == nil {
		return ""
	}
	if len(h.Things) == 0 {
		return "Your hands are empty now."
	}
	var things []string
	for _, t := range h.Things {
		what := t.ID
		if looks := strings.Join(strings.Fields(t.Description), " "); looks != "" {
			what += " (" + looks + ")"
		}
		things = append(things, what)
	}
	return "In your hands now: " + strings.Join(things, "; ") + "."
}

// id names the telling at a realtime seat: another when they changed, the
// same in every turn until then.
func (h *Hands) id() string { return fmt.Sprintf("hands-%d", h.Since.UnixMilli()) }

// Hands reads what the body's hands hold: nil when nobody told the body, or it
// is one that has no such resource.
func (b *Body) Hands(ctx context.Context) (*Hands, error) {
	cs, err := b.session(ctx)
	if err != nil {
		return nil, err
	}
	res, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: handsURI})
	if err != nil {
		var refused *jsonrpc.Error
		if errors.As(err, &refused) {
			return nil, nil
		}
		if ctx.Err() == nil {
			b.drop(cs)
		}
		return nil, fmt.Errorf("body: %s: %w", handsURI, err)
	}
	if len(res.Contents) == 0 {
		return nil, nil
	}
	var h *Hands
	if err := json.Unmarshal([]byte(res.Contents[0].Text), &h); err != nil {
		return nil, fmt.Errorf("body: %s: %w", handsURI, err)
	}
	return h, nil
}

// hands is what the body's hands hold for this thought. A body that does not
// answer says nothing of them: never that they are empty.
func (m *Mind) hands(ctx context.Context) *Hands {
	hctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	h, err := m.Body.Hands(hctx)
	if err != nil && ctx.Err() == nil {
		m.Counts.BodyErrors.Add(1)
		m.Log.Warn("body: what its hands hold not read, thinking without it", "err", err.Error())
	}
	return h
}
