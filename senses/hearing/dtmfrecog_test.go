package hearing

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/jurasikasan/units/senses/hearing/internal/dtmf"
)

// keys sends DTMF keys as a phone line would, PCMU in 20 ms packets: each
// key's tone for toneSec, then silence for gapSec. The signal is made here.
func (s *sender) keys(keys string, toneSec, gapSec float64) {
	s.t.Helper()
	const rate = 8000.0
	for _, k := range []byte(keys) {
		row, col, ok := dtmf.Freqs(k)
		if !ok {
			s.t.Fatalf("no key %q", k)
		}
		n := int(toneSec * rate)
		pcm := make([]byte, 0, n)
		for i := range n {
			t := float64(i) / rate
			v := 5000*math.Sin(2*math.Pi*row*t) + 5000*math.Sin(2*math.Pi*col*t)
			pcm = append(pcm, ulawNearest(int16(v)))
		}
		for i := 0; i < len(pcm); i += 160 {
			j := min(len(pcm), i+160)
			s.send(0, pcm[i:j], j-i)
		}
		s.silence(0, 0, gapSec)
	}
}

func (h *harness) openWith(t *testing.T, o Options) (string, string) {
	t.Helper()
	id, addr, err := h.svc.OpenWith(context.Background(), o, "")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	return id, addr
}

func (h *harness) closeAndWait(t *testing.T, id string) []Event {
	t.Helper()
	if err := h.svc.Close(id); err != nil {
		t.Fatalf("close: %v", err)
	}
	h.waitType(t, TypeSessionClosed, 1, 5*time.Second)
	h.sink.mu.Lock()
	defer h.sink.mu.Unlock()
	return append([]Event(nil), h.sink.Events...)
}

func runsOf(evs []Event) []string {
	var out []string
	for _, ev := range evs {
		if ev.Type == TypeDTMFRecognitionComplete {
			out = append(out, ev.Data["digits"].(string))
		}
	}
	return out
}

// A dtmf-only session: the keys are one run, in order, and nothing of
// speech is made — no VAD engine asked, no STT called, no speechrecog event
// but the session's one session-closed.
func TestDTMFRunOverPCMU(t *testing.T) {
	vf := newVADFake()
	h := newHarness(t, func(c *Config) {
		c.VADKind = "silero"
		c.VADURL = vf.URL
	})
	id, addr := h.openWith(t, Options{Recognize: []string{"dtmf"}})
	s := newSender(t, addr, 0xD7)
	s.silence(0, 0, 0.3)
	s.keys("1234#", 0.07, 0.06)
	s.silence(0, 0, 2.5) // past the 2 s inter-digit timeout
	heard := h.waitType(t, TypeDTMFRecognitionComplete, 1, 5*time.Second)

	evs := h.closeAndWait(t, id)
	if len(evs) != 3 || evs[0].Type != TypeDTMFStartOfInput || evs[1].Type != TypeDTMFRecognitionComplete ||
		evs[2].Type != TypeSessionClosed {
		t.Fatalf("events = %+v", evs)
	}
	started := evs[0].Data
	got := heard[0].Data
	want := map[string]any{
		"session_id":       id,
		"request_id":       started["request_id"],
		"source":           "000000d7",
		"input_type":       "dtmf",
		"completion_cause": "success",
		"digits":           "1234#",
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s = %v, want %v (%+v)", k, got[k], v, got)
		}
	}
	if !strings.HasPrefix(got["request_id"].(string), "dtmf-") {
		t.Fatalf("request_id = %v", got["request_id"])
	}
	for _, k := range []string{"session_id", "source", "input_type", "started_at"} {
		if started[k] != got[k] {
			t.Fatalf("start-of-input %s = %v, recognition-complete has %v", k, started[k], got[k])
		}
	}
	if len(started) != 5 || len(got) != 8 {
		t.Fatalf("fields: start-of-input %v, recognition-complete %v", started, got)
	}
	// Times on the RTP timeline: the first key at 300 ms, the last one ends
	// 5 keys of 70 ms and 4 gaps of 60 ms later.
	first := s.firstAt
	at := func(k string) time.Duration {
		ts, err := time.Parse(time.RFC3339Nano, got[k].(string))
		if err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		return ts.Sub(first)
	}
	if d := at("started_at") - 300*time.Millisecond; absDur(d) > 40*time.Millisecond {
		t.Fatalf("started_at %v off the first key", d)
	}
	if d := at("ended_at") - (300+5*70+4*60)*time.Millisecond; absDur(d) > 40*time.Millisecond {
		t.Fatalf("ended_at %v off the last key's end", d)
	}

	h.stt.mu.Lock()
	sttCalls := len(h.stt.wavLens)
	h.stt.mu.Unlock()
	vf.mu.Lock()
	vadCalls := len(vf.bodyLens) + vf.deletes
	vf.mu.Unlock()
	if sttCalls != 0 || vadCalls != 0 {
		t.Fatalf("a dtmf-only session reached STT %d times, the VAD engine %d times", sttCalls, vadCalls)
	}
}

