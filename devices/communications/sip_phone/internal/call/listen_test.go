package call

// listen tests (contract revision 3, §2.3; expected values from the task, not
// from this code): after answer the far end's G.711 arrives at the listener
// byte-for-byte and in order, with the call's payload type, phone's own
// sequence (+1 per packet) and timestamp (the far end's step, +160 per 20 ms
// packet here; revision 11 keeps its silent gaps), one SSRC per call; a second listen moves the stream to the new destination and the
// old one gets nothing; to:"" stops it; hangup stops it. Before answered the
// call refuses with not_answered, an unknown id with unknown_call, and a
// target that is not a resolvable host:port with bad_target.

import (
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	pionrtp "github.com/pion/rtp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/events"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
)

// readRTP reads n RTP packets from a loopback listener.
func readRTP(t *testing.T, conn net.PacketConn, n int, timeout time.Duration) []pionrtp.Packet {
	t.Helper()
	var out []pionrtp.Packet
	for i := 0; i < n; i++ {
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(timeout)))
		buf := make([]byte, 1500)
		recv, _, err := conn.ReadFrom(buf)
		require.NoErrorf(t, err, "packet %d of %d must arrive", i+1, n)
		var p pionrtp.Packet
		require.NoError(t, p.Unmarshal(buf[:recv]))
		out = append(out, p)
	}
	return out
}

// noMoreRTP asserts that no RTP packet arrives within the wait.
func noMoreRTP(t *testing.T, conn net.PacketConn, wait time.Duration) {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(wait)))
	_, _, err := conn.ReadFrom(make([]byte, 1500))
	assert.Error(t, err, "expected no more RTP")
}

func listenCode(t *testing.T, m *Manager, callID, to string) string {
	t.Helper()
	err := m.Listen(callID, to)
	var e *Error
	require.True(t, errors.As(err, &e), "%v", err)
	return e.Code
}

func waitAnswered(t *testing.T, rec *recorder, id string) {
	t.Helper()
	for e := range rec.ch {
		if e.Subject == id && e.Type == events.CallAnswered {
			return
		}
	}
	t.Fatal("no answered event")
}

func TestListenStreamsFarEndAudio(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)

	id, err := m.Dial(DialRequest{To: farend.AnswerAndHold})
	require.NoError(t, err)
	waitAnswered(t, rec, id)
	require.True(t, m.Get(id).Answered())

	a, aPort := farend.ListenUDP(t)
	b, bPort := farend.ListenUDP(t)
	require.NoError(t, m.Listen(id, fmt.Sprintf("127.0.0.1:%d", aPort)))

	// A 20 ms G.711 frame: 160 bytes, known content.
	payload := make([]byte, 160)
	for i := range payload {
		payload[i] = byte(i*7 + 13)
	}

	// 50 known G.711 packets from the far end...
	fe.SendRTP(t, 50, payload)
	got := readRTP(t, a, 50, time.Second)

	// ...arrive at the listener byte-for-byte, in order, with the call's
	// payload type and phone's own headers.
	for i, p := range got {
		assert.Equal(t, uint8(8), p.PayloadType, "packet %d: the call carries PCMA per its SDP answer", i)
		assert.Equal(t, payload, p.Payload, "packet %d: the payload bytes must be unchanged", i)
		if i > 0 {
			assert.Equal(t, got[i-1].SequenceNumber+1, p.SequenceNumber, "packet %d: seq must advance by 1", i)
			assert.Equal(t, got[i-1].Timestamp+160, p.Timestamp, "packet %d: timestamp must advance by 160", i)
		}
		assert.Equal(t, got[0].SSRC, p.SSRC, "packet %d: one SSRC per call", i)
	}

	// A second listen moves the stream to the new destination...
	require.NoError(t, m.Listen(id, fmt.Sprintf("127.0.0.1:%d", bPort)))
	fe.SendRTP(t, 20, payload)
	moved := readRTP(t, b, 20, time.Second)
	assert.Equal(t, payload, moved[len(moved)-1].Payload, "the moved stream must still carry the bytes")
	noMoreRTP(t, a, 300*time.Millisecond)

	// ...and an empty to stops it: nothing more is sent anywhere.
	require.NoError(t, m.Listen(id, ""))
	fe.SendRTP(t, 10, payload)
	noMoreRTP(t, b, 300*time.Millisecond)
	noMoreRTP(t, a, 300*time.Millisecond)

	// Sending stops with the call.
	require.NoError(t, m.Listen(id, fmt.Sprintf("127.0.0.1:%d", bPort)))
	m.Hangup(id)
	rec.until(t, id)
	fe.SendRTP(t, 5, payload)
	noMoreRTP(t, b, 300*time.Millisecond)
}

