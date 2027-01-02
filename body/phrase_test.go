package body

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// piece is one call of a phrase that grows: speak_aloud with _meta.phrase.
func piece(t *testing.T, ctx context.Context, cs *mcp.ClientSession, id, words string, meta map[string]any) (map[string]any, error) {
	t.Helper()
	m := map[string]any{"id": id}
	for k, v := range meta {
		m[k] = v
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "speak_aloud", Arguments: map[string]any{"text": words},
		Meta: mcp.Meta{"phrase": m}})
	if err != nil {
		return nil, err
	}
	if res.IsError {
		t.Fatalf("phrase %s: tool error: %s", id, text(res))
	}
	out, _ := res.StructuredContent.(map[string]any)
	return out, nil
}

func more(t *testing.T, cs *mcp.ClientSession, id, text string) map[string]any {
	t.Helper()
	out, err := piece(t, context.Background(), cs, id, text, map[string]any{"more": true})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func last(t *testing.T, cs *mcp.ClientSession, id, text string) map[string]any {
	t.Helper()
	out, err := piece(t, context.Background(), cs, id, text, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// acts is every act-complete on a body's stream so far.
func acts(t *testing.T, rdb *redis.Client, stream string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, e := range entries(t, rdb, stream) {
		if e["ce_type"] == actComplete {
			var d map[string]any
			_ = json.Unmarshal([]byte(e["data"].(string)), &d)
			out = append(out, d)
		}
	}
	return out
}

type phraseRig struct {
	rdb      *redis.Client
	speaking *fakeSpeaking
	hearing  *fakeSense
	srv      *httptest.Server
	b        *Body
	cs       *mcp.ClientSession
}

func newPhraseRig(t *testing.T, spec Spec, hc HostConfig) *phraseRig {
	t.Helper()
	r := &phraseRig{rdb: testRedis(t), speaking: &fakeSpeaking{}, hearing: &fakeSense{kind: "hearing"}}
	r.speaking.rdb = r.rdb
	sp := r.speaking.server()
	t.Cleanup(sp.Close)
	hs := r.hearing.server()
	t.Cleanup(hs.Close)
	hc.SpeakingURL, hc.HearingURL = sp.URL+"/", hs.URL
	h := startHost(t, r.rdb, "bodies", hc)
	r.srv = httptest.NewServer(h.host.Handler())
	t.Cleanup(r.srv.Close)
	spec.Voice = "piper_lessac"
	if code, raw := do(t, http.MethodPut, r.srv.URL+"/bodies/a", spec); code != http.StatusCreated {
		t.Fatalf("PUT a: %d %s", code, raw)
	}
	r.b = h.host.Body("a")
	if len(spec.Senses) > 0 {
		eventually(t, "the ear", func() bool { return senseOn(r.b, "ear") })
	}
	line := newSink(t, 1)
	do(t, http.MethodPut, r.srv.URL+"/bodies/a/mouth/targets/line", map[string]any{"to": line.addr()})
	r.cs = clientAt(t, r.srv.URL+"/bodies/a/mcp")
	return r
}

// UNIT-242: a phrase fed in three calls is one speak opened with more, the
// rest handed on by append, the last without more; the pieces with more are
// answered at once, open; the last once it is spoken, for all of it; one act
// on the stream, its text all of it.
func TestAPhraseGrows(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, Spec{}, HostConfig{})
	r.speaking.speakFor = 100 * time.Millisecond

	if out := more(t, r.cs, "p1", "Hello, "); out["open"] != true {
		t.Fatalf("first piece: %v", out)
	}
	eventually(t, "speaking has it", func() bool { _, s, _ := r.speaking.snapshot(); return len(s) == 1 })
	if out := more(t, r.cs, "p1", "who is "); out["open"] != true {
		t.Fatalf("second piece: %v", out)
	}
	out := last(t, r.cs, "p1", "there?")
	if out["completion_cause"] != "normal" || out["spoken"] != "Hello, who is there?" || out["listeners"] != float64(1) || out["open"] != nil {
		t.Fatalf("the phrase: %v", out)
	}

	_, speaks, _ := r.speaking.snapshot()
	if len(speaks) != 1 || speaks[0]["text"] != "Hello, " || speaks[0]["more"] != true {
		t.Fatalf("speaks: %v", speaks)
	}
	var fed strings.Builder
	apps := r.speaking.appended()
	for _, a := range apps {
		fed.WriteString(a["text"].(string))
	}
	if fed.String() != "who is there?" || apps[len(apps)-1]["more"] != nil {
		t.Fatalf("appends: %v", apps)
	}
	all := acts(t, r.rdb, "body_a_events")
	if len(all) != 1 {
		t.Fatalf("acts: %v", all)
	}
	if args, _ := all[0]["args"].(map[string]any); all[0]["tool"] != "speak_aloud" || args["text"] != "Hello, who is there?" {
		t.Fatalf("act: %v", all[0])
	}
	// A late call of it gets its answer, and says nothing.
	if again := last(t, r.cs, "p1", " More."); again["spoken"] != "Hello, who is there?" {
		t.Fatalf("late call: %v", again)
	}
}

// A phrase is one act: another act waits until it is answered.
func TestAnActWaitsForAPhrase(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, Spec{}, HostConfig{})
	more(t, r.cs, "p1", "Hello, ")
	eventually(t, "it plays", func() bool { r.b.mu.Lock(); defer r.b.mu.Unlock(); return r.b.playing != "" })
	skipped := make(chan struct{})
	go func() {
		call(t, r.cs, "skip_turn", map[string]any{})
		close(skipped)
	}()
	select {
	case <-skipped:
		t.Fatal("skip_turn did not wait for the phrase")
	case <-time.After(300 * time.Millisecond):
	}
	more(t, r.cs, "p1", "who is there?") // its own pieces do not wait
	last(t, r.cs, "p1", "")
	<-skipped
	all := acts(t, r.rdb, "body_a_events")
	if len(all) != 2 || all[0]["tool"] != "speak_aloud" || all[1]["tool"] != "skip_turn" {
		t.Fatalf("acts: %v", all)
	}
}

// A barge-in cuts the phrase: the next piece is answered at once with what
// was spoken, and its text is not said.
func TestABargeInEndsAPhrase(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, Spec{Senses: []string{"hearing"}, BargeIn: true}, HostConfig{})
	r.speaking.speakFor = 5 * time.Second
	more(t, r.cs, "p1", "Hello, ")
	eventually(t, "it plays", func() bool { r.b.mu.Lock(); defer r.b.mu.Unlock(); return r.b.playing != "" })
	publish(t, r.rdb, HearingStream, "/senses/hearing", "speechrecog.start-of-input", "hs-1",
		map[string]any{"session_id": "hs-1", "request_id": "utt-1", "source": "0000a11c"})
	eventually(t, "the phrase cut", func() bool { return len(r.speaking.bargedIn()) == 1 })
	var out map[string]any
	eventually(t, "a piece told it was cut", func() bool {
		out = more(t, r.cs, "p1", "who is there?")
		return out["open"] == nil
	})
	if out["completion_cause"] != "barge-in" || out["spoken"] != "hello," {
		t.Fatalf("after the cut: %v", out)
	}
	if out := last(t, r.cs, "p1", ""); out["completion_cause"] != "barge-in" {
		t.Fatalf("the close: %v", out)
	}
	for _, a := range r.speaking.appended() {
		if a["text"] == "who is there?" {
			r.speaking.mu.Lock()
			_, open := r.speaking.growing[a["request_id"].(string)]
			r.speaking.mu.Unlock()
			if open {
				t.Fatalf("text after the cut was taken: %v", a)
			}
		}
	}
}

