package hearing

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// inServer serves hearing_in the way cmd/hearing mounts it.
func inServer(t *testing.T, svc *Service) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle("POST /in/{session_id}", svc.InputHandler())
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func post(t *testing.T, url, contentType, body string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Post(url, contentType, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// open answers hearing_in beside audio_in: {HEARING_IN_URL}/in/{session_id}.
func TestMCPOpenAnswersHearingIn(t *testing.T) {
	h := newHarness(t, nil)
	cs := connectMCP(t, h.svc)
	res := callTool(t, cs, "open", map[string]any{})
	if res.IsError {
		t.Fatalf("open: %q", toolText(t, res))
	}
	out := res.StructuredContent.(map[string]any)
	sid := out["session_id"].(string)
	if got, want := out["hearing_in"], "http://hearing:8080/in/"+sid; got != want {
		t.Errorf("hearing_in = %v, want %s", got, want)
	}
	h2 := newHarness(t, func(c *Config) { c.InURL = "http://ear.local:9000/" })
	if got := h2.svc.HearingIn("hr-1"); got != "http://ear.local:9000/in/hr-1" {
		t.Errorf("HearingIn = %s", got)
	}
}

// UNIT-138: words already heard come in as SenML and go out as the sense's
// own recognitions — a start-of-input and its recognition-complete per
// record, in order, the sender's bn as source, SenML's time as perception
// time, the session's language.
func TestHearingInReportsWordsHeard(t *testing.T) {
	h := newHarness(t, nil)
	srv := inServer(t, h.svc)
	id, _, err := h.svc.Open(context.Background(), nil, "en", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now().UTC().Truncate(time.Millisecond)
	status, out := post(t, srv.URL+"/in/"+id, "application/senml+json",
		`[{"bn":"urn:dev:line7:","bt":1795813200,"n":"speech","t":14.25,"vs":"Is anyone there?"},
		  {"bn":"urn:dev:door:","bt":0,"n":"speech","t":-0.5,"vs":"Come in.","is_state":true,"visit":"k1.k2"}]`)
	after := time.Now().UTC()
	if status != http.StatusAccepted || out["accepted"] != float64(2) {
		t.Fatalf("answer %d %v", status, out)
	}
	h.sink.mu.Lock()
	evs := append([]Event(nil), h.sink.Events...)
	h.sink.mu.Unlock()
	if len(evs) != 4 {
		t.Fatalf("got %d events: %+v", len(evs), evs)
	}
	types := []string{TypeStartOfInput, TypeRecognitionComplete, TypeStartOfInput, TypeRecognitionComplete}
	for i, ev := range evs {
		if ev.Type != types[i] || ev.Subject != id || ev.Data["session_id"] != id || ev.Data["input_type"] != "speech" {
			t.Errorf("event %d: %+v", i, ev)
		}
		if ev.Traceparent == "" {
			t.Errorf("event %d has no traceparent", i)
		}
	}
	if evs[0].Data["request_id"] != evs[1].Data["request_id"] || evs[0].Data["request_id"] == evs[2].Data["request_id"] {
		t.Errorf("request ids: %v %v %v", evs[0].Data["request_id"], evs[1].Data["request_id"], evs[2].Data["request_id"])
	}
	rc := evs[1].Data
	if rc["source"] != "urn:dev:line7:" || rc["text"] != "Is anyone there?" || rc["completion_cause"] != CauseSuccess ||
		rc["language"] != "en" || rc["started_at"] != "2026-11-27T21:00:14.250Z" || rc["ended_at"] != rc["started_at"] {
		t.Errorf("first recognition: %v", rc)
	}
	if evs[0].Data["source"] != "urn:dev:line7:" || evs[0].Data["started_at"] != rc["started_at"] {
		t.Errorf("first start: %v", evs[0].Data)
	}
	if evs[3].Data["source"] != "urn:dev:door:" {
		t.Errorf("second source: %v", evs[3].Data["source"])
	}
	// UNIT-258: is_state is the record's own word, passed on; absent, nothing is said.
	if _, said := rc["is_state"]; said || evs[3].Data["is_state"] != true {
		t.Errorf("is_state: %v, %v", rc["is_state"], evs[3].Data["is_state"])
	}
	// UNIT-263: so is the mark of the visit.
	if _, said := rc["visit"]; said || evs[3].Data["visit"] != "k1.k2" {
		t.Errorf("visit: %v, %v", rc["visit"], evs[3].Data["visit"])
	}
	at, err := time.Parse(time.RFC3339Nano, evs[3].Data["started_at"].(string))
	if err != nil {
		t.Fatal(err)
	}
	// bt 0: relative to the arrival, read once when the request came
	if at.Before(before.Add(-500*time.Millisecond)) || at.After(after.Add(-500*time.Millisecond)) {
		t.Errorf("relative time %s not half a second before arrival (%s–%s)", at, before, after)
	}
}

// A pack is checked whole: one bad record and none of it is heard.
func TestHearingInRefusesBadPacksWhole(t *testing.T) {
	h := newHarness(t, nil)
	srv := inServer(t, h.svc)
	id, _ := h.open(t)
	url := srv.URL + "/in/" + id
	for name, body := range map[string]string{
		"not a pack":      `{"n":"speech","vs":"x"}`,
		"empty":           `[]`,
		"another kind":    `[{"bn":"urn:dev:a:","n":"speech","vs":"fine"},{"n":"description","vs":"a room"}]`,
		"empty words":     `[{"bn":"urn:dev:a:","n":"speech","vs":"fine"},{"n":"speech","vs":" "}]`,
		"no words":        `[{"bn":"urn:dev:a:","n":"speech","v":1}]`,
		"no sender":       `[{"n":"speech","vs":"who said it"}]`,
		"must-understand": `[{"bn":"urn:dev:a:","n":"speech","vs":"x","lang_":"en"}]`,
	} {
		if status, _ := post(t, url, "application/json", body); status != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, status)
		}
	}
	if status, _ := post(t, url, "text/plain", `[{"bn":"urn:dev:a:","n":"speech","vs":"x"}]`); status != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain: %d, want 415", status)
	}
	big := `[{"bn":"urn:dev:a:","n":"speech","vs":"` + string(bytes.Repeat([]byte("a"), MaxPack)) + `"}]`
	if status, _ := post(t, url, "application/senml+json", big); status != http.StatusRequestEntityTooLarge {
		t.Errorf("too big: %d, want 413", status)
	}
	if status, _ := post(t, srv.URL+"/in/hr-00000000", "application/senml+json", `[{"bn":"urn:dev:a:","n":"speech","vs":"x"}]`); status != http.StatusNotFound {
		t.Errorf("unknown session: %d, want 404", status)
	}
	h.sink.mu.Lock()
	n := len(h.sink.Events)
	h.sink.mu.Unlock()
	if n != 0 {
		t.Errorf("refused packs made %d events", n)
	}
}

