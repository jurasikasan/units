package call

// One sender at a time (UNIT-204, CONTRACT §2.2 "One sender"): the first SSRC
// owns a call's audio_in; another takes over once the owner has been quiet for
// silenceAfter (60 ms, when phone starts carrying silence) and is dropped
// while the owner is live. The leg's SSRC, sequence and timestamp continue
// across the change.

import (
	"net"
	"testing"
	"time"

	pionrtp "github.com/pion/rtp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/rtp"
)

func TestSenderAdmit(t *testing.T) {
	const a, b = 0xA, 0xB
	var s sender

	ok, took, _ := s.admit(a, 0)
	assert.True(t, ok, "the first sender owns audio_in")
	assert.False(t, took)

	ok, _, _ = s.admit(b, 20*time.Millisecond)
	assert.False(t, ok, "B while A is live is dropped")
	ok, _, _ = s.admit(b, silenceAfter-time.Millisecond)
	assert.False(t, ok, "B just short of the hold threshold is dropped")

	ok, took, from := s.admit(b, silenceAfter)
	assert.True(t, ok, "B once A has been quiet for the hold threshold is forwarded")
	assert.True(t, took)
	assert.Equal(t, uint32(a), from)

	ok, took, _ = s.admit(b, 0)
	assert.True(t, ok, "B owns audio_in now")
	assert.False(t, took)
	ok, _, _ = s.admit(a, 0)
	assert.False(t, ok, "A while B is live is dropped")
}

// l16Conn sends 48 kHz L16 frames of one SSRC into a call's audio_in, each
// frame every sample the same value, so the far end can tell senders apart.
type l16Conn struct {
	t    *testing.T
	conn *net.UDPConn
	ssrc uint32
	seq  uint16
}

func dialL16(t *testing.T, audioIn string, ssrc uint32) *l16Conn {
	t.Helper()
	_, port, err := net.SplitHostPort(audioIn)
	require.NoError(t, err)
	dst, err := net.ResolveUDPAddr("udp", "127.0.0.1:"+port)
	require.NoError(t, err)
	conn, err := net.DialUDP("udp", nil, dst)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return &l16Conn{t: t, conn: conn, ssrc: ssrc}
}

func (c *l16Conn) frame(value int16) {
	payload := make([]byte, 960*2)
	for i := 0; i < 960; i++ {
		payload[i*2], payload[i*2+1] = byte(uint16(value)>>8), byte(uint16(value))
	}
	pkt := pionrtp.Packet{
		Header:  pionrtp.Header{Version: 2, PayloadType: 96, SequenceNumber: c.seq, Timestamp: uint32(c.seq) * 960, SSRC: c.ssrc},
		Payload: payload,
	}
	c.seq++
	buf, err := pkt.Marshal()
	require.NoError(c.t, err)
	_, err = c.conn.Write(buf)
	require.NoError(c.t, err)
}

func TestNewSenderTakesOverOnceTheOwnerIsQuiet(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), nil)
	caller := farend.NewCaller(t, phoneAddr(m))
	_, id, audioIn := answeredInbound(t, m, rec, caller, "0")

	const fromA, fromB = 8000, -8000
	a := dialL16(t, audioIn, 0xA0A0A0A0)
	b := dialL16(t, audioIn, 0xB0B0B0B0)

	// A speaks five frames; B speaks between them, while A is live.
	for i := 0; i < 5; i++ {
		a.frame(fromA)
		time.Sleep(10 * time.Millisecond)
		b.frame(fromB)
		time.Sleep(10 * time.Millisecond)
	}
	// A stops; past the hold threshold B speaks five frames alone.
	time.Sleep(3 * silenceAfter)
	for i := 0; i < 5; i++ {
		b.frame(fromB)
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(3 * silenceAfter)
	m.Hangup(id)
	rec.until(t, id)

	// What reached the far end: one stream, A's five frames, then B's five,
	// with silence around them and nothing of B while A spoke.
	var heard []byte // 'A', 'B' or '.' (silence) per packet
	var pkts []pionrtp.Packet
	buf := make([]byte, 1500)
	for {
		require.NoError(t, caller.Media.SetReadDeadline(time.Now().Add(200*time.Millisecond)))
		n, _, err := caller.Media.ReadFrom(buf)
		if err != nil {
			break
		}
		var p pionrtp.Packet
		require.NoError(t, p.Unmarshal(buf[:n]))
		if p.PayloadType != 0 {
			continue
		}
		pkts = append(pkts, p)
		v := rtp.DecodeMuLawToPCM(p.Payload)[0]
		switch {
		case v > 4000:
			heard = append(heard, 'A')
		case v < -4000:
			heard = append(heard, 'B')
		default:
			heard = append(heard, '.')
		}
	}
	require.NotEmpty(t, pkts)
	var spoken []byte
	for _, h := range heard {
		if h != '.' {
			spoken = append(spoken, h)
		}
	}
	assert.Equal(t, "AAAAABBBBB", string(spoken), "heard %s", heard)

	for i := 1; i < len(pkts); i++ {
		assert.Equal(t, pkts[0].SSRC, pkts[i].SSRC, "one SSRC on the leg")
		assert.Equal(t, pkts[i-1].SequenceNumber+1, pkts[i].SequenceNumber, "sequence continues at packet %d", i)
		assert.Equal(t, pkts[i-1].Timestamp+160, pkts[i].Timestamp, "timestamp continues at packet %d", i)
	}
}
