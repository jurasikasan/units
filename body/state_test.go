package body

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// What the body is doing is set by its head and by whoever runs the host, the
// last one right; each change is one event, in order, the same again none; the
// body shows it, its own sense is told it beside the hands, and a go that went ends it.
func TestWhatTheBodyIsDoing(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	in := newFakeWithin(t, rdb)
	sp := newFakeSpace(t)
	sp.at = "" // what it holds nobody says
	a := startBody(t, rdb, Config{Name: "a", ProprioceptionURL: in.srv.URL, SpaceURL: sp.srv.URL})
	head := client(t, a.srv.URL)
	api := func(method string, body any, want int) string {
		t.Helper()
		code, raw := do(t, method, a.srv.URL+"/bodies/a/state", body)
		if code != want {
			t.Fatalf("%s %v: %d %s, want %d", method, body, code, raw, want)
		}
		return string(raw)
	}
	shown := func(want string) {
		t.Helper()
		got, now := "", ""
		if s := getSelf(t, a.srv.URL).State; s != nil {
			got = s.Text
		}
		if want != "" {
			now = "proprioception: doing: " + want + ";"
		}
		if felt := nowOf(t, head); got != want || felt != now {
			t.Fatalf("seen %q, felt %q, want %q", got, felt, want)
		}
	}
	eventually(t, "its sense told", func() bool { return len(in.told()) == 1 })
	shown("")
	api(http.MethodDelete, nil, 204) // none: nothing happens

	out := call(t, head, "set_state", map[string]any{"text": " writing at\n a desk. "})
	if s, _ := out["state"].(map[string]any); s["text"] != "writing at a desk" || s["since"] == "" {
		t.Fatalf("set_state: %v", out)
	}
	shown("writing at a desk")
	api(http.MethodPut, map[string]any{"text": "writing at a desk"}, 200) // the same again
	if raw := api(http.MethodPut, map[string]any{"text": "asleep, her head on the desk"}, 200); !strings.Contains(raw, `"text":"asleep, her head on the desk","since":"`) {
		t.Fatalf("PUT: %s", raw)
	}
	shown("asleep, her head on the desk")
	for _, bad := range []map[string]any{{}, {"text": " . "}, {"text": strings.Repeat("z", 201)}, {"text": "a", "until": "noon"}} {
		api(http.MethodPut, bad, 400)
	}
	if got := does(t, head, "set_state", map[string]any{"text": strings.Repeat("z", 201)}); !strings.HasPrefix(got, "bad_argument: text") {
		t.Fatalf("too long: %q", got)
	}
	shown("asleep, her head on the desk")
	sp.answers(func(string, string) (int, string) {
		return http.StatusConflict, `{"error": "There is no exit called door here."}`
	})
	if got := does(t, head, "go", map[string]any{"exit": "door"}); got != "There is no exit called door here." {
		t.Fatalf("go: %q", got)
	}
	shown("asleep, her head on the desk") // it went nowhere, and does what it did
	sp.answers(func(string, string) (int, string) { return http.StatusNoContent, "" })
	call(t, head, "go", map[string]any{"exit": "door"})
	shown("")
	call(t, head, "set_state", map[string]any{"text": "waiting"})
	if out := call(t, head, "set_state", map[string]any{"text": ""}); out["state"] != nil {
		t.Fatalf("cleared: %v", out)
	}
	call(t, head, "set_state", map[string]any{"text": "waiting"})
	api(http.MethodDelete, nil, 204)
	shown("")

	var got []string
	for _, e := range entries(t, rdb, "body_a_events") {
		var d struct {
			Tool       string
			State, Was *State
		}
		if err := json.Unmarshal([]byte(e["data"].(string)), &d); err != nil {
			t.Fatal(err)
		}
		words := func(s *State) string {
			if s == nil {
				return "-"
			}
			return s.Text
		}
		switch e["ce_type"] {
		case stateChanged:
			got = append(got, words(d.Was)+" > "+words(d.State))
		case actStart, actComplete:
			if d.Tool == "go" {
				got = append(got, e["ce_type"].(string))
			}
		}
	}
	want := "- > writing at a desk | writing at a desk > asleep, her head on the desk | " +
		"body.act-start | body.act-complete | body.act-start | asleep, her head on the desk > - | body.act-complete | " +
		"- > waiting | waiting > - | - > waiting | waiting > -"
	if s := strings.Join(got, " | "); s != want {
		t.Fatalf("the stream:\n%s\nwant\n%s", s, want)
	}
}
