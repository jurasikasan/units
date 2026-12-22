package call

// A far end that sends the G.711 it did not agree to (UNIT-249, CONTRACT.md
// revision 19, §2.3; expected values from the task, not from this code): each
// packet of PCMA or PCMU reaches listen under its own payload type, whatever
// the SDP answer put first, on an outbound call and an inbound one;
// telephone-event and comfort noise do not; what phone sends stays the agreed
// codec, and so does codec on the events.

import (
	"fmt"
	"net"
	"testing"
	"time"

	pionrtp "github.com/pion/rtp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
)

// ramp is a 20 ms G.711 frame of known bytes.
func ramp() []byte {
	b := make([]byte, 160)
	for i := range b {
		b[i] = byte(i*7 + 13)
	}
	return b
}

// assertOneStream holds packets to one SSRC, sequence +1, timestamp +160 and
// the payload given.
func assertOneStream(t *testing.T, got []pionrtp.Packet, payload []byte) {
	t.Helper()
	for i, p := range got {
		assert.Equal(t, payload, p.Payload, "packet %d: bytes unchanged", i)
		if i > 0 {
			assert.Equal(t, got[0].SSRC, p.SSRC, "packet %d: one SSRC", i)
			assert.Equal(t, got[i-1].SequenceNumber+1, p.SequenceNumber, "packet %d: seq +1", i)
			assert.Equal(t, got[i-1].Timestamp+160, p.Timestamp, "packet %d: timestamp +160", i)
		}
	}
}

func TestFarEndAnswersPCMASendsPCMU(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)
	id, err := m.Dial(DialRequest{To: farend.AnswerAndHold}) // answers PCMA alone
	require.NoError(t, err)
	t.Cleanup(func() { m.Hangup(id) })
	waitAnswered(t, rec, id)
	ear, port := farend.ListenUDP(t)
	require.NoError(t, m.Listen(id, fmt.Sprintf("127.0.0.1:%d", port)))

	payload := ramp()
	fe.SendRTPType(t, 0, 0, 0, 20, payload)
	got := readRTP(t, ear, 20, time.Second)
	assertOneStream(t, got, payload)
	for i, p := range got {
		assert.Equal(t, uint8(0), p.PayloadType, "packet %d is PCMU, as it came", i)
	}

	m.Hangup(id)
	assert.Equal(t, "PCMA", ended(t, rec.until(t, id))["codec"], "codec is what was agreed")
}

func TestFarEndChangesG711MidCallWithNoSDP(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)
	id, err := m.Dial(DialRequest{To: farend.AnswerAndHold})
	require.NoError(t, err)
	t.Cleanup(func() { m.Hangup(id) })
	waitAnswered(t, rec, id)
	ear, port := farend.ListenUDP(t)
	require.NoError(t, m.Listen(id, fmt.Sprintf("127.0.0.1:%d", port)))

	payload := ramp()
	fe.SendRTPType(t, 8, 0, 0, 10, payload)
	before := readRTP(t, ear, 10, time.Second)
	fe.SendRTPType(t, 101, 10, 10*160, 3, payload[:4]) // telephone-event
	fe.SendRTPType(t, 13, 13, 10*160, 3, payload[:1])  // comfort noise
	fe.SendRTPType(t, 0, 16, 10*160, 10, payload)
	after := readRTP(t, ear, 10, time.Second)
	noMoreRTP(t, ear, 200*time.Millisecond)

	assertOneStream(t, append(before, after...), payload)
	for i := range before {
		assert.Equal(t, uint8(8), before[i].PayloadType, "packet %d before the change", i)
		assert.Equal(t, uint8(0), after[i].PayloadType, "packet %d after the change", i)
	}
	m.Hangup(id)
	rec.until(t, id)
}

// The same on an inbound call, and what phone sends stays the agreed codec.
func TestCallerSendsTheOtherG711(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), nil)
	caller := farend.NewCaller(t, phoneAddr(m))
	_, id, _ := answeredInbound(t, m, rec, caller, "8") // PCMA agreed
	t.Cleanup(func() { m.Hangup(id) })
	ear, port := farend.ListenUDP(t)
	require.NoError(t, m.Listen(id, fmt.Sprintf("127.0.0.1:%d", port)))

	payload := ramp()
	dst := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: m.Get(id).Media().LocalPort()}
	for i := 0; i < 10; i++ {
		buf, err := (&pionrtp.Packet{
			Header:  pionrtp.Header{Version: 2, PayloadType: 0, SequenceNumber: uint16(i), Timestamp: uint32(i) * 160, SSRC: 7},
			Payload: payload,
		}).Marshal()
		require.NoError(t, err)
		_, err = caller.Media.WriteToUDP(buf, dst)
		require.NoError(t, err)
	}
	got := readRTP(t, ear, 10, time.Second)
	assertOneStream(t, got, payload)
	for i, p := range got {
		assert.Equal(t, uint8(0), p.PayloadType, "packet %d is PCMU, as it came", i)
	}
	// The silence that holds the line, sent after the PCMU came in.
	for i, p := range readRTP(t, caller.Media, 10, time.Second) {
		assert.Equal(t, uint8(8), p.PayloadType, "packet %d to the caller: PCMA, as agreed", i)
	}
	m.Hangup(id)
	rec.until(t, id)
}
