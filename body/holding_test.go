package body

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func readHands(t *testing.T, head *mcp.ClientSession) string {
	t.Helper()
	res, err := head.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: HandsURI})
	if err != nil || len(res.Contents) != 1 {
		t.Fatalf("read %s: %v %v", HandsURI, res, err)
	}
	return res.Contents[0].Text
}

// UNIT-274: what the hands hold is told whole by whoever plays space, a cup
// with no MCP too; the head reads it and look_around answers it; a change is
// told on the stream once. A body nobody told says nothing of its hands.
func TestHandsAreTold(t *testing.T) {
	rdb := testRedis(t)
	sight := &fakeSense{kind: "sight"}
	ss := sight.server()
	defer ss.Close()
	a := startBody(t, rdb, Config{Name: "a", SightURL: ss.URL})
	head := client(t, a.srv.URL)
	at := a.srv.URL + "/bodies/a/hands"

	if got := readHands(t, head); got != "null" {
		t.Fatalf("nobody told: %s", got)
	}
	if out := call(t, head, "look_around", nil); out["asked"] == nil || len(out) != 1 {
		t.Fatalf("nobody told, look_around is as before: %v", out)
	}
	if _, raw := do(t, http.MethodGet, a.srv.URL+"/bodies/a", nil); strings.Contains(string(raw), `"hands"`) {
		t.Fatalf("nobody told: %s", raw)
	}
	if code, _ := do(t, http.MethodDelete, at, nil); code != http.StatusNotFound {
		t.Fatalf("DELETE of what nobody told: %d", code)
	}
	for _, bad := range []string{`{}`, `{"things":null}`, `{"things":[{"id":"The Cup"}]}`, `{"things":[{"id":"cup"},{"id":"cup"}]}`, `{"things":[],"nose":1}`} {
		if code, raw := do(t, http.MethodPut, at, bad); code != http.StatusBadRequest {
			t.Fatalf("PUT %s: %d %s", bad, code, raw)
		}
	}
	if code, _ := do(t, http.MethodPut, a.srv.URL+"/bodies/nobody/hands", `{"things":[]}`); code != http.StatusNotFound {
		t.Fatalf("no such body: %d", code)
	}

	both := `{"things":[{"id":"phone-1","description":"a black phone"},{"id":"coffee-1","description":" a cup of coffee "}]}`
	want := `"things":[{"id":"coffee-1","description":"a cup of coffee"},{"id":"phone-1","description":"a black phone"}]`
	var since string
	for range 2 { // the same again is no change
		code, raw := do(t, http.MethodPut, at, both)
		if code != http.StatusOK || !strings.Contains(string(raw), want) || since != "" && string(raw) != since {
			t.Fatalf("PUT: %d %s, before %s", code, raw, since)
		}
		since = string(raw)
	}
	if got := readHands(t, head); !strings.Contains(got, want) {
		t.Fatalf("the head reads: %s", got)
	}
	out := call(t, head, "look_around", nil)
	var seen []InHand
	raw, _ := json.Marshal(out["hands"])
	if json.Unmarshal(raw, &seen) != nil || len(seen) != 2 || seen[0] != (InHand{"coffee-1", "a cup of coffee"}) || seen[1].ID != "phone-1" {
		t.Fatalf("look_around: %s", raw)
	}
	if held := heldOf(t, a.srv.URL); len(held) != 0 {
		t.Fatalf("told, not mounted: %v", held)
	}
	do(t, http.MethodPut, at, `{"things":[]}`)
	if out := call(t, head, "look_around", nil); out["hands"] == nil || len(out["hands"].([]any)) != 0 {
		t.Fatalf("empty hands are told as such: %v", out)
	}
	if code, _ := do(t, http.MethodDelete, at, nil); code != http.StatusNoContent || readHands(t, head) != "null" {
		t.Fatalf("DELETE: %d", code)
	}

	var told []string
	for _, e := range entries(t, rdb, "body_a_events") {
		if e["ce_type"] == handsChanged {
			var d struct{ Hands *Hands }
			if e["ce_source"] != "/bodies/a" || json.Unmarshal([]byte(e["data"].(string)), &d) != nil {
				t.Fatalf("event: %v", e)
			}
			line := "nobody tells"
			if d.Hands != nil {
				line = "holds"
				for _, th := range d.Hands.Things {
					line += " " + th.ID
				}
			}
			told = append(told, line)
		}
	}
	if !equal(told, []string{"holds coffee-1 phone-1", "holds", "nobody tells"}) {
		t.Fatalf("told on the stream: %q", told)
	}
}