// A phrase opened while someone else speaks says nothing; each call of it
// comes to barge-in.
func TestAPhraseNotOverAnother(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, Spec{Senses: []string{"hearing"}, BargeIn: true}, HostConfig{})
	publish(t, r.rdb, HearingStream, "/senses/hearing", "speechrecog.start-of-input", "hs-1",
		map[string]any{"session_id": "hs-1", "request_id": "utt-1", "source": "0000a11c"})
	eventually(t, "it heard", func() bool { return r.b.othersTalking() })
	more(t, r.cs, "p1", "Hello, ")
	if out := last(t, r.cs, "p1", "who is there?"); out["completion_cause"] != "barge-in" || out["spoken"] != "" {
		t.Fatalf("over another: %v", out)
	}
	if _, speaks, _ := r.speaking.snapshot(); len(speaks) != 0 {
		t.Fatalf("speaks: %v", speaks)
	}
}

// The closing call cancelled stops the phrase, as a cancelled speak_aloud
// does; so does a piece with stop, for a head with no call in flight.
func TestACancelledGrowingPhraseStops(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, Spec{}, HostConfig{})
	r.speaking.speakFor = 5 * time.Second

	more(t, r.cs, "p1", "Hello, ")
	eventually(t, "it plays", func() bool { r.b.mu.Lock(); defer r.b.mu.Unlock(); return r.b.playing != "" })
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan error, 1)
	go func() { _, err := piece(t, ctx, r.cs, "p1", "who is there?", nil); got <- err }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	if err := <-got; err == nil {
		t.Fatal("the cancelled closing call was answered")
	}
	eventually(t, "stopped", func() bool { return len(r.speaking.stopped()) == 1 })
	if act := lastAct(t, r.rdb, "body_a_events", 1); act["result"].(map[string]any)["completion_cause"] != "cancelled" {
		t.Fatalf("act: %v", act)
	}

	more(t, r.cs, "p2", "Hello again, ")
	eventually(t, "it plays", func() bool { r.b.mu.Lock(); defer r.b.mu.Unlock(); return r.b.playing != "" })
	out, err := piece(t, context.Background(), r.cs, "p2", "", map[string]any{"stop": true})
	if err != nil || out["completion_cause"] != "cancelled" || len(r.speaking.stopped()) != 2 {
		t.Fatalf("stop: %v %v, stops %v", out, err, r.speaking.stopped())
	}
}

// A phrase nobody closes is closed by the body after PhraseIdle, and what
// came of it is said.
func TestAPhraseLeftOpenIsClosed(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, Spec{}, HostConfig{PhraseIdle: 200 * time.Millisecond})
	more(t, r.cs, "p1", "Hello, who is there?")
	act := lastAct(t, r.rdb, "body_a_events", 1)
	if res := act["result"].(map[string]any); res["completion_cause"] != "normal" || res["spoken"] != "Hello, who is there?" {
		t.Fatalf("act: %v", act)
	}
	apps := r.speaking.appended()
	if len(apps) != 1 || apps[0]["text"] != "" || apps[0]["more"] != nil {
		t.Fatalf("the close: %v", apps)
	}
}
