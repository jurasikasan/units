package main

import (
	"math"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/rtp"
	"gopkg.in/hraban/opus.v2"
)

// UNIT-289: several senders on one audio_in, and a browser that only listens.

// talker sends a tone to audio_in as a mouth does: its own SSRC, 20 ms a packet.
type talker struct {
	conn *net.UDPConn
	ssrc uint32
	hz   float64
	n    int
}

func (v *talker) send(t *testing.T) {
	t.Helper()
	f := make([]int16, samplesPerFrame)
	for i := range f {
		f[i] = int16(6000 * math.Sin(2*math.Pi*v.hz*float64(v.n*samplesPerFrame+i)/48000))
	}
	p := rtp.Packet{Version: 2, PayloadType: l16PT, SequenceNumber: uint16(v.n), Timestamp: uint32(v.n) * samplesPerFrame, SSRC: v.ssrc, Payload: toBE(f)}
	v.n++
	raw, err := p.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.conn.Write(raw); err != nil {
		t.Fatal(err)
	}
}

// together has the talkers speak for n packets at the pace of speech.
func together(t *testing.T, n int, vs ...*talker) {
	t.Helper()
	start := time.Now()
	for i := range n {
		for _, v := range vs {
			v.send(t)
		}
		time.Sleep(time.Until(start.Add(time.Duration(i+1) * 20 * time.Millisecond)))
	}
}

// listenTo decodes the stand-in's inbound track as it comes; the answer is
// what was heard so far.
func listenTo(t *testing.T, si *standIn) func() []int16 {
	t.Helper()
	dec, err := opus.NewDecoder(48000, 1)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var out []int16
	go func() {
		pcm := make([]int16, 5760)
		for {
			pkt, _, err := si.in.ReadRTP()
			if err != nil {
				return
			}
			n, err := dec.Decode(pkt.Payload, pcm)
			if err != nil {
				continue
			}
			mu.Lock()
			out = append(out, pcm[:n]...)
			mu.Unlock()
		}
	}()
	return func() []int16 {
		mu.Lock()
		defer mu.Unlock()
		return append([]int16(nil), out...)
	}
}

// sounding is s without the silence before and after its sound.
func sounding(s []int16) []int16 {
	loud := func(v int16) bool { return v > 500 || v < -500 }
	for len(s) > 0 && !loud(s[0]) {
		s = s[1:]
	}
	for len(s) > 0 && !loud(s[len(s)-1]) {
		s = s[:len(s)-1]
	}
	return s
}

// level is the amplitude of hz in s (Goertzel).
func level(s []int16, hz float64) float64 {
	w := 2 * math.Pi * hz / 48000
	var a, b float64
	for _, v := range s {
		a, b = float64(v)+2*math.Cos(w)*a-b, a
	}
	return 2 * math.Sqrt(math.Max(0, a*a+b*b-2*math.Cos(w)*a*b)) / float64(len(s))
}

// span is when hz sounds in s, in seconds from its start, by 20 ms windows.
func span(s []int16, hz float64) (from, to float64) {
	from = -1
	for i := 0; i+samplesPerFrame <= len(s); i += samplesPerFrame {
		if level(s[i:i+samplesPerFrame], hz) > 2000 {
			if from < 0 {
				from = float64(i) / 48000
			}
			to = float64(i+samplesPerFrame) / 48000
		}
	}
	return from, to
}

