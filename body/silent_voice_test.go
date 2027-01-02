package body

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// UNIT-292: a phrase whose mouth has no target of sound is said in the host's
// silent voice, and in the body's own while one takes the sound; with no
// silent voice configured, always in its own.
func TestASilentVoiceWhenNobodyTakesTheSound(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	speaking := &fakeSpeaking{rdb: rdb}
	sp := speaking.server()
	defer sp.Close()
	h := startHost(t, rdb, "bodies", HostConfig{SpeakingURL: sp.URL + "/", SilentVoice: "silent_any"})
	if _, _, err := h.host.Put("a", Spec{Voice: "piper_lessac"}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h.host.Handler())
	defer srv.Close()
	a := h.host.Body("a")

	bus, ear := newTold(t), newSink(t, 1)
	pair := func(id string, target map[string]any) {
		t.Helper()
		if code, raw := do(t, http.MethodPut, srv.URL+"/bodies/a/mouth/targets/"+id, target); code >= 300 {
			t.Fatalf("PUT %s: %d %s", id, code, raw)
		}
	}
	voice := func() any {
		t.Helper()
		out, err := a.SpeakAloud(context.Background(), "Good evening.", "")
		if err != nil || out.Spoken != "Good evening." || out.Listeners == 0 {
			t.Fatalf("%+v %v", out, err)
		}
		speaking.mu.Lock()
		defer speaking.mu.Unlock()
		return speaking.speaks[len(speaking.speaks)-1]["voice_name"]
	}
	words := map[string]any{"in": bus.URL, "as": "urn:body:a:"}
	both := map[string]any{"in": bus.URL, "as": "urn:body:a:", "to": ear.addr()}

	pair("b", words)
	pair("c", words)
	if v := voice(); v != "silent_any" {
		t.Errorf("told in words only: voice_name %v", v)
	}
	pair("c", both)
	if v := voice(); v != nil {
		t.Errorf("one takes the sound: voice_name %v, want the session's own", v)
	}
	pair("c", words)
	if v := voice(); v != "silent_any" {
		t.Errorf("it stopped listening: voice_name %v", v)
	}
	if n := len(speaking.opens); n != 1 || speaking.opens[0]["voice_name"] != "piper_lessac" {
		t.Errorf("one session, in its own voice: %v", speaking.opens)
	}

	a.Cfg.SilentVoice = ""
	if v := voice(); v != nil {
		t.Errorf("not configured: voice_name %v", v)
	}
}

func TestCheckVoice(t *testing.T) {
	t.Parallel()
	for v, ok := range map[string]bool{"silent_any": true, "zonos3_ru_vera": true, "silent": false, "_any": false, "silent_": false} {
		if err := CheckVoice(v); (err == nil) != ok {
			t.Errorf("%q: %v", v, err)
		}
	}
}
