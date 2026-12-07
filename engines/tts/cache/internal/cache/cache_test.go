package cache

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const base = `{"model":"zonos3","voice":"ru_vera","input":"Алло, здравствуйте!","response_format":"wav","speed":1.0,"instructions":"calm"}`

func mustKey(t *testing.T, body, rev string) string {
	t.Helper()
	r, err := ParseRequest([]byte(body))
	if err != nil {
		t.Fatalf("parse %s: %v", body, err)
	}
	return r.Key(rev)
}

func TestKeyChangesWithWhatChangesTheAudio(t *testing.T) {
	k := mustKey(t, base, "v1")
	same := `{ "instructions":"calm", "speed":1.0, "response_format":"wav", "input":"Алло, здравствуйте!", "voice":"ru_vera", "model":"zonos3" }`
	if mustKey(t, same, "v1") != k {
		t.Fatal("key order and whitespace changed the key")
	}
	for name, body := range map[string]string{
		"model":        strings.Replace(base, `"zonos3"`, `"piper"`, 1),
		"voice":        strings.Replace(base, `"ru_vera"`, `"uk_olena"`, 1),
		"input":        strings.Replace(base, `здравствуйте!`, `здравствуйте.`, 1),
		"input case":   strings.Replace(base, `Алло`, `алло`, 1),
		"format":       strings.Replace(base, `"wav"`, `"mp3"`, 1),
		"speed":        strings.Replace(base, `1.0`, `1.25`, 1),
		"instructions": strings.Replace(base, `"calm"`, `"cheerful"`, 1),
		"language":     strings.Replace(base, `}`, `,"language":"ru"}`, 1),
	} {
		if mustKey(t, body, "v1") == k {
			t.Errorf("a change of %s did not change the key", name)
		}
	}
	if mustKey(t, base, "v2") == k {
		t.Error("a new upstream revision did not change the key")
	}
}

func TestParseRequestRefusesWhatIsNoObject(t *testing.T) {
	for _, b := range []string{``, `[]`, `"x"`, `{"a":1} {}`, `{`} {
		if _, err := ParseRequest([]byte(b)); err == nil {
			t.Errorf("%q parsed", b)
		}
	}
}

func put(t *testing.T, s *Store, key string, n int) {
	t.Helper()
	if err := s.Put(Meta{Key: key, ContentType: "audio/wav", Revision: "v1"}, bytes.Repeat([]byte{'a'}, n)); err != nil {
		t.Fatal(err)
	}
}

func TestStoreEvictsLeastRecentlyUsed(t *testing.T) {
	for _, dir := range []string{"", t.TempDir()} {
		s, err := OpenStore(dir, 100, "v1")
		if err != nil {
			t.Fatal(err)
		}
		put(t, s, "a", 40)
		put(t, s, "b", 40)
		s.Get("a") // a used after b
		put(t, s, "c", 40)
		if !s.Has("a") || s.Has("b") || !s.Has("c") {
			t.Errorf("dir %q: a %v b %v c %v, want b evicted", dir, s.Has("a"), s.Has("b"), s.Has("c"))
		}
		if err := s.Put(Meta{Key: "big"}, make([]byte, 101)); err == nil {
			t.Errorf("dir %q: audio over the whole limit kept", dir)
		}
		if n, b, _ := s.Stats(); n != 2 || b != 80 {
			t.Errorf("dir %q: %d entries %d bytes", dir, n, b)
		}
	}
}

func TestStoreOnDiskOutlivesTheProcessAndDropsOtherRevisions(t *testing.T) {
	dir := t.TempDir()
	s, _ := OpenStore(dir, 1000, "v1")
	put(t, s, "a", 10)
	put(t, s, "b", 20)
	// A crash between audio and meta: an audio file with no meta.
	if err := writeFileAtomic(s.audioPath("orphan"), []byte("x")); err != nil {
		t.Fatal(err)
	}

	again, err := OpenStore(dir, 1000, "v1")
	if err != nil {
		t.Fatal(err)
	}
	body, meta, ok := again.Get("b")
	if !ok || len(body) != 20 || meta.ContentType != "audio/wav" || meta.Revision != "v1" {
		t.Fatalf("b after reopen: ok %v len %d meta %+v", ok, len(body), meta)
	}
	if n, _, _ := again.Stats(); n != 2 {
		t.Fatalf("%d entries after reopen, want 2 (the orphan dropped)", n)
	}

	next, _ := OpenStore(dir, 1000, "v2")
	if n, _, _ := next.Stats(); n != 0 {
		t.Fatalf("%d entries of revision v1 kept under v2", n)
	}
}

// fakeTTS is an upstream that answers each speech with its own bytes and
// counts the calls.
type fakeTTS struct {
	calls atomic.Int32
	delay time.Duration
}

