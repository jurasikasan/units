package rtp

// The listen egress across a pause the far end's timestamp does not say
// (UNIT-250, CONTRACT.md revision 20, §2.3; expected values from the task and
// the recorded call in it, not from this code): the sound after it is placed
// when it came. A network stall, whose first packet looks the same, leaves
// the clock at the call's time once its backlog has come. A timestamp that
// does say the pause (UNIT-195) goes out at once, as before.

import (
	"net"
	"testing"
	"time"

	pionrtp "github.com/pion/rtp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const frame = 20 * time.Millisecond

// arrival is one far-end packet: when it came since the call's first, and its
// timestamp.
type arrival struct {
	at time.Duration
	ts uint32
}

// speech is n paced 20 ms packets from at on, the first with timestamp ts.
func speech(n int, at time.Duration, ts uint32) []arrival {
	var out []arrival
	for i := 0; i < n; i++ {
		out = append(out, arrival{at + time.Duration(i)*frame, ts + uint32(i)*160})
	}
	return out
}

// play feeds the arrivals on a clock of their own (the hold's timer runs only
// after the last of them) and returns what the listener got, one packet for
// each arrival, and how many holds began.
func play(t *testing.T, in []arrival) ([]pionrtp.Packet, int) {
	t.Helper()
	e := newEgress(t)
	holds := 0
	var expire func()
	e.out.after = func(_ time.Duration, f func()) { holds++; expire = f }
	// Read as it is sent: a long call would overrun the socket's buffer.
	got := make([]pionrtp.Packet, 0, len(in))
	read := make(chan error, 1)
	go func() {
		buf := make([]byte, 1500)
		for len(got) < len(in) {
			_ = e.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			n, _, err := e.conn.ReadFrom(buf)
			if err != nil {
				read <- err
				return
			}
			var p pionrtp.Packet
			if err := p.Unmarshal(append([]byte(nil), buf[:n]...)); err != nil {
				read <- err
				return
			}
			got = append(got, p)
		}
		read <- nil
	}()
	for i, a := range in {
		e.out.Send(&pionrtp.Packet{
			Header:  pionrtp.Header{Version: 2, PayloadType: 8, SSRC: 1, Timestamp: a.ts},
			Payload: []byte{byte(a.ts / 160)},
		}, e.at.Add(a.at))
		if i%50 == 49 {
			time.Sleep(time.Millisecond)
		}
	}
	if expire != nil {
		expire()
	}
	require.NoError(t, <-read, "%d of %d packets came", len(got), len(in))
	for i := range in {
		require.Equal(t, byte(in[i].ts/160), got[i].Payload[0], "packet %d: in order, its own payload", i)
	}
	assertContiguous(t, got)
	return got, holds
}

// clockAt is where the listener places p, since the call's first packet.
func clockAt(first, p pionrtp.Packet) time.Duration {
	return time.Duration(p.Timestamp-first.Timestamp) * time.Second / sampleRate8kHz
}

func assertPlaced(t *testing.T, in []arrival, got []pionrtp.Packet, from int, within time.Duration) {
	t.Helper()
	for i := from; i < len(in); i++ {
		assert.InDelta(t, in[i].at.Seconds(), clockAt(got[0], got[i]).Seconds(), within.Seconds(), "packet %d is placed when it came", i)
	}
}

func TestOutPauseTheTimestampDoesNotSay(t *testing.T) {
	in := speech(50, 0, 0)
	in = append(in, speech(50, 49*frame+2*time.Second, 50*160)...)
	got, _ := play(t, in)
	assertPlaced(t, in, got, 0, time.Millisecond)
}

// With the real timer and one packet after the pause, nothing behind it.
func TestOutPauseThenOnePacket(t *testing.T) {
	e := newEgress(t)
	first := e.tone(50, 1, 0)
	after := e.feed(2*time.Second, 1, 50*160, false)
	assert.Equal(t, 49*frame+2*time.Second, clockAt(first[0], after))
}

// The recorded call's five pauses, 5.8 s in all, the timestamp one frame on
// across each.
func TestOutManyPauses(t *testing.T) {
	in := speech(30, 0, 0)
	for _, pause := range []time.Duration{800, 2010, 1140, 830, 1060} {
		last := in[len(in)-1]
		in = append(in, speech(30, last.at+pause*time.Millisecond, last.ts+160)...)
	}
	got, _ := play(t, in)
	assertPlaced(t, in, got, 0, 20*time.Millisecond)
}

// Pauses each too short to notice add up; the clock is never far behind.
func TestOutShortPausesDoNotAddUp(t *testing.T) {
	in := speech(5, 0, 0)
	for i := 0; i < 40; i++ {
		last := in[len(in)-1]
		in = append(in, speech(5, last.at+50*time.Millisecond, last.ts+160)...)
	}
	got, _ := play(t, in)
	assertPlaced(t, in, got, 0, 65*time.Millisecond)
}

// The first packet after a pause late itself, the next on time: still a
// pause, and the late one is not left at the time before it.
func TestOutPauseWithJitterAfterIt(t *testing.T) {
	for _, late := range []time.Duration{10 * time.Millisecond, 19 * time.Millisecond, 30 * time.Millisecond} {
		t.Run(late.String(), func(t *testing.T) {
			in := speech(50, 0, 0)
			rest := speech(50, 49*frame+2*time.Second, 50*160)
			rest[0].at += late
			rest[1].at = max(rest[1].at, rest[0].at)
			in = append(in, rest...)
			got, _ := play(t, in)
			assertPlaced(t, in, got, 0, 35*time.Millisecond)
		})
	}
}

// stalled is speech of n packets of which none arrives from stall on for
// length; then what was held up comes one every drain, until it has caught up.
func stalled(n int, stall, length, drain time.Duration) []arrival {
	in := speech(n, 0, 0)
	free := stall + length
	for i := range in {
		if in[i].at >= stall && in[i].at < free {
			in[i].at = free
			free += drain
		}
	}
	return in
}

// A stall and its backlog: the far end's own steps throughout, and the clock
// at the call's time after it.
func TestOutStallLeavesTheClockAtTheCallsTime(t *testing.T) {
	for _, tc := range []struct {
		name          string
		length, drain time.Duration
	}{
		{"500 ms, the backlog at once", 500 * time.Millisecond, 0},
		{"500 ms, the backlog over 125 ms", 500 * time.Millisecond, 5 * time.Millisecond},
		{"500 ms, the backlog slower", 500 * time.Millisecond, 12 * time.Millisecond},
		{"3 s, longer than a hold", 3 * time.Second, 10 * time.Millisecond},
		{"100 ms", 100 * time.Millisecond, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := stalled(600, time.Second, tc.length, tc.drain)
			got, _ := play(t, in)
			for i := 1; i < len(got); i++ {
				require.Equal(t, got[i-1].Timestamp+160, got[i].Timestamp, "packet %d: +160, the clock not moved", i)
			}
			last := len(in) - 1
			assert.Equal(t, in[last].at, clockAt(got[0], got[last]), "the call's time after the stall")
		})
	}
}