// A far end that sends nothing through a silence, its timestamp jumping by
// it, is heard through listen with the same jump (revision 11, UNIT-195).
func TestListenKeepsFarEndSilence(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)

	id, err := m.Dial(DialRequest{To: farend.AnswerAndHold})
	require.NoError(t, err)
	waitAnswered(t, rec, id)
	ln, port := farend.ListenUDP(t)
	require.NoError(t, m.Listen(id, fmt.Sprintf("127.0.0.1:%d", port)))

	payload := make([]byte, 160)
	fe.SendRTPFrom(t, 0, 0, 10, payload)
	before := readRTP(t, ln, 10, time.Second)
	time.Sleep(400 * time.Millisecond)
	// 400 ms of silence: seq +1, timestamp +3200 past the next 20 ms frame.
	fe.SendRTPFrom(t, 10, 10*160+3200, 10, payload)
	after := readRTP(t, ln, 10, time.Second)

	assert.Equal(t, before[9].SequenceNumber+1, after[0].SequenceNumber, "seq stays contiguous")
	assert.Equal(t, before[0].SSRC, after[0].SSRC, "one SSRC per call")
	assert.Equal(t, uint32(160+3200), after[0].Timestamp-before[9].Timestamp, "the silence keeps its length")
	m.Hangup(id)
	rec.until(t, id)
}

// A far end that sends nothing through a pause and whose timestamp stands
// still meanwhile (UNIT-250): what it says after it is placed when it came.
func TestListenPlacesSoundAfterAnUnsaidPause(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)

	id, err := m.Dial(DialRequest{To: farend.AnswerAndHold})
	require.NoError(t, err)
	t.Cleanup(func() { m.Hangup(id) })
	waitAnswered(t, rec, id)
	ln, port := farend.ListenUDP(t)
	require.NoError(t, m.Listen(id, fmt.Sprintf("127.0.0.1:%d", port)))

	payload := make([]byte, 160)
	start := time.Now()
	fe.SendRTPFrom(t, 0, 0, 1, payload)
	first := readRTP(t, ln, 1, time.Second)[0]
	time.Sleep(800 * time.Millisecond)
	paused := time.Since(start)
	fe.SendRTPFrom(t, 1, 160, 2, payload)
	after := readRTP(t, ln, 2, time.Second)

	placed := time.Duration(after[0].Timestamp-first.Timestamp) * time.Second / 8000
	assert.InDelta(t, paused.Seconds(), placed.Seconds(), 0.1, "the pause keeps its length")
	assert.Equal(t, after[0].Timestamp+160, after[1].Timestamp, "then the far end's own step")
	assert.Equal(t, first.SequenceNumber+1, after[0].SequenceNumber, "seq stays contiguous")
	m.Hangup(id)
	rec.until(t, id)
}

func TestListenRefusals(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)

	assert.Equal(t, CodeUnknownCall, listenCode(t, m, "call-ffffffff", "127.0.0.1:42000"))

	// Ringing, not answered: listen is refused with its code.
	id, err := m.Dial(DialRequest{To: farend.RingForever})
	require.NoError(t, err)
	first := <-rec.ch
	require.Equal(t, events.CallRinging, first.Type)
	assert.Equal(t, CodeNotAnswered, listenCode(t, m, id, "127.0.0.1:42000"))
	m.Hangup(id)
	rec.until(t, id)

	// Answered: only a bad target is refused.
	id, err = m.Dial(DialRequest{To: farend.AnswerAndHold})
	require.NoError(t, err)
	waitAnswered(t, rec, id)
	for _, to := range []string{"x", "127.0.0.1", ":42000", "127.0.0.1:99999"} {
		assert.Equal(t, CodeBadTarget, listenCode(t, m, id, to), "to=%q", to)
	}
	// A bad target leaves the call listening to nothing, still usable.
	_, lnPort := farend.ListenUDP(t)
	require.NoError(t, m.Listen(id, fmt.Sprintf("127.0.0.1:%d", lnPort)))
	m.Hangup(id)
	rec.until(t, id)
}
