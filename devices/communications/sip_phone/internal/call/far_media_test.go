package call

// far_media tests (UNIT-184, CONTRACT.md revision 9, §3; expected values from
// the task): an outbound call's ended carries far_media — first_rtp_at, when
// the far end's first RTP packet arrived (absent when none did), and
// early_packets, how many arrived before the answer — counted with nobody
// listening. Early media that really played, a 183 with SDP and no RTP, and an
// answer without early media are told apart by it. Inbound calls have none.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/events"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
)

func eventTime(t *testing.T, e events.Event, field string) time.Time {
	t.Helper()
	s, ok := e.Data[field].(string)
	require.True(t, ok, "%s has no %s", e.Type, field)
	at, err := time.Parse(time.RFC3339Nano, s)
	require.NoError(t, err)
	return at
}

func ofType(t *testing.T, es []events.Event, typ string) events.Event {
	t.Helper()
	for _, e := range es {
		if e.Type == typ {
			return e
		}
	}
	t.Fatalf("no %s in %v", typ, types(es))
	return events.Event{}
}

// of is every event recorded for a call so far, in order.
func (r *recorder) of(id string) []events.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []events.Event
	for _, e := range r.all {
		if e.Subject == id {
			out = append(out, e)
		}
	}
	return out
}

func farMediaOf(t *testing.T, es []events.Event) map[string]any {
	t.Helper()
	fm, ok := ended(t, es)["far_media"].(map[string]any)
	require.True(t, ok, "an outbound call's ended carries far_media")
	return fm
}

// The far end played its early media: every packet of it before the answer,
// the first after the 183 and before the 200.
func TestFarMediaEarlyMediaThatPlayed(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), nil)
	id, err := m.Dial(DialRequest{To: farend.EarlyMediaThenAnswer})
	require.NoError(t, err)
	es := rec.until(t, id) // the far end hangs up itself

	ringing, answered := ofType(t, es, events.CallRinging), ofType(t, es, events.CallAnswered)
	assert.Equal(t, true, ringing.Data["early_media"])
	fm := farMediaOf(t, es)
	assert.Equal(t, int64(farend.EarlyToneFrames), fm["early_packets"], "the early tone, packet for packet, none of the answered one")
	first := eventTime(t, events.Event{Type: "far_media", Data: fm}, "first_rtp_at")
	assert.True(t, first.After(eventTime(t, ringing, "ringing_at")), "the first RTP came after the 183")
	assert.True(t, first.Before(eventTime(t, answered, "answered_at")), "and before the answer")
}

// A 183 with SDP and no RTP: the SDP promised early media, none came. The
// far end's first packet is after the answer.
func TestFarMediaEarlySDPWithoutRTP(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), nil)
	id, err := m.Dial(DialRequest{To: farend.EarlySDPNoMedia})
	require.NoError(t, err)
	waitAnswered(t, rec, id)
	time.Sleep(time.Duration(farend.RefreshedToneFrames)*20*time.Millisecond + 200*time.Millisecond)
	m.Hangup(id)
	rec.until(t, id)
	es := rec.of(id) // all of the call's events, those waitAnswered took off the channel too

	progress := ofType(t, es, events.CallProgress) // after the far end's plain 180
	assert.Equal(t, "183", progress.Data["kind"])
	assert.Equal(t, true, progress.Data["early_media"], "the 183 carried SDP")
	fm := farMediaOf(t, es)
	assert.Equal(t, int64(0), fm["early_packets"], "but no RTP before the answer")
	first := eventTime(t, events.Event{Type: "far_media", Data: fm}, "first_rtp_at")
	assert.False(t, first.Before(eventTime(t, ofType(t, es, events.CallAnswered), "answered_at")), "the first RTP came after the answer")
}

// An answer without early media and a far end that sends nothing: no
// first_rtp_at at all, early_packets 0 — absent, not zero time.
func TestFarMediaNoEarlyMediaNoRTP(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), nil)
	id, err := m.Dial(DialRequest{To: farend.RingThenAnswer})
	require.NoError(t, err)
	waitAnswered(t, rec, id)
	m.Hangup(id)
	rec.until(t, id)
	es := rec.of(id) // all of the call's events, those waitAnswered took off the channel too

	assert.Equal(t, false, ofType(t, es, events.CallRinging).Data["early_media"])
	fm := farMediaOf(t, es)
	assert.Equal(t, int64(0), fm["early_packets"])
	assert.NotContains(t, fm, "first_rtp_at", "no RTP came: the field is absent")
}

// A refused call has far_media too; an inbound call has none.
func TestFarMediaRefusedAndInbound(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), nil)
	id, err := m.Dial(DialRequest{To: farend.Busy})
	require.NoError(t, err)
	fm := farMediaOf(t, rec.until(t, id))
	assert.Equal(t, map[string]any{"early_packets": int64(0)}, fm)

	caller := farend.NewCaller(t, phoneAddr(m))
	_, in, _ := answeredInbound(t, m, rec, caller, "8")
	m.Hangup(in)
	assert.NotContains(t, ended(t, rec.until(t, in)), "far_media")
}
