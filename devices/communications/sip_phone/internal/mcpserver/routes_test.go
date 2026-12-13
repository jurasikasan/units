package mcpserver

// routes as an MCP client sees them: dial names one of SIP_ROUTES, its name
// on the events and its digits on none; set_route and remove_route are gone
// (contract revision 17).

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/events"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
)

func TestRouteTools(t *testing.T) {
	cs, p := connect(t)

	// A route from SIP_ROUTES: its name on the events, its digits on none.
	out, errText := callTool(t, cs, "dial", map[string]any{"to": farend.AnswerAndHold, "route": "tested"}, nil)
	require.Empty(t, errText)
	id, _ := out["call_id"].(string)
	answered := p.waitFor(t, events.CallAnswered)
	assert.Equal(t, "tested", answered.Data["route"])
	callTool(t, cs, "hangup", map[string]any{"call_id": id}, nil)
	ended := p.waitFor(t, events.CallEnded)
	for _, e := range []events.Event{answered, ended} {
		b, err := json.Marshal(e.Data)
		require.NoError(t, err)
		assert.NotContains(t, string(b), "7001#", "%s: no digits on an event", e.Type)
	}
	_, errText = callTool(t, cs, "dial", map[string]any{"to": farend.AnswerAndHold, "route": "mc-42"}, nil)
	assert.True(t, strings.HasPrefix(errText, "unknown_route:"), errText)

	// set_route and remove_route are gone (revision 17): dial's host does
	// what a driver's route did.
	tools, err := cs.ListTools(context.Background(), nil)
	require.NoError(t, err)
	var names []string
	for _, tl := range tools.Tools {
		names = append(names, tl.Name)
	}
	assert.ElementsMatch(t, []string{"dial", "answer", "listen", "press", "hangup"}, names)
	_, err = cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "set_route", Arguments: map[string]any{"name": "mc-42", "digits": "1"}})
	assert.Error(t, err, "an unknown tool: the MCP error for one")
}

// dial's own destination (revision 16, §4.3) as an MCP client sends it.
func TestDialToAHostTool(t *testing.T) {
	cs, p := connect(t)
	supplier := farend.StartAt(t, "127.0.0.2:0")
	_, port, _ := strings.Cut(supplier.Addr, ":")
	const to = "3456#380000000006"

	out, errText := callTool(t, cs, "dial", map[string]any{
		"to": to, "from": "35988765432", "host": "127.0.0.2", "port": json.Number(port), "transport": "udp", "label": "tested",
	}, nil)
	require.Empty(t, errText)
	id, _ := out["call_id"].(string)
	answered := p.waitFor(t, events.CallAnswered)
	assert.Equal(t, "tested", answered.Data["label"])
	assert.Equal(t, true, answered.Data["direct"])
	callTool(t, cs, "hangup", map[string]any{"call_id": id}, nil)
	ended := p.waitFor(t, events.CallEnded)
	for _, e := range []events.Event{answered, ended} {
		b, err := json.Marshal(e.Data)
		require.NoError(t, err)
		assert.NotContains(t, string(b), "127.0.0.2", "%s: no host on an event", e.Type)
		assert.NotContains(t, string(b), to, "%s: no number on an event", e.Type)
	}
	assert.Equal(t, to, supplier.LastInvite.Load().User)

	_, errText = callTool(t, cs, "dial", map[string]any{"to": to, "host": "127.0.0.2", "route": "tested"}, nil)
	assert.True(t, strings.HasPrefix(errText, "bad_destination:"), errText)
	_, errText = callTool(t, cs, "dial", map[string]any{"to": to, "host": "127.0.0.2", "transport": "tcp"}, nil)
	assert.True(t, strings.HasPrefix(errText, "bad_destination:"), errText)
	assert.Contains(t, errText, `"tcp"`)
	assert.EqualValues(t, 1, supplier.Invites.Load(), "a refused dial dials nothing")
}
