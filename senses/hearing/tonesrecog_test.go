package hearing

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

// cadence sends a tone as a phone line would, PCMU in 20 ms packets: hz
// sounding together for on, then silence for off, cycles times; the packet
// numbered lose (from the first sent here, -1 for none) is lost on the way.
// The signal is made here.
func (s *sender) cadence(hz []float64, on, off time.Duration, cycles, lose int) {
	s.t.Helper()
	const rate = 8000
	var pcm []byte
	for range cycles {
		n, base := int(on.Seconds()*rate), len(pcm)
		for i := range n {
			t := float64(base+i) / rate
			var v float64
			for _, f := range hz {
				v += 3000 * math.Sin(2*math.Pi*f*t)
			}
			pcm = append(pcm, ulawNearest(int16(v)))
		}
		for range int(off.Seconds() * rate) {
			pcm = append(pcm, 0xFF)
		}
	}
	for i, k := 0, 0; i < len(pcm); i, k = i+160, k+1 {
		j := min(len(pcm), i+160)
		if k == lose {
			s.seq++
			s.ts += uint32(j - i)
			continue
		}
		s.send(0, pcm[i:j], j-i)
	}
}

// A tones-only session with a shipped plan: European busy is one busy tone,
// named when its cadence is heard and complete with its measurements when it
// stops; nothing of speech is made. (A lost packet is internal/tones'
// TestALostPacket: rtpin fills a gap only as later packets arrive in real
// time, and this sender is 400 times faster.)
func TestTonesBusyOverPCMU(t *testing.T) {
	vf := newVADFake()
	h := newHarness(t, func(c *Config) {
		c.VADKind = "silero"
		c.VADURL = vf.URL
	})
	id, addr := h.openWith(t, Options{Recognize: []string{"tones"}, TonesPlan: json.RawMessage(`"eu"`)})
	s := newSender(t, addr, 0x70)
	s.silence(0, 0, 0.3)
	s.cadence([]float64{425}, 500*time.Millisecond, 500*time.Millisecond, 4, -1)
	s.silence(0, 0, 1) // past busy's longest off
	heard := h.waitType(t, TypeTonesRecognitionComplete, 1, 5*time.Second)

	evs := h.closeAndWait(t, id)
	if len(evs) != 3 || evs[0].Type != TypeTonesStartOfInput || evs[1].Type != TypeTonesRecognitionComplete ||
		evs[2].Type != TypeSessionClosed {
		t.Fatalf("events = %+v", evs)
	}
	started, got := evs[0].Data, heard[0].Data
	for k, v := range map[string]any{"session_id": id, "source": "00000070", "input_type": "tones",
		"tone": "busy", "completion_cause": "success", "cycles": 4, "request_id": started["request_id"]} {
		if got[k] != v {
			t.Fatalf("%s = %v, want %v (%+v)", k, got[k], v, got)
		}
	}
	if !strings.HasPrefix(got["request_id"].(string), "tone-") {
		t.Fatalf("request_id = %v", got["request_id"])
	}
	for _, k := range []string{"session_id", "source", "input_type", "tone", "started_at"} {
		if started[k] != got[k] {
			t.Fatalf("start-of-input %s = %v, recognition-complete has %v", k, started[k], got[k])
		}
	}
	if len(started) != 6 || len(got) != 10 {
		t.Fatalf("fields: start-of-input %v, recognition-complete %v", started, got)
	}
	cad := got["cadence"].([]map[string]any)
	if len(cad) != 1 {
		t.Fatalf("cadence = %v", cad)
	}
	hz := cad[0]["hz"].([]float64)
	if len(hz) != 1 || math.Abs(hz[0]-425) > 2 {
		t.Fatalf("hz = %v", hz)
	}
	for _, k := range []string{"on_ms", "off_ms"} {
		if v := cad[0][k].(int64); v < 470 || v > 530 {
			t.Fatalf("%s = %d, sent 500", k, v)
		}
	}
	at := func(k string) time.Duration {
		ts, err := time.Parse(time.RFC3339Nano, got[k].(string))
		if err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		return ts.Sub(s.firstAt)
	}
	if d := at("started_at") - 300*time.Millisecond; absDur(d) > 40*time.Millisecond {
		t.Fatalf("started_at %v off the first burst", d)
	}
	if d := at("ended_at") - 3800*time.Millisecond; absDur(d) > 40*time.Millisecond {
		t.Fatalf("ended_at %v off the last burst's end", d)
	}

	h.stt.mu.Lock()
	sttCalls := len(h.stt.wavLens)
	h.stt.mu.Unlock()
	vf.mu.Lock()
	vadCalls := len(vf.bodyLens) + vf.deletes
	vf.mu.Unlock()
	if sttCalls != 0 || vadCalls != 0 {
		t.Fatalf("a tones-only session reached STT %d times, the VAD engine %d times", sttCalls, vadCalls)
	}
}