// A closed session takes nothing more; its session-closed stays its last event.
func TestHearingInClosed(t *testing.T) {
	h := newHarness(t, nil)
	srv := inServer(t, h.svc)
	id, _ := h.open(t)
	pack := `[{"bn":"urn:dev:a:","n":"speech","vs":"before"}]`
	if status, _ := post(t, srv.URL+"/in/"+id, "application/senml+json", pack); status != http.StatusAccepted {
		t.Fatalf("open session: %d", status)
	}
	if err := h.svc.Close(id); err != nil {
		t.Fatal(err)
	}
	if status, _ := post(t, srv.URL+"/in/"+id, "application/senml+json", pack); status != http.StatusGone {
		t.Errorf("closed session: %d, want 410", status)
	}
	h.waitType(t, TypeSessionClosed, 1, 2*time.Second)
	h.sink.mu.Lock()
	evs := append([]Event(nil), h.sink.Events...)
	h.sink.mu.Unlock()
	if len(evs) != 3 || evs[2].Type != TypeSessionClosed {
		t.Errorf("events: %+v", evs)
	}
}

// Words coming in are input: a session that hears them does not idle out.
func TestHearingInKeepsTheSessionAwake(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.IdleTimeout = 400 * time.Millisecond })
	srv := inServer(t, h.svc)
	id, _ := h.open(t)
	for range 6 {
		if status, _ := post(t, srv.URL+"/in/"+id, "application/senml+json", `[{"bn":"urn:dev:a:","n":"speech","vs":"still here"}]`); status != http.StatusAccepted {
			t.Fatalf("post: %d", status)
		}
		time.Sleep(150 * time.Millisecond)
	}
	if evs := h.events(TypeSessionClosed); len(evs) != 0 {
		t.Fatalf("closed while hearing words: %+v", evs)
	}
	evs := h.waitType(t, TypeSessionClosed, 1, 2*time.Second)
	if evs[0].Data["reason"] != "idle" {
		t.Errorf("reason %v", evs[0].Data["reason"])
	}
}

