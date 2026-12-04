package call

// Early media and the far end's Reason (contract revision 6, §2.3, §3;
// expected values from the task, not from this code): a far end that answers
// 183 with SDP can be listened to from then on; its tone before the answer
// reaches the listener before answered, and the stream goes on across the
// 200 OK — which moves the media to another port and codec — with no gap and
// no second listen. ringing says what it was (183, early media, when);
// ended carries the BYE's Q.850 cause. A plain 180 leaves listen refused
// until the answer; a 183 with SDP after it is reported as progress.

import (
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	pionrtp "github.com/pion/rtp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/events"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/rtp"
)

type heard struct {
	at  time.Time
	pkt pionrtp.Packet
}

// collect reads RTP from conn until it is closed.
func collect(conn net.PacketConn) (func() []heard, func()) {
	var mu sync.Mutex
	var got []heard
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 1500)
		for {
			n, _, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			var p pionrtp.Packet
			if p.Unmarshal(buf[:n]) != nil {
				continue
			}
			p.Payload = append([]byte(nil), p.Payload...)
			mu.Lock()
			got = append(got, heard{time.Now(), p})
			mu.Unlock()
		}
	}()
	return func() []heard {
			mu.Lock()
			defer mu.Unlock()
			return append([]heard(nil), got...)
		}, func() {
			_ = conn.Close()
			<-done
		}
}

// zeroCrossings counts sign changes in one decoded G.711 frame: a 20 ms frame
// of 425 Hz has about 17, of 1000 Hz about 40.
func zeroCrossings(p pionrtp.Packet) int {
	pcm := rtp.PayloadType(p.PayloadType).DecodePCM(p.Payload)
	n := 0
	for i := 1; i < len(pcm); i++ {
		if (pcm[i-1] < 0) != (pcm[i] < 0) {
			n++
		}
	}
	return n
}

func nextOf(t *testing.T, rec *recorder, id string) events.Event {
	t.Helper()
	for {
		select {
		case e := <-rec.ch:
			if e.Subject == id {
				return e
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no event")
		}
	}
}

func TestEarlyMediaHeardBeforeAndAcrossTheAnswer(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)
	ln, lnPort := farend.ListenUDP(t)
	packets, stop := collect(ln)

	id, err := m.Dial(DialRequest{To: farend.EarlyMediaThenAnswer})
	require.NoError(t, err)

	ringing := nextOf(t, rec, id)
	require.Equal(t, events.CallRinging, ringing.Type)
	assert.Equal(t, "183", ringing.Data["kind"])
	assert.Equal(t, true, ringing.Data["early_media"])
	ringingAt, err := time.Parse(time.RFC3339Nano, ringing.Data["ringing_at"].(string))
	require.NoError(t, err, "ringing_at is RFC 3339")
	assert.WithinDuration(t, time.Now(), ringingAt, 2*time.Second)

	// Listen is allowed on early media, before any answer.
	require.NoError(t, m.Listen(id, fmt.Sprintf("127.0.0.1:%d", lnPort)))

	answered := nextOf(t, rec, id)
	require.Equal(t, events.CallAnswered, answered.Type, "no progress: ringing already said early media")
	answeredAt := time.Now()
	rest := rec.until(t, id)
	require.Equal(t, []string{events.CallEnded}, types(rest))
	time.Sleep(100 * time.Millisecond) // the last packets in flight
	stop()

	d := rest[0].Data
	assert.Equal(t, RemoteHangup, d["reason"])
	assert.Equal(t, 16, d["q850_cause"], "the BYE's Reason")
	assert.Equal(t, "Normal call clearing", d["q850_text"])
	assert.NotContains(t, d, "sip_reason_cause", "no SIP Reason was given")

	got := packets()
	require.NotEmpty(t, got)
	var before, early, answer int
	for i, h := range got {
		zc := zeroCrossings(h.pkt)
		switch {
		case h.pkt.PayloadType == 8 && zc >= 12 && zc <= 22:
			early++
		case h.pkt.PayloadType == 0 && zc >= 34 && zc <= 46:
			answer++
		default:
			t.Errorf("packet %d: neither tone (pt %d, %d zero crossings)", i, h.pkt.PayloadType, zc)
		}
		if h.at.Before(answeredAt) {
			before++
			assert.Equal(t, uint8(8), h.pkt.PayloadType, "packet %d before answered is the early tone, PCMA", i)
		}
		if i > 0 {
			assert.Equal(t, got[i-1].pkt.SequenceNumber+1, h.pkt.SequenceNumber, "packet %d: one stream, no gap", i)
			assert.Equal(t, got[i-1].pkt.Timestamp+160, h.pkt.Timestamp, "packet %d: timestamp continues", i)
			assert.Equal(t, got[0].pkt.SSRC, h.pkt.SSRC, "packet %d: one SSRC", i)
		}
	}
	t.Logf("packets: %d, before answered %d, early tone %d, answer tone %d", len(got), before, early, answer)
	assert.GreaterOrEqual(t, before, farend.EarlyToneFrames*8/10, "the early tone arrives before answered")
	assert.GreaterOrEqual(t, early, farend.EarlyToneFrames*8/10, "early tone heard")
	assert.GreaterOrEqual(t, answer, farend.AnswerToneFrames*8/10, "the answer's tone heard: the move to a new port and codec was followed")
}