// A plan of the session's own, beside speech: its tone is heard by the name
// it gave; a sender that stops sending after the tone ends it by the clock.
func TestTonesOwnPlanBesideSpeech(t *testing.T) {
	h := newHarness(t, nil)
	plan := `{"plan": "mine", "hz_tolerance": 10, "tones": [
	  {"name": "fast-busy", "cadence": [{"hz": [480, 620], "on_ms": [150, 330], "off_ms": [150, 380]}]}]}`
	_, addr := h.openWith(t, Options{Recognize: []string{"speech", "tones"}, TonesPlan: json.RawMessage(plan)})
	s := newSender(t, addr, 0x71)
	s.cadence([]float64{480, 620}, 250*time.Millisecond, 250*time.Millisecond, 3, -1)
	heard := h.waitType(t, TypeTonesRecognitionComplete, 1, 5*time.Second)
	if d := heard[0].Data; d["tone"] != "fast-busy" || d["cycles"] != 3 {
		t.Fatalf("heard %+v", d)
	}
	cad := heard[0].Data["cadence"].([]map[string]any)
	if hz := cad[0]["hz"].([]float64); len(hz) != 2 || math.Abs(hz[0]-480) > 2 || math.Abs(hz[1]-620) > 2 {
		t.Fatalf("hz = %v", hz)
	}
}

// A session that did not ask for tones makes no tones recognizer and
// reports no tones, though a busy tone is played into it.
func TestNoTonesUnlessAsked(t *testing.T) {
	h := newHarness(t, nil)
	id, addr := h.openWith(t, Options{Recognize: []string{"speech", "dtmf"}})
	s := newSender(t, addr, 0x72)
	s.cadence([]float64{425}, 500*time.Millisecond, 500*time.Millisecond, 3, -1)
	s.silence(0, 0, 1)
	h.waitType(t, TypeRecognitionComplete, 1, 5*time.Second)
	h.svc.mu.Lock()
	se := h.svc.sessions[id]
	h.svc.mu.Unlock()
	se.srcMu.Lock()
	for _, src := range se.sources {
		for _, r := range src.recs {
			if _, ok := r.(*tonesRecog); ok {
				t.Errorf("a session without tones has a %T", r)
			}
		}
	}
	se.srcMu.Unlock()
	for _, ev := range h.closeAndWait(t, id) {
		if strings.HasPrefix(ev.Type, "tonerecog.") {
			t.Fatalf("a session without tones reported %+v", ev)
		}
	}
}

