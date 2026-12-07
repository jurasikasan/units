package rtp

// The listen egress keeps the far end's media time (CONTRACT.md revision 11,
// §2.3, UNIT-195; expected values from the task, not from this code): its
// timestamp advances by the far end's own step between received packets, so
// a sender's silence — no RTP, its timestamp jumping — comes out as the same
// jump; sequence contiguous, one SSRC. A new far-end SSRC or a step that
// means nothing never moves the clock backwards: across it the egress
// advances by the arrival time.

import (
	"net"
	"testing"
	"time"

	pionrtp "github.com/pion/rtp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// egress is an Out sending to a loopback listener, fed by hand.
type egress struct {
	t    *testing.T
	out  *Out
	conn net.PacketConn
	at   time.Time
}

func newEgress(t *testing.T) *egress {
	t.Helper()
	s, err := NewSession(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9}, 0, 0, PayloadTypePCMA)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	out := s.NewOut()
	out.SetDest(conn.LocalAddr().(*net.UDPAddr))
	return &egress{t: t, out: out, conn: conn, at: time.Unix(1_700_000_000, 0)}
}

// feed hands the egress one far-end packet that arrived after wait, and
// returns what the listener got.
func (e *egress) feed(wait time.Duration, ssrc, ts uint32, marker bool) pionrtp.Packet {
	e.t.Helper()
	e.at = e.at.Add(wait)
	in := &pionrtp.Packet{
		Header:  pionrtp.Header{Version: 2, PayloadType: 8, SSRC: ssrc, Timestamp: ts, Marker: marker},
		Payload: make([]byte, 160),
	}
	e.out.Send(PayloadTypePCMA, in, e.at)
	require.NoError(e.t, e.conn.SetReadDeadline(time.Now().Add(time.Second)))
	buf := make([]byte, 1500)
	n, _, err := e.conn.ReadFrom(buf)
	require.NoError(e.t, err)
	var p pionrtp.Packet
	require.NoError(e.t, p.Unmarshal(buf[:n]))
	return p
}

// tone feeds n 20 ms packets of one far-end stream from ts on, paced.
func (e *egress) tone(n int, ssrc, ts uint32) []pionrtp.Packet {
	var got []pionrtp.Packet
	for i := 0; i < n; i++ {
		got = append(got, e.feed(20*time.Millisecond, ssrc, ts+uint32(i)*160, false))
	}
	return got
}

func assertContiguous(t *testing.T, got []pionrtp.Packet) {
	t.Helper()
	for i := 1; i < len(got); i++ {
		assert.Equal(t, got[i-1].SequenceNumber+1, got[i].SequenceNumber, "packet %d: seq +1", i)
		assert.Equal(t, got[0].SSRC, got[i].SSRC, "packet %d: one SSRC", i)
	}
}

// The task's check: 1 s tone, 4 s nothing with the far end's timestamp moving
// 32000, 1 s tone → listen's output jumps 32000 ±160.
func TestOutKeepsSilentGap(t *testing.T) {
	e := newEgress(t)
	const ssrc = 0xEA21E
	first := e.tone(50, ssrc, 1000)
	last := first[49].Timestamp
	// The far end's next packet is 4 s of silence later: its timestamp says
	// so, and it arrives 4 s after the last one.
	gapTS := uint32(1000 + 49*160 + 32000)
	resumed := e.feed(4*time.Second, ssrc, gapTS, true)
	second := append([]pionrtp.Packet{resumed}, e.tone(49, ssrc, gapTS+160)...)

	all := append(first, second...)
	assertContiguous(t, all)
	for i := 1; i < 50; i++ {
		assert.Equal(t, first[i-1].Timestamp+160, first[i].Timestamp, "tone packet %d: +160", i)
	}
	assert.InDelta(t, 32000, int64(resumed.Timestamp-last), 160, "the gap comes out as the far end's jump")
	assert.True(t, resumed.Marker, "the far end's marker on the first packet after silence goes on")
	for i := 1; i < 50; i++ {
		assert.Equal(t, second[i-1].Timestamp+160, second[i].Timestamp, "second tone packet %d: +160", i)
	}
}

// A burst that arrives late (the network held it) keeps the far end's own
// steps: the time between arrivals is not media time.
func TestOutBurstKeepsFarSteps(t *testing.T) {
	e := newEgress(t)
	e.tone(5, 7, 0)
	a := e.feed(2*time.Second, 7, 5*160, false)
	b := e.feed(0, 7, 6*160, false)
	c := e.feed(0, 7, 7*160, false)
	assert.Equal(t, a.Timestamp+160, b.Timestamp)
	assert.Equal(t, b.Timestamp+160, c.Timestamp)
}

// A new far-end stream, or a step backwards or absurdly ahead, advances the
// egress by the arrival time, never backwards; sequence stays contiguous.
func TestOutNewStreamOrNonsenseStepFollowsArrival(t *testing.T) {
	for _, tc := range []struct {
		name string
		ssrc uint32
		ts   uint32
		wait time.Duration
		want uint32
	}{
		{"new SSRC, its timestamp far behind", 2, 5, 300 * time.Millisecond, 2400},
		{"new SSRC, at once", 2, 1 << 31, 0, 160},
		{"same SSRC, a step backwards", 1, 100, 60 * time.Millisecond, 480},
		{"same SSRC, the same timestamp again", 1, 160_000 + 49*160, 20 * time.Millisecond, 160},
		{"same SSRC, hours ahead in 40 ms", 1, 160_000 + 49*160 + 8000*3600, 40 * time.Millisecond, 320},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEgress(t)
			before := e.tone(50, 1, 160_000)
			after := e.feed(tc.wait, tc.ssrc, tc.ts, false)
			assertContiguous(t, append(before, after))
			assert.Equal(t, tc.want, after.Timestamp-before[49].Timestamp)
		})
	}
}

// The clock runs while nobody listens: a listen that starts later carries on
// in the far end's time, not where the last sent packet left it.
func TestOutClockRunsWhileStopped(t *testing.T) {
	e := newEgress(t)
	before := e.tone(10, 1, 0)
	e.out.SetDest(nil)
	for i := 10; i < 60; i++ {
		e.out.Send(PayloadTypePCMA, &pionrtp.Packet{
			Header:  pionrtp.Header{Version: 2, PayloadType: 8, SSRC: 1, Timestamp: uint32(i) * 160},
			Payload: make([]byte, 160),
		}, e.at.Add(time.Duration(i-9)*20*time.Millisecond))
	}
	e.at = e.at.Add(50 * 20 * time.Millisecond)
	e.out.SetDest(e.conn.LocalAddr().(*net.UDPAddr))
	after := e.feed(20*time.Millisecond, 1, 60*160, false)
	assert.Equal(t, before[9].SequenceNumber+1, after.SequenceNumber, "seq counts what was sent")
	assert.Equal(t, uint32(51*160), after.Timestamp-before[9].Timestamp, "timestamp counts the far end's time")
}