const pack = "application/senml+json"

func (h *harness) all() []Event {
	h.sink.mu.Lock()
	defer h.sink.mu.Unlock()
	return append([]Event(nil), h.sink.Events...)
}

// UNIT-291: a sender says it began before its words are there. The start is
// reported at once; its next words end that input, with its own times; blank
// ones end it with nothing heard.
func TestHearingInBeginsBeforeItsWords(t *testing.T) {
	h := newHarness(t, nil)
	srv := inServer(t, h.svc)
	id, _, err := h.svc.Open(context.Background(), nil, "en", "")
	if err != nil {
		t.Fatal(err)
	}
	send := func(body string) {
		t.Helper()
		if status, out := post(t, srv.URL+"/in/"+id, pack, body); status != http.StatusAccepted {
			t.Fatalf("%s: %d %v", body, status, out)
		}
	}
	send(`[{"bn":"urn:body:a:","bt":1795813200,"n":"start-of-input","vs":"speech"}]`)
	evs := h.all()
	if len(evs) != 1 || evs[0].Type != TypeStartOfInput || evs[0].Data["source"] != "urn:body:a:" ||
		evs[0].Data["input_type"] != "speech" || evs[0].Data["started_at"] != "2026-11-27T21:00:00.000Z" {
		t.Fatalf("the start: %+v", evs)
	}
	if err := h.svc.SetLanguage(id, "ru"); err != nil { // from the next utterance on
		t.Fatal(err)
	}
	// Another speaks meanwhile, and a state is told under a's name: neither ends it.
	send(`[{"bn":"urn:body:b:","n":"speech","vs":"Me too."}]`)
	send(`[{"bn":"urn:body:a:","n":"speech","vs":"a hum","is_state":true}]`)
	send(`[{"bn":"urn:body:a:","bt":1795813204.2,"n":"speech","vs":"Is anyone there?","visit":"k1"}]`)
	evs = h.all()
	if len(evs) != 6 {
		t.Fatalf("got %d events: %+v", len(evs), evs)
	}
	rc := evs[5].Data
	if evs[5].Type != TypeRecognitionComplete || rc["request_id"] != evs[0].Data["request_id"] || rc["text"] != "Is anyone there?" ||
		rc["completion_cause"] != CauseSuccess || rc["started_at"] != "2026-11-27T21:00:00.000Z" ||
		rc["ended_at"] != "2026-11-27T21:00:04.200Z" || rc["language"] != "en" || rc["visit"] != "k1" {
		t.Errorf("its words: %v", rc)
	}
	// Words again with no beginning: as they always were.
	send(`[{"bn":"urn:body:a:","bt":1795813300,"n":"speech","vs":"Hello?"}]`)
	evs = h.all()[6:]
	if len(evs) != 2 || evs[0].Data["request_id"] == rc["request_id"] || evs[1].Data["ended_at"] != evs[1].Data["started_at"] {
		t.Errorf("words of no beginning: %+v", evs)
	}
	// Cut before a word; begun again while open; an end told before its beginning.
	send(`[{"bn":"urn:body:a:","bt":1795813400,"n":"start-of-input","vs":"speech"},{"n":"speech","t":1,"vs":""}]`)
	send(`[{"bn":"urn:body:a:","bt":1795813500,"n":"start-of-input","vs":"speech"},{"n":"start-of-input","t":2,"vs":"speech"},{"n":"speech","t":1,"vs":"Again."}]`)
	evs = h.all()[8:]
	if len(evs) != 6 {
		t.Fatalf("got %d events: %+v", len(evs), evs)
	}
	for i := 0; i < 6; i += 2 {
		if evs[i].Type != TypeStartOfInput || evs[i+1].Type != TypeRecognitionComplete || evs[i].Data["request_id"] != evs[i+1].Data["request_id"] {
			t.Errorf("a start and its end: %+v %+v", evs[i], evs[i+1])
		}
	}
	for _, i := range []int{1, 3} {
		if evs[i].Data["completion_cause"] != CauseNoMatch || evs[i].Data["text"] != "" {
			t.Errorf("no words: %v", evs[i].Data)
		}
	}
	if d := evs[5].Data; d["text"] != "Again." || d["ended_at"] != d["started_at"] {
		t.Errorf("an end before its beginning: %v", d)
	}
}

