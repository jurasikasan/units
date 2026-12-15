package call

// first_response tests (UNIT-212, CONTRACT.md revision 18, §3.5; expected
// values from the task): an outbound call's ended carries first_response
// {code, at}, the first SIP response of any kind to its INVITE, and has none
// when nothing came back. A trunk that sent 100 Trying and then nothing is
// told from one that sent nothing at all.

import (
	"testing"
	"time"

	"github.com/emiago/sipgo/sip"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/events"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
)

func firstResponseOf(t *testing.T, es []events.Event) map[string]any {
	t.Helper()
	fr, ok := ended(t, es)["first_response"].(map[string]any)
	require.True(t, ok, "ended carries first_response")
	return fr
}

// Nothing came back, not even 100 Trying: the INVITE times out (Timer B),
// the call fails with no status and no first_response. T1 is shortened for
// this test only, so Timer B (64*T1) is not half a minute.
func TestFirstResponseNoneCame(t *testing.T) {
	sip.SetTimers(20*time.Millisecond, 4*time.Second, 5*time.Second)
	t.Cleanup(func() { sip.SetTimers(500*time.Millisecond, 4*time.Second, 5*time.Second) })

	silent := farend.StartSilent(t)
	m, rec := newPhone(t, &farend.FarEnd{Addr: silent.Addr}, nil)
	start := time.Now()
	id, err := m.Dial(DialRequest{To: farend.RingForever, RingTimeout: 500 * time.Millisecond})
	require.NoError(t, err)
	es := rec.until(t, id)

	assert.Equal(t, []string{events.CallEnded}, types(es), "no ringing: nothing came")
	d := ended(t, es)
	assert.Equal(t, 0, d["sip_status"])
	assert.NotContains(t, d, "first_response", "no response came: the field is absent")
	assert.Contains(t, d, "far_media", "still an outbound call's ended")
	assert.Greater(t, silent.Invites.Load(), int32(1), "phone retransmitted the INVITE into the silence")
	assert.GreaterOrEqual(t, time.Since(start), 64*20*time.Millisecond, "ended only once the INVITE timed out")
}

// 100 Trying and then nothing: the trunk took the INVITE, the far end never
// rang. The ring timeout ends it as no-answer, and first_response says 100.
func TestFirstResponseTryingOnly(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)
	before := time.Now().UTC()
	id, err := m.Dial(DialRequest{To: farend.TryingOnly, RingTimeout: time.Second})
	require.NoError(t, err)
	es := rec.until(t, id)

	assert.Equal(t, []string{events.CallEnded}, types(es), "100 is no ringing")
	d := ended(t, es)
	assert.Equal(t, NoAnswer, d["reason"])
	fr := firstResponseOf(t, es)
	assert.Equal(t, 100, fr["code"])
	at := eventTime(t, events.Event{Type: "first_response", Data: fr}, "at")
	assert.False(t, at.Before(before), "at is when it came")
	assert.True(t, fe.Cancelled.Load(), "phone cancelled at the ring timeout")
}

// The first response counts, not the one that ended the call: a far end that
// rings and then is busy has 180 first; one that answers has 180 too, not
// the 200.
func TestFirstResponseIsTheFirst(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), nil)

	id, err := m.Dial(DialRequest{To: farend.Busy})
	require.NoError(t, err)
	es := rec.until(t, id)
	assert.Equal(t, 486, ended(t, es)["sip_status"])
	assert.Equal(t, 180, firstResponseOf(t, es)["code"])
	ringingAt := eventTime(t, ofType(t, es, events.CallRinging), "ringing_at")
	at := eventTime(t, events.Event{Type: "first_response", Data: firstResponseOf(t, es)}, "at")
	assert.False(t, at.After(ringingAt), "the 180 is ringing's, noted no later")

	id, err = m.Dial(DialRequest{To: farend.AnswerThenBye})
	require.NoError(t, err)
	es = rec.until(t, id)
	assert.Equal(t, RemoteHangup, ended(t, es)["reason"])
	assert.Equal(t, 180, firstResponseOf(t, es)["code"])
}

// The far end's 407 is a response too: an authenticated call's first is the
// challenge, not what came after the credentials.
func TestFirstResponseAuthChallenge(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), nil)
	id, err := m.Dial(DialRequest{To: farend.Auth})
	require.NoError(t, err)
	es := rec.until(t, id)
	assert.Equal(t, RemoteHangup, ended(t, es)["reason"])
	assert.Equal(t, 407, firstResponseOf(t, es)["code"])
}

// An inbound call has no INVITE of ours: no first_response.
func TestFirstResponseNotOnInbound(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), nil)
	caller := farend.NewCaller(t, phoneAddr(m))
	_, in, _ := answeredInbound(t, m, rec, caller, "8")
	m.Hangup(in)
	assert.NotContains(t, ended(t, rec.until(t, in)), "first_response")
}
