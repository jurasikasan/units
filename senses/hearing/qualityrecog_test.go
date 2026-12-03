package hearing

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	rtp "github.com/pion/rtp"
)

// sendSeq sends the PCMU packet of sequence number seq (and its timestamp),
// whatever the order: a test that loses, delays, repeats and swaps packets.
func (s *sender) sendSeq(seq uint16) {
	s.t.Helper()
	raw, err := (&rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 0, SequenceNumber: seq,
		Timestamp: uint32(seq) * 160, SSRC: s.ssrc}, Payload: bytes.Repeat([]byte{0xFF}, 160)}).Marshal()
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.conn.Write(raw); err != nil {
		s.t.Fatal(err)
	}
	time.Sleep(sendGap)
}

func qualityOf(evs []Event) (periodic []Event, final []Event) {
	for _, ev := range evs {
		if ev.Type != TypeQualityRecognitionComplete {
			continue
		}
		if ev.Data["final"] == true {
			final = append(final, ev)
		} else {
			periodic = append(periodic, ev)
		}
	}
	return periodic, final
}

// A sender's packets, 0 to 49: 10 never sent, 20 sent twice, 31 before 30,
// and 40 held back until its place has been played out. The figures read
// back are those: received 50 (the copy and the late one counted), expected
// 50, lost 1, duplicated 1, reordered 2 (30 and 40), late 1 (40).
func TestQualityCountsWhatWasDoneToThePackets(t *testing.T) {
	h := newHarness(t, nil)
	id, addr := h.openWith(t, Options{Recognize: []string{"quality"}, QualityInterval: 50 * time.Millisecond})
	s := newSender(t, addr, 0x9A11)
	var order []uint16
	for i := uint16(0); i < 40; i++ {
		switch i {
		case 10:
		case 20:
			order = append(order, 20, 20)
		case 30:
			order = append(order, 31, 30)
		case 31:
		default:
			order = append(order, i)
		}
	}
	for _, seq := range order {
		s.sendSeq(seq)
	}
	for seq := uint16(41); seq <= 45; seq++ {
		s.sendSeq(seq)
	}
	// longer than the jitter buffer: the packets after 40 play without it
	time.Sleep(120 * time.Millisecond)
	for _, seq := range []uint16{46, 47, 40, 48, 49} {
		s.sendSeq(seq)
	}
	h.waitType(t, TypeQualityRecognitionComplete, 1, 5*time.Second)
	time.Sleep(200 * time.Millisecond) // the last packets read before the close stops the socket
	evs := h.closeAndWait(t, id)

	periodic, final := qualityOf(evs)
	if len(final) != 1 {
		t.Fatalf("%d final reports, want one: %+v", len(final), evs)
	}
	if len(periodic) == 0 {
		t.Fatal("no report while the packets came, past the 50 ms interval")
	}
	got := final[0].Data
	want := map[string]any{
		"session_id": id, "source": "00009a11", "input_type": "quality", "completion_cause": "success",
		"received": int64(50), "expected": int64(50), "lost": int64(1), "late": int64(1),
		"reordered": int64(2), "duplicated": int64(1),
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s = %v, want %v (%+v)", k, got[k], v, got)
		}
	}
	if len(got) != 15 || !strings.HasPrefix(got["request_id"].(string), "quality-") {
		t.Fatalf("fields %v", got)
	}
	// Sent ~400 times faster than the RTP clock, the packets' transit falls
	// by ~20 ms each, and the held back ones rise by 120 ms: the jitter says
	// so. Its arithmetic is checked to the digit in internal/quality.
	if j := got["jitter_ms"].(float64); j < 5 || j > 200 {
		t.Fatalf("jitter %v ms, want tens of ms", j)
	}
	started, _ := time.Parse(time.RFC3339Nano, got["started_at"].(string))
	ended, _ := time.Parse(time.RFC3339Nano, got["ended_at"].(string))
	if d := ended.Sub(started); d < 120*time.Millisecond || d > 2*time.Second {
		t.Fatalf("the packets came over %v, want past the 120 ms held back", d)
	}
	// periodic reports come before the final one, their figures so far
	for _, ev := range periodic {
		if ev.Data["received"].(int64) > 50 || ev.Data["final"] != false {
			t.Fatalf("periodic %+v", ev.Data)
		}
	}
	for _, ev := range evs {
		if strings.HasPrefix(ev.Type, "speechrecog.") && ev.Type != TypeSessionClosed {
			t.Fatalf("a quality-only session reported %+v", ev)
		}
	}
}

// A sender that leaves the session (silent past the idle timeout) gets its
// final report then, not at the close.
func TestQualityFinalWhenTheSourceLeaves(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.IdleTimeout = 300 * time.Millisecond })
	idle := time.Duration(0)
	id, addr := h.openWith(t, Options{Recognize: []string{"quality"}, IdleTimeout: &idle})
	s := newSender(t, addr, 0x33)
	for seq := uint16(0); seq < 5; seq++ {
		s.sendSeq(seq)
	}
	evs := h.waitType(t, TypeQualityRecognitionComplete, 1, 5*time.Second)
	if evs[0].Data["final"] != true || evs[0].Data["received"] != int64(5) || evs[0].Data["lost"] != int64(0) {
		t.Fatalf("%+v", evs[0].Data)
	}
	_ = h.svc.Close(id)
}

// A session without quality does not observe its packets: no Packets in its
// frames, no quality recognizer.
func TestNoQualityWithoutQuality(t *testing.T) {
	h := newHarness(t, nil)
	id, addr := h.openWith(t, Options{Recognize: []string{"level"}})
	s := newSender(t, addr, 0x44)
	s.silence(0, 0, 0.2)
	time.Sleep(50 * time.Millisecond)
	for _, ev := range h.closeAndWait(t, id) {
		if strings.HasPrefix(ev.Type, "qualityrecog.") {
			t.Fatalf("a session without quality reported %+v", ev)
		}
	}
}

func TestQualityOpenArguments(t *testing.T) {
	h := newHarness(t, nil)
	for _, o := range []Options{
		{Recognize: []string{"speech"}, QualityInterval: time.Second},
		{Recognize: []string{"quality"}, QualityInterval: -1},
	} {
		if _, _, err := h.svc.OpenWith(context.Background(), o, ""); err == nil || !strings.HasPrefix(err.Error(), "bad_argument") {
			t.Fatalf("%+v: err = %v", o, err)
		}
	}
	cs := connectMCP(t, h.svc)
	res := callTool(t, cs, "open", map[string]any{"recognize": []string{"quality", "speech"}, "quality_interval_ms": 2000})
	if res.IsError {
		t.Fatalf("open is an error: %q", toolText(t, res))
	}
	sid := res.StructuredContent.(map[string]any)["session_id"].(string)
	h.svc.mu.Lock()
	se := h.svc.sessions[sid]
	h.svc.mu.Unlock()
	if !se.want.quality || se.cfg.QualityInterval != 2*time.Second {
		t.Fatalf("opened with %+v, interval %v", se.want, se.cfg.QualityInterval)
	}
	if d := NewService(Config{}).cfg.QualityInterval; d != 5*time.Second {
		t.Fatalf("default interval %v", d)
	}
}
