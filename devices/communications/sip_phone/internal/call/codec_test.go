package call

// codec tests (UNIT-196, CONTRACT.md revision 13, §3; expected values from the
// task, not from this code): the G.711 agreed with the far end is named on
// ringing/progress when early media is up, on answered, and on ended (the
// last one agreed); absent while none was. A far end with PCMA early media
// and PCMU at the answer reports PCMA, then PCMU; a call refused 488 has none.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/events"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
)

func TestCodecEarlyPCMAThenAnswerPCMU(t *testing.T) {
	for name, to := range map[string]string{
		"the media moves too": farend.EarlyMediaThenAnswer,
		"the media stays":     farend.EarlyMediaThenCodec, // UNIT-249
	} {
		t.Run(name, func(t *testing.T) {
			m, rec := newPhone(t, farend.Start(t), nil)
			id, err := m.Dial(DialRequest{To: to})
			require.NoError(t, err)

			ringing := nextOf(t, rec, id)
			require.Equal(t, events.CallRinging, ringing.Type)
			assert.Equal(t, "PCMA", ringing.Data["codec"], "the 183's SDP agreed PCMA")
			answered := nextOf(t, rec, id)
			require.Equal(t, events.CallAnswered, answered.Type)
			assert.Equal(t, "PCMU", answered.Data["codec"], "the 200's SDP agreed PCMU")
			assert.Equal(t, "PCMU", ended(t, rec.until(t, id))["codec"], "ended: the last one agreed")
		})
	}
}

func TestCodecOnProgressNotOnPlainRinging(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), nil)
	id, err := m.Dial(DialRequest{To: farend.RingThenEarlyMedia})
	require.NoError(t, err)

	ringing := nextOf(t, rec, id)
	require.Equal(t, events.CallRinging, ringing.Type)
	assert.NotContains(t, ringing.Data, "codec", "a 180 without SDP agrees nothing")
	progress := nextOf(t, rec, id)
	require.Equal(t, events.CallProgress, progress.Type)
	assert.Equal(t, "PCMA", progress.Data["codec"], "the 183's SDP agreed PCMA")

	m.Hangup(id)
	assert.Equal(t, progress.Data["codec"], ended(t, rec.until(t, id))["codec"],
		"cancelled during early media: ended names what was agreed")
}

func TestCodecAbsentWhenNoneAgreed(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), nil)
	for _, to := range []string{farend.NotAcceptable, farend.Busy} {
		id, err := m.Dial(DialRequest{To: to})
		require.NoError(t, err)
		es := rec.until(t, id)
		for _, e := range es {
			assert.NotContains(t, e.Data, "codec", "%s: %s", to, e.Type)
		}
		if to == farend.NotAcceptable {
			assert.Equal(t, 488, ended(t, es)["sip_status"])
		}
	}
}

func TestCodecOnInboundCall(t *testing.T) {
	for _, tc := range []struct{ offer, want string }{{"8", "PCMA"}, {"0", "PCMU"}} {
		t.Run(tc.want, func(t *testing.T) {
			m, rec := newPhone(t, farend.Start(t), nil)
			caller := farend.NewCaller(t, phoneAddr(m))
			call := caller.Invite("100", "200", farend.OfferSDP(caller.MediaPort, tc.offer))
			in := incoming(t, rec)
			assert.NotContains(t, in.Data, "codec", "offered, not agreed yet")
			require.NoError(t, m.Answer(in.Subject))
			call.Wait(t)
			require.NoError(t, call.Err)
			answered := <-rec.ch
			require.Equal(t, events.CallAnswered, answered.Type)
			assert.Equal(t, tc.want, answered.Data["codec"])
			m.Hangup(in.Subject)
			assert.Equal(t, tc.want, ended(t, rec.until(t, in.Subject))["codec"])
		})
	}

	// Declined while ringing: no 200, nothing agreed.
	m, rec := newPhone(t, farend.Start(t), nil)
	caller := farend.NewCaller(t, phoneAddr(m))
	caller.Invite("100", "200", farend.OfferSDP(caller.MediaPort, "8"))
	id := incoming(t, rec).Subject
	m.Hangup(id)
	assert.NotContains(t, ended(t, rec.until(t, id)), "codec")
}