// A speech-only session (the default) makes no dtmf recognizer and reports
// no keys, though keys are played into it.
func TestSpeechOnlyHasNoDTMF(t *testing.T) {
	h := newHarness(t, nil)
	id, addr := h.open(t)
	s := newSender(t, addr, 0x5)
	s.keys("159", 0.08, 0.08)
	s.silence(0, 0, 1)
	h.waitType(t, TypeRecognitionComplete, 1, 5*time.Second)
	h.svc.mu.Lock()
	se := h.svc.sessions[id]
	h.svc.mu.Unlock()
	se.srcMu.Lock()
	for _, src := range se.sources {
		for _, r := range src.recs {
			if _, ok := r.(*speechRecog); !ok {
				t.Errorf("a speech-only source has a %T", r)
			}
		}
	}
	se.srcMu.Unlock()
	for _, ev := range h.closeAndWait(t, id) {
		if strings.HasPrefix(ev.Type, "dtmfrecog.") {
			t.Fatalf("a speech-only session reported %+v", ev)
		}
	}
}

// Speech and keys in one session: each recognizer reports its own, the keys
// under dtmfrecog, the session closed once and last.
func TestSpeechAndDTMFTogether(t *testing.T) {
	h := newHarness(t, nil)
	id, addr := h.openWith(t, Options{Recognize: []string{"speech", "dtmf"}, DTMFInterDigit: 500 * time.Millisecond})
	s := newSender(t, addr, 0x5D)
	s.tone(0, 8000, 0, 1.0) // speech to the energy detector
	s.silence(0, 1.0, 0.6)
	s.keys("0*", 0.08, 0.08)
	s.silence(0, 0, 1)
	h.waitType(t, TypeDTMFRecognitionComplete, 1, 5*time.Second)
	evs := h.closeAndWait(t, id)
	if runs := runsOf(evs); len(runs) != 1 || runs[0] != "0*" {
		t.Fatalf("runs = %q", runs)
	}
	if n := len(h.events(TypeRecognitionComplete)); n == 0 {
		t.Fatal("speech was not heard beside the keys")
	}
	closed := 0
	for _, ev := range evs {
		if ev.Type == TypeSessionClosed {
			closed++
		}
	}
	if closed != 1 || evs[len(evs)-1].Type != TypeSessionClosed {
		t.Fatalf("session-closed %d times, last %s", closed, evs[len(evs)-1].Type)
	}
}

// The session's inter-digit timeout parts runs; its term char ends one at
// once; a close completes the run that is open, before session-closed.
func TestDTMFRunsAreTheSessions(t *testing.T) {
	h := newHarness(t, nil)
	id, addr := h.openWith(t, Options{Recognize: []string{"dtmf"}, DTMFInterDigit: 400 * time.Millisecond,
		DTMFTermChar: "#"})
	s := newSender(t, addr, 0x1)
	s.keys("12", 0.06, 0.1)
	s.silence(0, 0, 0.6) // past 400 ms: "12" is complete
	s.keys("3#45", 0.06, 0.1)
	h.waitType(t, TypeDTMFStartOfInput, 3, 5*time.Second)
	evs := h.closeAndWait(t, id)
	if runs := runsOf(evs); strings.Join(runs, ",") != "12,3#,45" {
		t.Fatalf("runs = %q, want 12, 3#, 45", runs)
	}
	// every start-of-input has its one recognition-complete, before the close
	open := map[any]bool{}
	for _, ev := range evs {
		switch ev.Type {
		case TypeDTMFStartOfInput:
			open[ev.Data["request_id"]] = true
		case TypeDTMFRecognitionComplete:
			if !open[ev.Data["request_id"]] {
				t.Fatalf("a recognition-complete with no start: %+v", ev)
			}
			delete(open, ev.Data["request_id"])
		}
	}
	if len(open) != 0 {
		t.Fatalf("runs never completed: %v", open)
	}
}