func TestPlainRingingIsNotListenable(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)
	id, err := m.Dial(DialRequest{To: farend.RingThenAnswer})
	require.NoError(t, err)

	ringing := nextOf(t, rec, id)
	require.Equal(t, events.CallRinging, ringing.Type)
	assert.Equal(t, "180", ringing.Data["kind"])
	assert.Equal(t, false, ringing.Data["early_media"])
	assert.NotEmpty(t, ringing.Data["ringing_at"])
	assert.Equal(t, CodeNotAnswered, listenCode(t, m, id, "127.0.0.1:42000"), "a 180 with no SDP brings no media")

	require.Equal(t, events.CallAnswered, nextOf(t, rec, id).Type)
	_, lnPort := farend.ListenUDP(t)
	require.NoError(t, m.Listen(id, fmt.Sprintf("127.0.0.1:%d", lnPort)))
	m.Hangup(id)
	d := ended(t, rec.until(t, id))
	assert.Equal(t, LocalHangup, d["reason"])
	assert.NotContains(t, d, "q850_cause", "we hung up: no far-end Reason")
}

func TestEarlyMediaAfterRingingIsProgress(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)
	id, err := m.Dial(DialRequest{To: farend.RingThenEarlyMedia})
	require.NoError(t, err)

	ringing := nextOf(t, rec, id)
	require.Equal(t, events.CallRinging, ringing.Type)
	assert.Equal(t, false, ringing.Data["early_media"])

	progress := nextOf(t, rec, id)
	require.Equal(t, events.CallProgress, progress.Type)
	assert.Equal(t, "183", progress.Data["kind"])
	assert.Equal(t, true, progress.Data["early_media"])
	_, err = time.Parse(time.RFC3339Nano, progress.Data["progress_at"].(string))
	require.NoError(t, err)

	_, lnPort := farend.ListenUDP(t)
	require.NoError(t, m.Listen(id, fmt.Sprintf("127.0.0.1:%d", lnPort)), "early media: listen allowed")
	m.Hangup(id)
	es := rec.until(t, id)
	assert.Equal(t, []string{events.CallEnded}, types(es))
	assert.Equal(t, Cancelled, ended(t, es)["reason"])
}

func TestFinalResponseReasonOnEnded(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)
	id, err := m.Dial(DialRequest{To: farend.Busy})
	require.NoError(t, err)
	d := ended(t, rec.until(t, id))
	assert.Equal(t, Busy, d["reason"])
	assert.Equal(t, 17, d["q850_cause"])
	assert.Equal(t, "User busy", d["q850_text"])
}

// The caller's BYE on an inbound call carries its Reason onto ended too.
func TestInboundByeReasonOnEnded(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), nil)
	caller := farend.NewCaller(t, phoneAddr(m))

	call, id, _ := answeredInbound(t, m, rec, caller, "8")
	call.ByeWithReason(t, `SIP;cause=200;text="Call completed elsewhere", Q.850;cause=26`)
	d := ended(t, rec.until(t, id))
	assert.Equal(t, RemoteHangup, d["reason"])
	assert.Equal(t, 26, d["q850_cause"])
	assert.NotContains(t, d, "q850_text")
	assert.Equal(t, 200, d["sip_reason_cause"])
	assert.Equal(t, "Call completed elsewhere", d["sip_reason_text"])
}

// UNIT-175: a far end that rings (180), then refreshes its 183 twenty times
// before answering — more than sipgo's WaitAnswer reads in one go — is
// answered all the same, and listen carries its audio after the answer. One
// ringing, one progress: the refreshes bring nothing new.
func TestManyProvisionalsBeforeTheAnswer(t *testing.T) {
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, nil)
	start := time.Now()
	id, err := m.Dial(DialRequest{To: farend.EarlyMediaRefreshed})
	require.NoError(t, err)

	ringing := nextOf(t, rec, id)
	require.Equal(t, events.CallRinging, ringing.Type)
	assert.Equal(t, "180", ringing.Data["kind"])
	progress := nextOf(t, rec, id)
	require.Equal(t, events.CallProgress, progress.Type)
	assert.Equal(t, "183", progress.Data["kind"])
	ear, earPort := farend.ListenUDP(t)
	require.NoError(t, m.Listen(id, fmt.Sprintf("127.0.0.1:%d", earPort)))

	answered := nextOf(t, rec, id)
	require.Equal(t, events.CallAnswered, answered.Type, "answered after %d refreshed 183s, not %v", farend.Refreshes, answered.Data)
	assert.GreaterOrEqual(t, time.Since(start), farend.Refreshes*farend.RefreshEvery, "every 183 came before the answer")

	pkts := readRTP(t, ear, farend.RefreshedToneFrames, 2*time.Second)
	for _, p := range pkts {
		assert.Equal(t, farend.AnswerPayloadType, p.PayloadType, "the far end's audio after the answer")
	}

	m.Hangup(id)
	d := ended(t, rec.until(t, id))
	assert.Equal(t, LocalHangup, d["reason"])
}