func TestTonesOpenArguments(t *testing.T) {
	h := newHarness(t, nil)
	cases := []struct {
		name string
		o    Options
	}{
		{"tones without a plan", Options{Recognize: []string{"tones"}}},
		{"a plan without tones", Options{Recognize: []string{"speech"}, TonesPlan: json.RawMessage(`"eu"`)}},
		{"a plan, recognize default", Options{TonesPlan: json.RawMessage(`"eu"`)}},
		{"no such plan", Options{Recognize: []string{"tones"}, TonesPlan: json.RawMessage(`"mars"`)}},
		{"a path for a name", Options{Recognize: []string{"tones"}, TonesPlan: json.RawMessage(`"../eu"`)}},
		{"a plan of nothing", Options{Recognize: []string{"tones"}, TonesPlan: json.RawMessage(`{"tones": []}`)}},
		{"a number", Options{Recognize: []string{"tones"}, TonesPlan: json.RawMessage(`42`)}},
	}
	for _, tc := range cases {
		_, _, err := h.svc.OpenWith(context.Background(), tc.o, "")
		if err == nil || !strings.HasPrefix(err.Error(), "bad_argument") {
			t.Fatalf("%s: err = %v, want bad_argument", tc.name, err)
		}
	}
	for _, name := range TonePlans() {
		id, _, err := h.svc.OpenWith(context.Background(), Options{Recognize: []string{"tones", "dtmf"},
			TonesPlan: json.RawMessage(`"` + name + `"`)}, "")
		if err != nil {
			t.Fatalf("plan %s: %v", name, err)
		}
		_ = h.svc.Close(id)
	}
	if got := strings.Join(TonePlans(), ","); got != "eu,na" {
		t.Fatalf("shipped plans: %s", got)
	}

	// The deployment's plan stands in for a session that names none.
	hd := newHarness(t, func(c *Config) { c.TonesPlan = "na" })
	id, _, err := hd.svc.OpenWith(context.Background(), Options{Recognize: []string{"tones"}}, "")
	if err != nil {
		t.Fatalf("with HEARING_TONES_PLAN: %v", err)
	}
	hd.svc.mu.Lock()
	se := hd.svc.sessions[id]
	hd.svc.mu.Unlock()
	if se.want.tonesPlan == nil || se.want.tonesPlan.Name != "na" {
		t.Fatalf("the session's plan is %+v", se.want.tonesPlan)
	}
}

func TestMCPOpenTones(t *testing.T) {
	h := newHarness(t, nil)
	cs := connectMCP(t, h.svc)
	res := callTool(t, cs, "open", map[string]any{"recognize": []string{"tones"}, "tones_plan": "na"})
	if res.IsError {
		t.Fatalf("open with a shipped plan: %q", toolText(t, res))
	}
	sid := res.StructuredContent.(map[string]any)["session_id"].(string)
	h.svc.mu.Lock()
	se := h.svc.sessions[sid]
	h.svc.mu.Unlock()
	if !se.want.tones || se.want.speech || se.want.tonesPlan.Name != "na" {
		t.Fatalf("the session was opened with %+v", se.want)
	}
	_ = h.svc.Close(sid)

	plan := map[string]any{"hz_tolerance": 20, "tones": []any{map[string]any{"name": "hum",
		"cadence": []any{map[string]any{"hz": []float64{50 * 3}, "on_ms": []int{1000, 0}}}}}}
	res = callTool(t, cs, "open", map[string]any{"recognize": []string{"tones"}, "tones_plan": plan})
	if res.IsError {
		t.Fatalf("open with a plan object: %q", toolText(t, res))
	}
	sid = res.StructuredContent.(map[string]any)["session_id"].(string)
	h.svc.mu.Lock()
	se = h.svc.sessions[sid]
	h.svc.mu.Unlock()
	if p := se.want.tonesPlan; len(p.Tones) != 1 || p.Tones[0].Name != "hum" || !p.Tones[0].Continuous {
		t.Fatalf("the session's plan is %+v", p)
	}
	_ = h.svc.Close(sid)

	res = callTool(t, cs, "open", map[string]any{"tones_plan": "eu"})
	if !res.IsError || !strings.HasPrefix(toolText(t, res), "bad_argument") {
		t.Fatalf("tones_plan without tones: isError=%v %q", res.IsError, toolText(t, res))
	}
}
