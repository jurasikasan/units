package body

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// UNIT-231: on a body with barge_in, a phrase does not start while another's
// speech input is open on its ear (its start-of-input seen, its
// recognition-complete not yet): speak_aloud answers barge-in, spoken
// empty, and nothing reaches speaking, so the far end hears nothing of it.
// Once that input's recognition-complete came, a phrase plays as before. Its
// own voice's onset does not hold it back; a body without barge_in talks on.
func TestNoPhraseOverAnOpenInput(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing"}
	hs := hearing.server()
	defer hs.Close()
	speaking := &fakeSpeaking{rdb: rdb}
	sp := speaking.server()
	defer sp.Close()
	r := startHost(t, rdb, "bodies", HostConfig{HearingURL: hs.URL, SpeakingURL: sp.URL + "/"})
	r.srv = httptest.NewServer(r.host.Handler())
	defer r.srv.Close()

	for _, c := range []struct {
		name    string
		bargeIn bool
		session string
	}{{"polite", true, "hs-1"}, {"talks", false, "hs-2"}} {
		spec := Spec{Senses: []string{"hearing"}, Voice: "piper_lessac", BargeIn: c.bargeIn}
		if code, raw := do(t, http.MethodPut, r.srv.URL+"/bodies/"+c.name, spec); code != http.StatusCreated {
			t.Fatalf("PUT %s: %d %s", c.name, code, raw)
		}
		b := r.host.Body(c.name)
		eventually(t, c.name+"'s ear", func() bool { return senseOn(b, "ear") })
		line := newSink(t, 1)
		do(t, http.MethodPut, r.srv.URL+"/bodies/"+c.name+"/mouth/targets/line", map[string]any{"to": line.addr()})
		cs := clientAt(t, r.srv.URL+"/bodies/"+c.name+"/mcp")
		speaks := func() int { _, s, _ := speaking.snapshot(); return len(s) }

		// Its own voice coming back: no one else is speaking.
		publish(t, rdb, HearingStream, "/senses/hearing", "speechrecog.start-of-input", c.session,
			map[string]any{"session_id": c.session, "request_id": "own-1", "source": b.mouthSource()})
		// The far end began to speak and has not finished.
		publish(t, rdb, HearingStream, "/senses/hearing", "speechrecog.start-of-input", c.session,
			map[string]any{"session_id": c.session, "request_id": "utt-1", "source": "0000a11c"})
		eventually(t, c.name+" heard it", func() bool { return b.Counts.Relayed.Load() >= 2 })

		before := speaks()
		out := call(t, cs, "speak_aloud", map[string]any{"text": "hello, who is there?"})
		if !c.bargeIn {
			if out["completion_cause"] != "normal" || out["spoken"] != "hello, who is there?" || speaks() != before+1 {
				t.Fatalf("talks: %v", out)
			}
			continue
		}
		if out["completion_cause"] != "barge-in" || out["spoken"] != "" || out["listeners"] != float64(1) || speaks() != before {
			t.Fatalf("over an open input: %v, speaks %d → %d", out, before, speaks())
		}
		if got := speaking.bargedIn(); len(got) != 0 {
			t.Fatalf("nothing played, nothing to cut: %v", got)
		}
		var act map[string]any
		for _, e := range entries(t, rdb, "body_polite_events") {
			if e["ce_type"] == actComplete {
				_ = json.Unmarshal([]byte(e["data"].(string)), &act)
			}
		}
		if res, _ := act["result"].(map[string]any); res["completion_cause"] != "barge-in" || res["spoken"] != "" {
			t.Fatalf("act: %v", act)
		}

		// Its recognition-complete closes it: the next phrase plays.
		publish(t, rdb, HearingStream, "/senses/hearing", "speechrecog.recognition-complete", c.session,
			map[string]any{"session_id": c.session, "request_id": "utt-1", "source": "0000a11c", "text": "hello?"})
		eventually(t, "the input closed", func() bool { return !b.othersTalking() })
		out = call(t, cs, "speak_aloud", map[string]any{"text": "hello, who is there?"})
		if out["completion_cause"] != "normal" || out["spoken"] != "hello, who is there?" || speaks() != before+1 {
			t.Fatalf("after the input closed: %v", out)
		}
	}
}