func (f *fakeTTS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/v1/audio/voices":
		_, _ = io.WriteString(w, `{"voices":[{"id":"ru_vera"}]}`)
	case "/v1/audio/speech":
		n := f.calls.Add(1)
		time.Sleep(f.delay)
		body, _ := io.ReadAll(r.Body)
		if bytes.Contains(body, []byte(`"refuse"`)) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"no such voice"}}`)
			return
		}
		if bytes.Contains(body, []byte(`"sse"`)) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"type\":\"speech.audio.done\"}\n\n")
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = fmt.Fprintf(w, "RIFF call %d of %s", n, body)
	default:
		http.NotFound(w, r)
	}
}

func newCache(t *testing.T, f *fakeTTS, rev string, dir string) (*httptest.Server, *Server) {
	t.Helper()
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	u, _ := url.Parse(up.URL)
	store, err := OpenStore(dir, 1<<20, rev)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Config{Upstream: u, Revision: rev, Timeout: 5 * time.Second, MaxResponseBytes: 1 << 20}, store)
	c := httptest.NewServer(srv.Handler())
	t.Cleanup(c.Close)
	return c, srv
}

func speak(t *testing.T, c *httptest.Server, body string) (int, string, []byte) {
	t.Helper()
	resp, err := http.Post(c.URL+"/v1/audio/speech", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("X-Cache"), b
}

func TestSecondIdenticalRequestIsServedFromTheCache(t *testing.T) {
	f := &fakeTTS{}
	c, _ := newCache(t, f, "v1", t.TempDir())
	code, state, first := speak(t, c, base)
	if code != 200 || state != "miss" {
		t.Fatalf("first: %d %s", code, state)
	}
	code, state, second := speak(t, c, base)
	if code != 200 || state != "hit" || !bytes.Equal(first, second) {
		t.Fatalf("second: %d %s, identical %v", code, state, bytes.Equal(first, second))
	}
	if n := f.calls.Load(); n != 1 {
		t.Fatalf("upstream called %d times", n)
	}
	if _, state, _ := speak(t, c, strings.Replace(base, `1.0`, `1.1`, 1)); state != "miss" {
		t.Fatalf("another speed: %s", state)
	}
}

func TestARevisionChangeMisses(t *testing.T) {
	f := &fakeTTS{}
	dir := t.TempDir()
	c1, _ := newCache(t, f, "zonos3:v0.2.0", dir)
	speak(t, c1, base)
	c2, _ := newCache(t, f, "zonos3:v0.3.0", dir)
	if _, state, _ := speak(t, c2, base); state != "miss" {
		t.Fatalf("after a new revision: %s", state)
	}
	if n := f.calls.Load(); n != 2 {
		t.Fatalf("upstream called %d times, want 2", n)
	}
}

func TestIdenticalRequestsAtOnceAreMadeOnce(t *testing.T) {
	f := &fakeTTS{delay: 200 * time.Millisecond}
	c, _ := newCache(t, f, "v1", "")
	var wg sync.WaitGroup
	bodies := make([][]byte, 4)
	for i := range bodies {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, bodies[i] = speak(t, c, base)
		}()
	}
	wg.Wait()
	if n := f.calls.Load(); n != 1 {
		t.Fatalf("upstream called %d times for 4 identical requests", n)
	}
	for _, b := range bodies[1:] {
		if !bytes.Equal(b, bodies[0]) {
			t.Fatal("answers differ")
		}
	}
}

func TestRefusalsPassAndAreNotKept(t *testing.T) {
	f := &fakeTTS{}
	c, _ := newCache(t, f, "v1", "")
	bad := strings.Replace(base, `"ru_vera"`, `"refuse"`, 1)
	for i := 0; i < 2; i++ {
		code, _, b := speak(t, c, bad)
		if code != 400 || !bytes.Contains(b, []byte("no such voice")) {
			t.Fatalf("refusal %d: %d %s", i, code, b)
		}
	}
	if n := f.calls.Load(); n != 2 {
		t.Fatalf("a refusal was kept: upstream called %d times", n)
	}
	if code, _, _ := speak(t, c, `not json`); code != 400 {
		t.Fatalf("a body that is no JSON: %d", code)
	}
}

func TestStreamsPassThroughUncached(t *testing.T) {
	f := &fakeTTS{}
	c, _ := newCache(t, f, "v1", "")
	sse := strings.Replace(base, `}`, `,"stream_format":"sse"}`, 1)
	for i := 0; i < 2; i++ {
		code, state, b := speak(t, c, sse)
		if code != 200 || state != "bypass" || !bytes.Contains(b, []byte("speech.audio.done")) {
			t.Fatalf("stream %d: %d %s %s", i, code, state, b)
		}
	}
	if n := f.calls.Load(); n != 2 {
		t.Fatalf("upstream called %d times, want both streams", n)
	}
}

func TestOtherPathsAreTheUpstreams(t *testing.T) {
	c, _ := newCache(t, &fakeTTS{}, "v1", "")
	resp, err := http.Get(c.URL + "/v1/audio/voices")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Contains(b, []byte("ru_vera")) {
		t.Fatalf("voices: %d %s", resp.StatusCode, b)
	}
}

func TestWarmUpMakesTheFirstCallAHit(t *testing.T) {
	f := &fakeTTS{}
	c, srv := newCache(t, f, "v1", "")
	other := strings.Replace(base, `здравствуйте!`, `до свидания.`, 1)
	resp, err := http.Post(c.URL+"/v1/audio/speech/warm", "application/json",
		strings.NewReader("["+base+","+other+","+strings.Replace(base, `"ru_vera"`, `"refuse"`, 1)+"]"))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("warm: %d", resp.StatusCode)
	}
	deadline := time.Now().Add(5 * time.Second)
	for srv.warm.status().Pending > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	st := srv.warm.status()
	if st.Made != 2 || st.Failed != 1 || st.LastError == "" {
		t.Fatalf("warm status %+v", st)
	}
	for _, b := range []string{base, other} {
		if _, state, _ := speak(t, c, b); state != "hit" {
			t.Fatalf("after warm-up: %s", state)
		}
	}
	if q, a := srv.Warm([]Request{mustReq(t, base)}); q != 0 || a != 1 {
		t.Fatalf("warming a kept phrase: queued %d already %d", q, a)
	}
	if _, err := ParseWarmList([]byte(`[` + strings.Replace(base, `}`, `,"stream_format":"sse"}`, 1) + `]`)); err == nil {
		t.Fatal("a streamed request accepted for warm-up")
	}
}

func mustReq(t *testing.T, b string) Request {
	r, err := ParseRequest([]byte(b))
	if err != nil {
		t.Fatal(err)
	}
	return r
}
