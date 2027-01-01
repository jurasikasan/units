package body

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolFilter is which acts, of those the body could have, it has now
// (CONTRACT §2.3, UNIT-255): said by the application, in the spec or while
// the body lives. Names are as the head sees them, a held thing's
// <thing>__<tool> too; '*' in one stands for any run of characters.
type ToolFilter struct {
	// Allow: only these; nil: all. Empty and not nil: none.
	Allow []string `json:"allow,omitzero"`
	// Deny: not these; it wins over Allow.
	Deny []string `json:"deny,omitzero"`
}

// filterPattern is what a tool's name may be made of, and '*'.
var filterPattern = regexp.MustCompile(`^[a-zA-Z0-9_*-]{1,64}$`)

// check refuses an entry no tool's name could match. One that matches none
// now is no error: a thing's tools come later.
func (f ToolFilter) check() error {
	for _, p := range slices.Concat(f.Allow, f.Deny) {
		if !filterPattern.MatchString(p) {
			return fmt.Errorf("tools: %q is no tool's name: 1–64 of letters, digits, '_', '-', and '*' for any run of them", p)
		}
	}
	return nil
}

// Has reports whether the body has the act of this name under the filter.
func (f ToolFilter) Has(name string) bool {
	named := func(p string) bool {
		ok, _ := path.Match(p, name) // of filterPattern's characters only '*' is special
		return ok
	}
	return (f.Allow == nil || slices.ContainsFunc(f.Allow, named)) && !slices.ContainsFunc(f.Deny, named)
}

// Tools is the filter in force.
func (b *Body) Tools() ToolFilter { return *b.tools.Load() }

// SetTools replaces the filter whole. Nothing else of the body is touched:
// the next tools/list and the next call are under it, an act already taken
// is done.
func (b *Body) SetTools(f ToolFilter) error {
	if err := f.check(); err != nil {
		return fmt.Errorf("bad_argument: %w", err)
	}
	b.tools.Store(&f)
	b.Log.Info("tools: the filter changed", "allow", f.Allow, "deny", f.Deny)
	return nil
}

// filterTools keeps the filter at the MCP door, the one place every tool
// passes, whoever put it on the server and whenever: one left out is not
// listed, and called is refused as the SDK refuses a tool it does not know.
// Of what it leaves, one asleep has only wake_up, and one awake all but that.
func (b *Body) filterTools(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if call, ok := req.(*mcp.CallToolRequest); ok && !b.Tools().Has(call.Params.Name) && !b.ofOpenPhrase(call) {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("unknown tool %q", call.Params.Name)}
		}
		if call, ok := req.(*mcp.CallToolRequest); ok && b.asleep() && call.Params.Name != wakeUp && !b.ofOpenPhrase(call) {
			return toolError(errAsleep.Error()), nil
		}
		res, err := next(ctx, method, req)
		if list, ok := res.(*mcp.ListToolsResult); ok && err == nil {
			f, asleep := b.Tools(), b.asleep()
			list.Tools = slices.DeleteFunc(list.Tools, func(t *mcp.Tool) bool { return !f.Has(t.Name) || asleep != (t.Name == wakeUp) })
		}
		return res, err
	}
}

// ofOpenPhrase: a call that goes on with a phrase already begun (UNIT-242).
// The phrase is one act, taken when it was opened, so it is finished though
// speak_aloud was closed meanwhile.
func (b *Body) ofOpenPhrase(call *mcp.CallToolRequest) bool {
	if call.Params.Name != "speak_aloud" {
		return false
	}
	m, ok := metaPhrase(call.Params.Meta)
	return ok && b.hasPhrase(m.ID)
}