// A pause the timestamp does say, UNIT-195: nothing is held.
func TestOutSaidPauseIsNotHeld(t *testing.T) {
	in := speech(50, 0, 0)
	in = append(in, speech(50, 49*frame+2*time.Second, 49*160+16000)...)
	got, holds := play(t, in)
	assertPlaced(t, in, got, 0, 0)
	assert.Zero(t, holds)
}

// What is held when the listener moves or the call ends was received before
// that, and goes to the one who was listening.
func TestOutHeldGoesToTheOldDestination(t *testing.T) {
	e := newEgress(t)
	e.out.after = func(time.Duration, func()) {}
	first := e.tone(10, 1, 0)
	at := e.at.Add(time.Second)
	e.out.Send(&pionrtp.Packet{Header: pionrtp.Header{Version: 2, PayloadType: 0, SSRC: 1, Timestamp: 1600}, Payload: []byte{1}}, at)
	other, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	defer other.Close() //nolint:errcheck
	e.out.SetDest(other.LocalAddr().(*net.UDPAddr))
	require.NoError(t, e.conn.SetReadDeadline(time.Now().Add(time.Second)))
	buf := make([]byte, 1500)
	n, _, err := e.conn.ReadFrom(buf)
	require.NoError(t, err)
	var p pionrtp.Packet
	require.NoError(t, p.Unmarshal(buf[:n]))
	assert.Equal(t, uint8(0), p.PayloadType)
	assert.Equal(t, 9*frame+time.Second, clockAt(first[0], p))
}
