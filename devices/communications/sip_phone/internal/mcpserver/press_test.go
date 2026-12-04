package mcpserver

// The press tool as an MCP client sees it (contract revision 7, §2.7):
// refusals are tool errors starting with their code; on success the result
// is {"ok": true} and each digit follows as phone.call.pressed.

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/events"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
)

func TestPressToolContract(t *testing.T) {
	cs, p := connect(t)

	_, errText := callTool(t, cs, "press", map[string]any{"call_id": "call-ffffffff", "digits": "1"}, nil)
	assert.True(t, strings.HasPrefix(errText, "unknown_call:"), errText)

	out, _ := callTool(t, cs, "dial", map[string]any{"to": farend.AnswerWithDTMF}, nil)
	id, _ := out["call_id"].(string)
	p.waitFor(t, events.CallAnswered)

	_, errText = callTool(t, cs, "press", map[string]any{"call_id": id, "digits": "9x"}, nil)
	assert.True(t, strings.HasPrefix(errText, "bad_digits:"), errText)
	_, errText = callTool(t, cs, "press", map[string]any{"call_id": id, "digits": "9", "duration_ms": 5000}, nil)
	assert.True(t, strings.HasPrefix(errText, "bad_duration:"), errText)

	out, errText = callTool(t, cs, "press", map[string]any{"call_id": id, "digits": "42", "duration_ms": 60}, nil)
	require.Empty(t, errText)
	assert.Equal(t, map[string]any{"ok": true}, out)
	e := p.waitFor(t, events.CallPressed)
	assert.Equal(t, "4", e.Data["digit"])
	assert.Equal(t, int64(60), e.Data["duration_ms"])

	callTool(t, cs, "hangup", map[string]any{"call_id": id}, nil)
	p.waitFor(t, events.CallEnded)
}

// dial's route (revision 8): an unknown route is a tool error unknown_route.
func TestDialUnknownRoute(t *testing.T) {
	cs, _ := connect(t)
	_, errText := callTool(t, cs, "dial", map[string]any{"to": farend.AnswerAndHold, "route": "nowhere"}, nil)
	assert.True(t, strings.HasPrefix(errText, "unknown_route:"), errText)
}
