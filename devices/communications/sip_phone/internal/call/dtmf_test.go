package call

// press tests (UNIT-168, CONTRACT.md revision 7, §2.7; expected values from
// the task): digits pressed on an answered call reach the far end in the order
// pressed — as RFC 4733 telephone-events under the payload type the SDP agreed
// when it agreed one, with no audio interleaved while a digit is on; as the
// digit's two tones in the call's G.711 when it did not — and each is
// reported as phone.call.pressed with digit, method, pressed_at and
// duration_ms. The far end (farend.AnswerWithDTMF, AnswerInband) logs what it
// took off the line.

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/events"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/rtp"
)

// pressed reads n phone.call.pressed events of a call, in order.
func pressed(t *testing.T, rec *recorder, id string, n int) []events.Event {
	t.Helper()
	var out []events.Event
	deadline := time.After(10 * time.Second)
	for len(out) < n {
		select {
		case e := <-rec.ch:
			if e.Subject == id && e.Type == events.CallPressed {
				out = append(out, e)
			}
		case <-deadline:
			t.Fatalf("%d of %d pressed events", len(out), n)
		}
	}
	return out
}

func pressCode(t *testing.T, err error) string {
	t.Helper()
	var e *Error
	require.True(t, errors.As(err, &e), "%v", err)
	return e.Code
}

// heardDigits waits until the far end has taken n digits off the line.
func heardDigits(t *testing.T, log *farend.DTMFLog, n int) []farend.HeardDigit {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for len(log.Digits()) < n {
		if time.Now().After(deadline) {
			t.Fatalf("the far end heard %q, want %d digits", log.String(), n)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return log.Digits()
}

func dialAnswered(t *testing.T, m *Manager, rec *recorder, to string) string {
	t.Helper()
	id, err := m.Dial(DialRequest{To: to})
	require.NoError(t, err)
	waitAnswered(t, rec, id)
	return id
}

func TestPressSendsTelephoneEventsInOrder(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)
	id := dialAnswered(t, m, rec, farend.AnswerWithDTMF)

	require.NoError(t, m.Press(id, "1#9", 0))
	require.NoError(t, m.Press(id, "a0", 160*time.Millisecond), "lower-case A-D are the same keys")

	evs := pressed(t, rec, id, 5)
	got := heardDigits(t, fe.DTMF, 5)
	assert.Equal(t, "1#9A0", fe.DTMF.String(), "the far end hears the digits in the order pressed")
	wantMs := []int{100, 100, 100, 160, 160}
	var prev time.Time
	for i, d := range got {
		assert.Equal(t, rtp.MethodRFC4733, d.Method)
		assert.True(t, d.Marker, "digit %d: the event's first packet carries the marker", i)
		assert.Equal(t, wantMs[i], d.Ms, "digit %d: duration in the end packet", i)

		e := evs[i]
		assert.Equal(t, string("1#9A0"[i]), e.Data["digit"])
		assert.Equal(t, rtp.MethodRFC4733, e.Data["method"])
		assert.Equal(t, int64(wantMs[i]), e.Data["duration_ms"])
		at, err := time.Parse(time.RFC3339Nano, e.Data["pressed_at"].(string))
		require.NoError(t, err)
		assert.WithinDuration(t, d.At, at, 30*time.Millisecond, "pressed_at is when the digit went on the line")
		if i > 0 {
			assert.GreaterOrEqual(t, at.Sub(prev), time.Duration(wantMs[i-1])*time.Millisecond+PressGap-10*time.Millisecond,
				"a digit, then the gap, then the next")
		}
		prev = at
	}
	assert.Zero(t, fe.DTMF.Interleaved(), "no audio on the stream while a digit is on")

	m.Hangup(id)
	rec.until(t, id)
}

func TestPressInbandWithoutTelephoneEvent(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)
	id := dialAnswered(t, m, rec, farend.AnswerInband)

	require.NoError(t, m.Press(id, "5*D", 0))
	evs := pressed(t, rec, id, 3)
	heardDigits(t, fe.DTMF, 3)
	assert.Equal(t, "5*D", fe.DTMF.String(), "the far end hears the tones in the order pressed")
	for i, d := range fe.DTMF.Digits() {
		assert.Equal(t, rtp.MethodInband, d.Method)
		assert.InDelta(t, 100, d.Ms, 20, "digit %d: the tones last the press", i)
		assert.Equal(t, rtp.MethodInband, evs[i].Data["method"])
	}

	m.Hangup(id)
	rec.until(t, id)
}

// An inbound caller that offered telephone-event gets it back under its own
// number, and a press goes as events with that number.
func TestPressOnInboundCallUsesTheCallersEventType(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), nil)
	caller := farend.NewCaller(t, phoneAddr(m))
	call, id, _ := answeredInbound(t, m, rec, caller, "8", "100")
	assert.Equal(t, []string{"8", "100"}, sdpCodecs(t, response(t, call, 200).Body()))

	log := &farend.DTMFLog{EventPT: farend.CallerDTMFPayloadType}
	go farend.ReadDTMF(caller.Media, log)
	require.NoError(t, m.Press(id, "7", 0))
	pressed(t, rec, id, 1)
	d := heardDigits(t, log, 1)
	assert.Equal(t, byte('7'), d[0].Digit)
	assert.Equal(t, rtp.MethodRFC4733, d[0].Method)

	m.Hangup(id)
	rec.until(t, id)
}

func TestPressRefusals(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)

	assert.Equal(t, CodeUnknownCall, pressCode(t, m.Press("call-ffffffff", "1", 0)))

	ringing, err := m.Dial(DialRequest{To: farend.RingForever})
	require.NoError(t, err)
	assert.Equal(t, CodeNotAnswered, pressCode(t, m.Press(ringing, "1", 0)))
	m.Hangup(ringing)
	rec.until(t, ringing)

	id := dialAnswered(t, m, rec, farend.AnswerAndHold)
	for _, digits := range []string{"", "12x", "1 2", strings.Repeat("1", PressMaxDigits+1)} {
		assert.Equal(t, CodeBadDigits, pressCode(t, m.Press(id, digits, 0)), "digits %q", digits)
	}
	for _, dur := range []time.Duration{PressMin - time.Millisecond, PressMax + time.Millisecond} {
		assert.Equal(t, CodeBadDuration, pressCode(t, m.Press(id, "1", dur)), "duration %v", dur)
	}

	// One press on the line, pressQueue waiting: the next is refused.
	for i := 0; i <= pressQueue; i++ {
		require.NoError(t, m.Press(id, "1", PressMax))
		if i == 0 {
			time.Sleep(50 * time.Millisecond) // the worker takes the first off the queue
		}
	}
	assert.Equal(t, CodeBusy, pressCode(t, m.Press(id, "1", PressMax)))

	m.Hangup(id)
	evs := rec.until(t, id)
	n := 0
	for _, e := range evs {
		if e.Type == events.CallPressed {
			n++
		}
	}
	assert.Zero(t, n, "a digit cut short by the hangup is not reported")
}
