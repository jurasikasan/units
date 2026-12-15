package hearing

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// UNIT-210: a transcription may take HEARING_STT_TIMEOUT, or the session's
// stt_timeout_ms; past it the utterance is heard with recognizer-error. The
// deadline is each call's own, not the shared HTTP client's: a client with a
// shorter Timeout does not cut a session that may wait longer.
func TestSTTTimeout(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.STTTimeout = 300 * time.Millisecond
		c.HTTPClient = &http.Client{Timeout: 300 * time.Millisecond}
	})
	h.stt.mu.Lock()
	h.stt.delay = 700 * time.Millisecond
	h.stt.mu.Unlock()
	cs := connectMCP(t, h.svc)
	open := func(args map[string]any) (string, string) {
		t.Helper()
		res := callTool(t, cs, "open", args)
		if res.IsError {
			t.Fatalf("open %v: %q", args, toolText(t, res))
		}
		out := res.StructuredContent.(map[string]any)
		return out["session_id"].(string), out["audio_in"].(string)
	}
	cut, cutIn := open(map[string]any{})
	waits, waitsIn := open(map[string]any{"stt_timeout_ms": 3000})

	for _, in := range []string{cutIn, waitsIn} {
		s := newSender(t, in, 0xA11CE)
		s.tone(0, 8000, 0, 1.0)
		s.silence(0, 1.0, 1.0)
	}
	h.waitType(t, "speechrecog.recognition-complete", 2, 10*time.Second)
	heardBy := map[string]Event{}
	for _, ev := range h.events("speechrecog.recognition-complete") {
		heardBy[ev.Subject] = ev
	}

	// the session's own 3 s: a 700 ms STT is answered
	if got := heardBy[waits].Data; got["completion_cause"] != "success" || got["text"] != "hello" {
		t.Fatalf("stt_timeout_ms 3000, STT 700 ms: %+v, want success hello", got)
	}
	// the deployment's 300 ms: the same STT is cut
	got := heardBy[cut].Data
	if got["completion_cause"] != "recognizer-error" || got["text"] != "" {
		t.Fatalf("HEARING_STT_TIMEOUT 300ms, STT 700 ms: %+v, want recognizer-error", got)
	}
	if e, _ := got["error"].(string); !strings.Contains(e, "deadline") {
		t.Fatalf("error = %q, want the deadline named", e)
	}

	for _, bad := range []int{0, -1} {
		res := callTool(t, cs, "open", map[string]any{"stt_timeout_ms": bad})
		if !res.IsError || !strings.HasPrefix(toolText(t, res), "bad_argument") {
			t.Fatalf("stt_timeout_ms %d: isError=%v text=%q", bad, res.IsError, toolText(t, res))
		}
	}
}

// The deployment's timeout alone, long enough: a slow STT is answered.
func TestSTTTimeoutDeployment(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.STTTimeout = 2 * time.Second })
	h.stt.mu.Lock()
	h.stt.delay = 700 * time.Millisecond
	h.stt.mu.Unlock()
	_, addr := h.open(t)
	s := newSender(t, addr, 0xA11CE)
	s.tone(0, 8000, 0, 1.0)
	s.silence(0, 1.0, 1.0)
	heard := h.waitType(t, "speechrecog.recognition-complete", 1, 10*time.Second)
	if got := heard[0].Data; got["completion_cause"] != "success" || got["text"] != "hello" {
		t.Fatalf("HEARING_STT_TIMEOUT 2s, STT 700 ms: %+v, want success hello", got)
	}
}
