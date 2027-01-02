package body

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// UNIT-218: with barge_in in its spec, a body's phrase is cut when its ear
// reports someone else beginning to speak; speak_aloud and its act say
// barge-in and how much was spoken. Its own voice heard back does not cut
// it, and a body without barge_in talks on.
func TestBargeIn(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing"}
	hs := hearing.server()
	defer hs.Close()
	speaking := &fakeSpeaking{rdb: rdb, speakFor: 2 * time.Second}
	sp := speaking.server()
	defer sp.Close()
	r := startHost(t, rdb, "bodies", HostConfig{HearingURL: hs.URL, SpeakingURL: sp.URL + "/"})
	r.srv = httptest.NewServer(r.host.Handler())
	defer r.srv.Close()

	for _, c := range []struct {
		name    string
		bargeIn bool
		session string // hearing's session of that body, in the order made
	}{{"cut", true, "hs-1"}, {"talks", false, "hs-2"}} {
		spec := Spec{Senses: []string{"hearing"}, Voice: "piper_lessac", BargeIn: c.bargeIn}
		if code, raw := do(t, http.MethodPut, r.srv.URL+"/bodies/"+c.name, spec); code != http.StatusCreated {
			t.Fatalf("PUT %s: %d %s", c.name, code, raw)
		}
		b := r.host.Body(c.name)
		eventually(t, c.name+"'s ear", func() bool { return senseOn(b, "ear") })
		line := newSink(t, 1)
		do(t, http.MethodPut, r.srv.URL+"/bodies/"+c.name+"/mouth/targets/line", map[string]any{"to": line.addr(), "as": "urn:body:" + c.name + ":"})
		cs := clientAt(t, r.srv.URL+"/bodies/"+c.name+"/mcp")

		answer := make(chan map[string]any, 1)
		before := len(speaking.bargedIn())
		go func() { answer <- call(t, cs, "speak_aloud", map[string]any{"text": "hello, who is there?"}) }()
		eventually(t, c.name+" plays", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.playing != "" })

		// Its own voice, heard back on the line, is not another speaking.
		for _, own := range []string{b.mouthSource(), "urn:body:" + c.name + ":"} {
			publish(t, rdb, HearingStream, "/senses/hearing", "speechrecog.start-of-input", c.session,
				map[string]any{"session_id": c.session, "source": own})
		}
		time.Sleep(200 * time.Millisecond)
		if got := speaking.bargedIn(); len(got) != before {
			t.Fatalf("%s: cut by its own voice: %v", c.name, got)
		}
		// The other side begins to speak, twice: one barge-in.
		for range 2 {
			publish(t, rdb, HearingStream, "/senses/hearing", "speechrecog.start-of-input", c.session,
				map[string]any{"session_id": c.session, "source": "urn:body:mira:"})
		}
		out := <-answer
		if !c.bargeIn {
			if out["completion_cause"] != "normal" || out["spoken"] != "hello, who is there?" || len(speaking.bargedIn()) != before {
				t.Fatalf("talks: %v, barged %v", out, speaking.bargedIn())
			}
			continue
		}
		if out["completion_cause"] != "barge-in" || out["spoken"] != "hello," || out["listeners"] != float64(1) {
			t.Fatalf("cut: %v", out)
		}
		time.Sleep(100 * time.Millisecond)
		if got := speaking.bargedIn(); len(got) != 1 || b.Counts.BargeIns.Load() != 1 {
			t.Fatalf("barge_in_occurred: %v, counted %d", got, b.Counts.BargeIns.Load())
		}
		var act map[string]any
		for _, e := range entries(t, rdb, "body_cut_events") {
			if e["ce_type"] == actComplete {
				_ = json.Unmarshal([]byte(e["data"].(string)), &act)
			}
		}
		if res, _ := act["result"].(map[string]any); res["completion_cause"] != "barge-in" || res["spoken"] != "hello," {
			t.Fatalf("act: %v", act)
		}
	}

	// barge_in needs a voice and an ear.
	for _, spec := range []string{`{"senses": ["hearing"], "barge_in": true}`, `{"voice": "piper_lessac", "barge_in": true}`} {
		if code, raw := do(t, http.MethodPut, r.srv.URL+"/bodies/x", spec); code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", spec, code, raw)
		}
	}
}
