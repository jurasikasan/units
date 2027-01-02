package body

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// UNIT-232: a speak_aloud its caller cancels (the handler's context done,
// as MCP's notifications/cancelled makes it) stops the phrase through
// speaking's stop on the phrase's session, and its act says what speaking
// says of it: cancelled, spoken so far. A phrase nobody cancels plays out as
// before.
func TestACancelledPhraseStops(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	speaking := &fakeSpeaking{rdb: rdb, speakFor: 2 * time.Second}
	sp := speaking.server()
	defer sp.Close()
	r := startHost(t, rdb, "bodies", HostConfig{SpeakingURL: sp.URL + "/"})
	r.srv = httptest.NewServer(r.host.Handler())
	defer r.srv.Close()
	if code, raw := do(t, http.MethodPut, r.srv.URL+"/bodies/a", Spec{Voice: "piper_lessac"}); code != http.StatusCreated {
		t.Fatalf("PUT a: %d %s", code, raw)
	}
	b := r.host.Body("a")
	line := newSink(t, 1)
	do(t, http.MethodPut, r.srv.URL+"/bodies/a/mouth/targets/line", map[string]any{"to": line.addr()})
	cs := clientAt(t, r.srv.URL+"/bodies/a/mcp")

	ctx, cancel := context.WithCancel(context.Background())
	failed := make(chan error, 1)
	go func() {
		_, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "speak_aloud", Arguments: map[string]any{"text": "hello, who is there?"}})
		failed <- err
	}()
	eventually(t, "it plays", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.playing != "" })
	cancel()
	if err := <-failed; !errors.Is(err, context.Canceled) {
		t.Fatalf("the cancelled caller got %v", err)
	}
	eventually(t, "the phrase stopped", func() bool { return len(speaking.stopped()) == 1 })
	if got := speaking.stopped(); got[0] != "spk-1" {
		t.Fatalf("stop on %v", got)
	}
	act := lastAct(t, rdb, "body_a_events", 1)
	if res, _ := act["result"].(map[string]any); act["is_error"] != false || res["completion_cause"] != "cancelled" ||
		res["spoken"] != "hello," || res["listeners"] != float64(1) {
		t.Fatalf("act: %v", act)
	}
	if at(t, act, "ended_at").Sub(at(t, act, "started_at")) > 1500*time.Millisecond {
		t.Fatalf("the phrase played on: %v", act)
	}

	// Nobody cancels: it plays out, nothing stopped.
	speaking.mu.Lock()
	speaking.speakFor = 100 * time.Millisecond
	speaking.mu.Unlock()
	out := call(t, cs, "speak_aloud", map[string]any{"text": "hello, who is there?"})
	if out["completion_cause"] != "normal" || out["spoken"] != "hello, who is there?" || len(speaking.stopped()) != 1 {
		t.Fatalf("uncancelled: %v, stops %v", out, speaking.stopped())
	}
}

// lastAct waits for the nth act-complete on a stream and gives its data.
func lastAct(t *testing.T, rdb *redis.Client, stream string, nth int) map[string]any {
	t.Helper()
	var acts []map[string]any
	eventually(t, "the act on the stream", func() bool {
		acts = nil
		for _, e := range entries(t, rdb, stream) {
			if e["ce_type"] == actComplete {
				var d map[string]any
				_ = json.Unmarshal([]byte(e["data"].(string)), &d)
				acts = append(acts, d)
			}
		}
		return len(acts) >= nth
	})
	return acts[nth-1]
}

func at(t *testing.T, act map[string]any, key string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339Nano, act[key].(string))
	if err != nil {
		t.Fatal(err)
	}
	return v
}
