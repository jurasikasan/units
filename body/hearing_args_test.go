package body

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// UNIT-216: hearing's open arguments come in the spec and go to hearing as
// given — on the first open and on every reopen —, idle_timeout_ms staying
// the body's; every event of the session the body opened reaches its stream.
func TestHearingOpensAsTheSpecSays(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing"}
	hs := hearing.server()
	defer hs.Close()
	r := startHost(t, rdb, "bodies", HostConfig{HearingURL: hs.URL})
	r.srv = httptest.NewServer(r.host.Handler())
	defer r.srv.Close()

	spec := `{"senses": ["hearing"], "language": "en", "hearing": {"recognize": ["speech", "dtmf", "tones", "level", "quality", "voice"],
	  "tones_plan": "eu", "onset_ms": 300, "speech_language": "ru"}}`
	if code, raw := do(t, http.MethodPut, r.srv.URL+"/bodies/call1", spec); code != http.StatusCreated {
		t.Fatalf("PUT: %d %s", code, raw)
	}
	b := r.host.Body("call1")
	eventually(t, "an ear", func() bool { return senseOn(b, "ear") })
	want := map[string]any{"recognize": []any{"speech", "dtmf", "tones", "level", "quality", "voice"},
		"tones_plan": "eu", "onset_ms": float64(300), "speech_language": "ru", "idle_timeout_ms": float64(0)}
	if hearing.openCount() != 1 || !reflect.DeepEqual(hearing.opens[0], want) {
		t.Fatalf("open: %v, want %v", hearing.opens, want)
	}
	// The same spec again opens nothing.
	if code, raw := do(t, http.MethodPut, r.srv.URL+"/bodies/call1", spec); code != http.StatusOK || hearing.openCount() != 1 {
		t.Fatalf("PUT again: %d %s, opens %d", code, raw, hearing.openCount())
	}

	// Every type of its own session is republished, as it came.
	for _, typ := range []string{"dtmfrecog.start-of-input", "dtmfrecog.recognition-complete", "tonerecog.start-of-input",
		"tonerecog.recognition-complete", "levelrecog.recognition-complete", "qualityrecog.recognition-complete",
		"voicerecog.recognition-complete", "soundrecog.recognition-complete"} {
		publish(t, rdb, HearingStream, "/senses/hearing", typ, "hs-1", map[string]any{"session_id": "hs-1"})
	}
	eventually(t, "eight republished", func() bool { return len(entries(t, rdb, "body_call1_events")) == 8 })
	for _, e := range entries(t, rdb, "body_call1_events") {
		if e["ce_source"] != "/bodies/call1/hearing" {
			t.Fatalf("source: %v", e)
		}
	}
	if c := b.Counts.Snapshot(); c["relayed"] != 8 || c["unlisted"] != 0 {
		t.Fatalf("counts: %v", c)
	}

	// Reopened after closing by itself: the same arguments.
	publish(t, rdb, HearingStream, "/senses/hearing", "speechrecog.session-closed", "hs-1",
		map[string]any{"session_id": "hs-1", "reason": "failed"})
	eventually(t, "opened again", func() bool { return hearing.openCount() == 2 && senseOn(b, "ear") })
	if !reflect.DeepEqual(hearing.opens[1], want) {
		t.Fatalf("reopened with %v", hearing.opens[1])
	}

	// Without hearing's arguments, as before: idle_timeout_ms and the language only.
	if code, raw := do(t, http.MethodPut, r.srv.URL+"/bodies/plain", Spec{Senses: []string{"hearing"}, Language: "en"}); code != http.StatusCreated {
		t.Fatalf("PUT plain: %d %s", code, raw)
	}
	eventually(t, "a plain ear", func() bool { return hearing.openCount() == 3 })
	if got := hearing.opens[2]; !reflect.DeepEqual(got, map[string]any{"idle_timeout_ms": float64(0), "speech_language": "en"}) {
		t.Fatalf("plain open: %v", got)
	}
}

// Arguments hearing refuses are the spec's refusal: 400 bad_spec with
// hearing's own words, nothing made and nothing left open; a body already
// there under that name stays as it was.
func TestHearingRefusesTheSpec(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing", refuse: func(in map[string]any) error {
		if r, _ := in["recognize"].([]any); len(r) > 0 && r[0] == "smell" {
			return errors.New("unsupported_recognizer: smell")
		}
		if _, set := in["tones_plan"]; set && in["tones_plan"] == "mars" {
			return errors.New("bad_argument: tones_plan: no such plan")
		}
		return nil
	}}
	hs := hearing.server()
	defer hs.Close()
	r := startHost(t, rdb, "bodies", HostConfig{HearingURL: hs.URL})
	r.srv = httptest.NewServer(r.host.Handler())
	defer r.srv.Close()

	if code, raw := do(t, http.MethodPut, r.srv.URL+"/bodies/a", `{"senses": ["hearing"], "hearing": {"recognize": ["speech"]}}`); code != http.StatusCreated {
		t.Fatalf("PUT: %d %s", code, raw)
	}
	b := r.host.Body("a")
	eventually(t, "an ear", func() bool { return senseOn(b, "ear") })
	for what, c := range map[string]struct{ spec, says string }{
		"a recogniser hearing has not": {`{"senses": ["hearing"], "hearing": {"recognize": ["smell"]}}`, "bad_spec: hearing: unsupported_recognizer: smell"},
		"a plan hearing has not":       {`{"senses": ["hearing"], "hearing": {"recognize": ["tones"], "tones_plan": "mars"}}`, "bad_spec: hearing: bad_argument"},
		"idle_timeout_ms, the body's":  {`{"senses": ["hearing"], "hearing": {"idle_timeout_ms": 5000}}`, "bad_spec: hearing: idle_timeout_ms"},
		"no hearing to give them to":   {`{"hearing": {"recognize": ["speech"]}}`, "bad_spec: hearing:"},
		"not an object":                {`{"senses": ["hearing"], "hearing": ["speech"]}`, "bad_spec:"},
	} {
		for _, name := range []string{"a", "b"} {
			code, raw := do(t, http.MethodPut, r.srv.URL+"/bodies/"+name, c.spec)
			if code != http.StatusBadRequest || !strings.HasPrefix(string(raw), c.says) {
				t.Fatalf("%s, %s: %d %s", what, name, code, raw)
			}
		}
	}
	if r.host.Body("a") != b || r.host.Body("b") != nil || len(r.host.List()) != 1 {
		t.Fatalf("after refusals: %v", r.host.List())
	}
	if hearing.openCount() != 1 || len(hearing.closed()) != 0 {
		t.Fatalf("opens %d, closes %v", hearing.openCount(), hearing.closed())
	}
	if l := lifeOf(t, rdb, "body_a_events"); len(l) != 2 { // made, its ear attached; nothing of the refusals
		t.Fatalf("a's life: %v", l)
	}
}