func audioInConn(t *testing.T, line *Line) *net.UDPConn {
	t.Helper()
	at, _ := waitForEvent(t, line, eventConnected, 5*time.Second).Data["audio_in"].(string)
	addr, err := net.ResolveUDPAddr("udp", at)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialUDP("udp", nil, addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func near(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.07 {
		t.Fatalf("%s at %.2f s, want %.2f", what, got, want)
	}
}

// Two voices at once are both heard, each when it spoke; one leaves and one
// comes in the same call.
func TestSeveralVoicesInOneTrack(t *testing.T) {
	line, base := startLine(t, nil)
	si := connectStandIn(t, base)
	conn := audioInConn(t, line)
	heard := listenTo(t, si)
	a, b, c := &talker{conn: conn, ssrc: 1, hz: 400}, &talker{conn: conn, ssrc: 2, hz: 1000}, &talker{conn: conn, ssrc: 3, hz: 1700}
	together(t, 25, a)    // 0.0: a alone
	together(t, 50, a, b) // 0.5: both
	together(t, 25, a)    // 1.5: b has left
	together(t, 50, a, c) // 2.0: c came
	time.Sleep(300 * time.Millisecond)
	all := heard()

	start, end := span(all, a.hz)
	near(t, "a ends after its start", end-start, 3)
	from, to := span(all, b.hz)
	near(t, "b begins", from-start, 0.5)
	near(t, "b ends", to-start, 1.5)
	from, to = span(all, c.hz)
	near(t, "c begins", from-start, 2)
	near(t, "c ends", to-start, 3)
	both := all[int((start+0.6)*48000):int((start+1.4)*48000)]
	if la, lb := level(both, a.hz), level(both, b.hz); la < 4500 || lb < 4500 {
		t.Fatalf("together a sounds at %.0f and b at %.0f of 6000", la, lb)
	}
}

// A page that asks for no microphone is answered, stays through a quiet room
// past the unattended timeout, hears whoever then speaks, and ends when it
// closes.
func TestListeningAlone(t *testing.T) {
	line, base := startLine(t, func(c *Config) { c.UnattendedTimeout = 500 * time.Millisecond })
	si, sdp := makeOfferOf(t, false, true)
	if !strings.Contains(sdp, "a=recvonly") {
		t.Fatalf("not a receive-only offer:\n%s", sdp)
	}
	si.connect(t, base, sdp)
	if ans := si.pc.RemoteDescription().SDP; !strings.Contains(ans, "a=sendonly") {
		t.Fatalf("the answer does not send only:\n%s", ans)
	}
	conn := audioInConn(t, line)
	heard := listenTo(t, si)
	voice := &talker{conn: conn, ssrc: 1, hz: 440}
	time.Sleep(1200 * time.Millisecond)
	together(t, 25, voice)
	time.Sleep(1200 * time.Millisecond) // quiet again
	if n := countEvent(t, line, eventEnded); n != 0 {
		t.Fatal("a quiet room ended the call")
	}
	if from, to := span(heard(), voice.hz); to-from < 0.4 {
		t.Fatalf("a voice after the quiet: heard for %.2f s", to-from)
	}
	if err := si.pc.Close(); err != nil {
		t.Fatal(err)
	}
	if ev := waitForEvent(t, line, eventEnded, 8*time.Second); ev.Data["reason"] != "remote-hangup" {
		t.Fatalf("reason %v", ev.Data["reason"])
	}
}

func TestOnlyReceives(t *testing.T) {
	const head = "v=0\r\no=- 1 1 IN IP4 0.0.0.0\r\ns=-\r\nt=0 0\r\n"
	const audio, video = "m=audio 9 UDP/TLS/RTP/SAVPF 111\r\n", "m=video 9 UDP/TLS/RTP/SAVPF 96\r\n"
	for sdp, want := range map[string]bool{
		head + audio + "a=recvonly\r\n":                            true,
		head + audio + "a=sendrecv\r\n":                            false,
		head + audio:                                               false,
		head + "a=recvonly\r\n" + audio:                            true,
		head + "a=recvonly\r\n" + audio + "a=sendrecv\r\n":         false,
		head + audio + "a=recvonly\r\n" + audio + "a=sendonly\r\n": false,
		head + audio + "a=recvonly\r\n" + video + "a=sendrecv\r\n": true,
		head + video + "a=recvonly\r\n":                            false,
	} {
		if got, err := onlyReceives(sdp); err != nil || got != want {
			t.Errorf("%q: %v %v, want %v", sdp, got, err, want)
		}
	}
}