// A sender that stops sending after its keys gives no audio to time the
// pause by: no packet for the inter-digit timeout completes the run.
func TestDTMFRunEndsWhenTheSenderFallsSilent(t *testing.T) {
	h := newHarness(t, nil)
	_, addr := h.openWith(t, Options{Recognize: []string{"dtmf"}, DTMFInterDigit: 300 * time.Millisecond})
	s := newSender(t, addr, 0x2)
	s.keys("9", 0.08, 0)
	heard := h.waitType(t, TypeDTMFRecognitionComplete, 1, 3*time.Second)
	if heard[0].Data["digits"] != "9" {
		t.Fatalf("digits = %v", heard[0].Data["digits"])
	}
}

func TestDTMFOpenArguments(t *testing.T) {
	h := newHarness(t, nil)
	cases := []struct {
		name string
		o    Options
		code string
	}{
		{"unknown recognizer", Options{Recognize: []string{"dtmf", "tones"}}, "unsupported_recognizer"},
		{"dtmf_* without dtmf", Options{DTMFInterDigit: time.Second}, "bad_argument"},
		{"term char without dtmf", Options{Recognize: []string{"speech"}, DTMFTermChar: "#"}, "bad_argument"},
		{"term char not a key", Options{Recognize: []string{"dtmf"}, DTMFTermChar: "x"}, "bad_argument"},
		{"term char two keys", Options{Recognize: []string{"dtmf"}, DTMFTermChar: "##"}, "bad_argument"},
		{"inter-digit below zero", Options{Recognize: []string{"dtmf"}, DTMFInterDigit: -1}, "bad_argument"},
	}
	for _, tc := range cases {
		_, _, err := h.svc.OpenWith(context.Background(), tc.o, "")
		if err == nil || !strings.HasPrefix(err.Error(), tc.code) {
			t.Fatalf("%s: err = %v, want %s", tc.name, err, tc.code)
		}
	}
	for _, rec := range [][]string{{"dtmf"}, {"speech", "dtmf"}, {"dtmf", "speech"}} {
		id, _, err := h.svc.OpenWith(context.Background(), Options{Recognize: rec, DTMFTermChar: "D"}, "")
		if err != nil {
			t.Fatalf("%v: %v", rec, err)
		}
		_ = h.svc.Close(id)
	}
}

func TestMCPOpenDTMF(t *testing.T) {
	h := newHarness(t, nil)
	cs := connectMCP(t, h.svc)
	res := callTool(t, cs, "open", map[string]any{"recognize": []string{"speech", "dtmf"},
		"dtmf_interdigit_ms": 1500, "dtmf_term_char": "#"})
	if res.IsError {
		t.Fatalf("open is an error: %q", toolText(t, res))
	}
	sid := res.StructuredContent.(map[string]any)["session_id"].(string)
	h.svc.mu.Lock()
	se := h.svc.sessions[sid]
	h.svc.mu.Unlock()
	if !se.want.speech || !se.want.dtmf || se.want.dtmfTerm != '#' || se.cfg.DTMFInterDigit != 1500*time.Millisecond {
		t.Fatalf("the session was opened with %+v, inter-digit %v", se.want, se.cfg.DTMFInterDigit)
	}
	res = callTool(t, cs, "open", map[string]any{"dtmf_term_char": "#"})
	if !res.IsError || !strings.HasPrefix(toolText(t, res), "bad_argument") {
		t.Fatalf("dtmf_term_char without dtmf: isError=%v %q", res.IsError, toolText(t, res))
	}
}
