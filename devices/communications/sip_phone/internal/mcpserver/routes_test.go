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
