package brain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// What is so now (CONTRACT §2.5): what the body's senses say of the moment
// itself, each in its own words, read before each thought as the tools are,
// told as the request's last messages and written nowhere.

// nowURI is the body's resource that tells it (body CONTRACT §2.3).
const nowURI = "body://now"

// nowWait bounds one reading of it.
const nowWait = 2 * time.Second

// State is what one sense says is so now, and since when.
type State struct {
	Channel string    `json:"channel"`
	Text    string    `json:"text"`
	Since   time.Time `json:"since"`
}

// id names the telling at a realtime seat: another when it changed, the same
// in every turn until then.
func (s State) id() string { return fmt.Sprintf("now-%s-%d", s.Channel, s.Since.UnixMilli()) }

// Now reads what the body's senses say is so now: none when they say nothing,
// or the body has no such resource.
func (b *Body) Now(ctx context.Context) ([]State, error) {
	cs, err := b.session(ctx)
	if err != nil {
		return nil, err
	}
	res, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: nowURI})
	if err != nil {
		var refused *jsonrpc.Error
		if errors.As(err, &refused) {
			return nil, nil
		}
		if ctx.Err() == nil {
			b.drop(cs)
		}
		return nil, fmt.Errorf("body: %s: %w", nowURI, err)
	}
	if len(res.Contents) == 0 {
		return nil, nil
	}
	var now []State
	if err := json.Unmarshal([]byte(res.Contents[0].Text), &now); err != nil {
		return nil, fmt.Errorf("body: %s: %w", nowURI, err)
	}
	return now, nil
}

// soNow is what is so for this thought, by the senses the gate lets through. A
// body that does not answer says nothing: what was so before may be so no more.
func (m *Mind) soNow(ctx context.Context, b *Body) []State {
	nctx, cancel := context.WithTimeout(ctx, nowWait)
	defer cancel()
	now, err := b.Now(nctx)
	if err != nil {
		if ctx.Err() == nil {
			m.Counts.BodyErrors.Add(1)
			m.Log.Warn("body: what is so now not read, going on without it", "err", err.Error())
		}
		return nil
	}
	return slices.DeleteFunc(now, func(s State) bool {
		return strings.TrimSpace(s.Text) == "" || m.Cfg.Closed[s.Channel]
	})
}
