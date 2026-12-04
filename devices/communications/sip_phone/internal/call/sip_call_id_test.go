package call

// sip_call_id tests (UNIT-185, CONTRACT.md revision 10, §3): every event of a
// call carries the SIP Call-ID of its dialog, as the far end received it —
// outbound from ringing on, inbound from incoming on — so a capture cut by
// Call-ID (UNIT-183) is found from phone's events.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
)

func TestOutboundEventsCarryTheSIPCallID(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)
	id, err := m.Dial(DialRequest{To: farend.AnswerWithDTMF})
	require.NoError(t, err)
	waitAnswered(t, rec, id)
	require.NoError(t, m.Press(id, "5", 0))
	pressed(t, rec, id, 1)
	m.Hangup(id)
	rec.until(t, id)

	want := fe.LastInvite.Load().CallID
	require.NotEmpty(t, want)
	es := rec.of(id)
	require.GreaterOrEqual(t, len(es), 4, "ringing, answered, pressed, ended")
	for _, e := range es {
		assert.Equal(t, want, e.Data["sip_call_id"], "%s carries the Call-ID the far end received", e.Type)
	}
}

func TestInboundEventsCarryTheSIPCallID(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), nil)
	caller := farend.NewCaller(t, phoneAddr(m))
	call, id, _ := answeredInbound(t, m, rec, caller, "8")
	m.Hangup(id)
	rec.until(t, id)

	want := call.Sess.InviteRequest.CallID().Value()
	for _, e := range rec.of(id) {
		assert.Equal(t, want, e.Data["sip_call_id"], "%s carries the caller's Call-ID", e.Type)
	}
}

// A dial whose INVITE never went out has no Call-ID to give.
func TestNoInviteNoSIPCallID(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), func(c *Config) { c.Trunk = "" })
	id, err := m.Dial(DialRequest{To: farend.AnswerAndHold})
	require.NoError(t, err, "without a trunk dial is taken and the call ends failed")
	assert.NotContains(t, ended(t, rec.until(t, id)), "sip_call_id")
}
