package mcpserver

// set_route and remove_route as an MCP client sees them (contract revision
// 12, §2.8): {"ok": true, "replaced": …} and {"ok": true, "removed": …};
// refusals are tool errors starting with their code; the digits are in no
// answer and on no event.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/events"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
)

func TestRouteTools(t *testing.T) {
	cs, p := connect(t)
	const digits = "00000#4711"

	out, errText := callTool(t, cs, "set_route", map[string]any{"name": "mc-42", "digits": digits}, nil)
	require.Empty(t, errText)
	assert.Equal(t, map[string]any{"ok": true, "replaced": false}, out)
	out, _ = callTool(t, cs, "set_route", map[string]any{"name": "mc-42", "digits": digits}, nil)
	assert.Equal(t, map[string]any{"ok": true, "replaced": true}, out)

	out, errText = callTool(t, cs, "dial", map[string]any{"to": farend.AnswerAndHold, "route": "mc-42"}, nil)
	require.Empty(t, errText)
	id, _ := out["call_id"].(string)
	answered := p.waitFor(t, events.CallAnswered)
	assert.Equal(t, "mc-42", answered.Data["route"])
	callTool(t, cs, "hangup", map[string]any{"call_id": id}, nil)
	ended := p.waitFor(t, events.CallEnded)
	for _, e := range []events.Event{answered, ended} {
		b, err := json.Marshal(e.Data)
		require.NoError(t, err)
		assert.NotContains(t, string(b), digits, "%s: no digits on an event", e.Type)
	}

	out, _ = callTool(t, cs, "remove_route", map[string]any{"name": "mc-42"}, nil)
	assert.Equal(t, map[string]any{"ok": true, "removed": true}, out)
	_, errText = callTool(t, cs, "dial", map[string]any{"to": farend.AnswerAndHold, "route": "mc-42"}, nil)
	assert.True(t, strings.HasPrefix(errText, "unknown_route:"), errText)
	out, _ = callTool(t, cs, "remove_route", map[string]any{"name": "mc-42"}, nil)
	assert.Equal(t, map[string]any{"ok": true, "removed": false}, out)

	_, errText = callTool(t, cs, "set_route", map[string]any{"name": "tested", "digits": "1"}, nil)
	assert.True(t, strings.HasPrefix(errText, "fixed_route:"), errText)
	_, errText = callTool(t, cs, "remove_route", map[string]any{"name": "tested"}, nil)
	assert.True(t, strings.HasPrefix(errText, "fixed_route:"), errText)
	_, errText = callTool(t, cs, "set_route", map[string]any{"name": "mc 42", "digits": "1"}, nil)
	assert.True(t, strings.HasPrefix(errText, "bad_route:"), errText)
	_, errText = callTool(t, cs, "set_route", map[string]any{"name": "mc-43", "digits": "00000#47x"}, nil)
	assert.True(t, strings.HasPrefix(errText, "bad_route:"), errText)
	assert.NotContains(t, errText, "00000#47x", "the digits stay out of the error")

	// host (revision 14, §4.2): this phone has no pool, so no route names one.
	_, errText = callTool(t, cs, "set_route", map[string]any{"name": "mc-44", "digits": digits, "host": "198.51.100.5"}, nil)
	assert.True(t, strings.HasPrefix(errText, "host_not_allowed:"), errText)
	assert.NotContains(t, errText, digits, "the digits stay out of the error")
	_, errText = callTool(t, cs, "set_route", map[string]any{"name": "mc-44", "digits": digits, "host": "switch.example"}, nil)
	assert.True(t, strings.HasPrefix(errText, "bad_route:"), errText)
	_, errText = callTool(t, cs, "dial", map[string]any{"to": farend.AnswerAndHold, "route": "mc-44"}, nil)
	assert.True(t, strings.HasPrefix(errText, "unknown_route:"), "a refused set_route sets nothing: %s", errText)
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
