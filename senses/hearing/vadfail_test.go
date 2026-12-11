package hearing

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// syncBuffer is a log destination safe to read while the worker writes.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// A VAD engine that cannot answer makes its windows silence, as before,
// but no longer silently (UNIT-194): a session where it failed throughout
// read as one where nobody spoke. The first failure and the recovery are
// logged once each, with how much was heard as silence, and speech is
// heard again once the engine answers.
func TestVADFailureIsLoggedNotSilent(t *testing.T) {
	vf := newVADFake()
	defer vf.Close()
	const failFirst = 40 // 1.28 s of windows: the first tone and a little after
	var mu sync.Mutex
	posts := 0
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			mu.Lock()
			posts++
			n := posts
			mu.Unlock()
			if n <= failFirst {
				_, _ = io.Copy(io.Discard, r.Body)
				http.Error(w, "engine unavailable", http.StatusServiceUnavailable)
				return
			}
		}
		req, _ := http.NewRequestWithContext(r.Context(), r.Method, vf.URL+r.URL.Path, r.Body)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer failing.Close()

	logs := &syncBuffer{}
	prev := log.Writer()
	log.SetOutput(logs)
	defer log.SetOutput(prev)

	h := newHarness(t, func(c *Config) {
		c.VADKind = "silero"
		c.VADURL = failing.URL
	})
	id, addr := h.open(t)
	s := newSender(t, addr, 0xA11CE)
	s.tone(0, 8000, 0, 1.0) // heard while the engine fails: silence
	s.silence(0, 1.0, 1.0)
	s.tone(0, 8000, 2.0, 1.0) // heard once it answers
	s.silence(0, 3.0, 1.0)
	h.waitType(t, "speechrecog.recognition-complete", 1, 5*time.Second)
	if err := h.svc.Close(id); err != nil {
		t.Fatal(err)
	}
	h.waitType(t, "speechrecog.session-closed", 1, 5*time.Second)

	if n := len(h.events("speechrecog.start-of-input")); n != 1 {
		t.Fatalf("start-of-input = %d, want 1 (the second tone only)", n)
	}
	out := logs.String()
	if n := strings.Count(out, "voice activity detector failing"); n != 1 {
		t.Fatalf("failure logged %d times, want once:\n%s", n, out)
	}
	if !strings.Contains(out, "failed 40 windows in a row (1.28s heard as silence); it answers again") {
		t.Fatalf("no recovery line naming 40 windows:\n%s", out)
	}
	if !strings.Contains(out, "engine unavailable") {
		t.Fatalf("the engine's error is not in the log:\n%s", out)
	}
}