func TestHearingInRefusesBadStarts(t *testing.T) {
	h := newHarness(t, nil)
	srv := inServer(t, h.svc)
	id, _ := h.open(t)
	for name, body := range map[string]string{
		"of something else":             `[{"bn":"urn:body:a:","n":"start-of-input","vs":"dtmf"}]`,
		"of nothing said":               `[{"bn":"urn:body:a:","n":"start-of-input"}]`,
		"no sender":                     `[{"n":"start-of-input","vs":"speech"}]`,
		"blank words, another began":    `[{"bn":"urn:body:a:","n":"start-of-input","vs":"speech"},{"bn":"urn:body:b:","n":"speech","vs":""}]`,
		"blank words, ended already":    `[{"bn":"urn:body:a:","n":"start-of-input","vs":"speech"},{"n":"speech","vs":"x"},{"n":"speech","vs":""}]`,
		"a blank state of one begun":    `[{"bn":"urn:body:a:","n":"start-of-input","vs":"speech"},{"n":"speech","vs":"","is_state":true}]`,
		"no words at all, though begun": `[{"bn":"urn:body:a:","n":"start-of-input","vs":"speech"},{"n":"speech"}]`,
	} {
		if status, _ := post(t, srv.URL+"/in/"+id, pack, body); status != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, status)
		}
	}
	if evs := h.all(); len(evs) != 0 {
		t.Errorf("refused packs made events: %+v", evs)
	}
}

// Every start has its end: one whose words never come is ended by the
// timeout, one open when the session closes before session-closed.
func TestHearingInEndsALostBeginning(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.WordsTimeout = 300 * time.Millisecond })
	srv := inServer(t, h.svc)
	id, _ := h.open(t)
	begin := `[{"bn":"urn:body:a:","n":"start-of-input","vs":"speech"}]`
	if status, _ := post(t, srv.URL+"/in/"+id, pack, begin); status != http.StatusAccepted {
		t.Fatal(status)
	}
	evs := h.waitType(t, TypeRecognitionComplete, 1, 2*time.Second)
	if evs[0].Data["completion_cause"] != CauseNoMatch || evs[0].Data["started_at"] == evs[0].Data["ended_at"] {
		t.Errorf("lost: %v", evs[0].Data)
	}
	if status, _ := post(t, srv.URL+"/in/"+id, pack, begin); status != http.StatusAccepted {
		t.Fatal(status)
	}
	if err := h.svc.Close(id); err != nil {
		t.Fatal(err)
	}
	h.waitType(t, TypeSessionClosed, 1, 2*time.Second)
	all := h.all()
	if len(all) != 5 || all[3].Type != TypeRecognitionComplete || all[3].Data["completion_cause"] != CauseNoMatch || all[4].Type != TypeSessionClosed {
		t.Errorf("events: %+v", all)
	}
}

// recognize [] through the tool is nothing in the sound: a voice on audio_in
// is no source of events and no call to STT, words are heard all the same.
func TestRecognizeNothingHearsWordsOnly(t *testing.T) {
	h := newHarness(t, nil)
	srv := inServer(t, h.svc)
	res := callTool(t, connectMCP(t, h.svc), "open", map[string]any{"recognize": []any{}})
	if res.IsError {
		t.Fatalf("open: %q", toolText(t, res))
	}
	out := res.StructuredContent.(map[string]any)
	id := out["session_id"].(string)
	s := newSender(t, out["audio_in"].(string), 0xA)
	s.tone(0, 8000, 0, 1)
	s.silence(0, 1, 1)
	if status, _ := post(t, srv.URL+"/in/"+id, pack, `[{"bn":"urn:body:a:","n":"speech","vs":"Hello."}]`); status != http.StatusAccepted {
		t.Fatal(status)
	}
	h.waitNoType(t, TypeSessionClosed, 700*time.Millisecond)
	evs := h.closeAndWait(t, id)
	if len(evs) != 3 || evs[1].Data["text"] != "Hello." || len(h.stt.takeAsked()) != 0 {
		t.Errorf("events %+v, STT called %d times", evs, len(h.stt.wavLens))
	}
}
