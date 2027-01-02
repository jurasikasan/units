package body

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// UNIT-223: a body says which of its senses' sessions is behind each organ —
// in body.sense-attached and body.sense-detached, and in GET …/organs and
// GET /body — so whoever made it learns its hearing session's id before any
// audio, and the new one when the sense is opened again.
func TestTheBodySaysItsSessions(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing"}
	hs := hearing.server()
	defer hs.Close()
	sight := &fakeSense{kind: "sight"}
	ss := sight.server()
	defer ss.Close()
	a := startBody(t, rdb, Config{Name: "a", HearingURL: hs.URL, SightURL: ss.URL})
	eventually(t, "an ear and an eye", func() bool { return senseOn(a.body, "ear") && senseOn(a.body, "eye") })

	life := func() []map[string]any {
		var out []map[string]any
		for _, e := range allEntries(t, rdb, "body_a_events") {
			typ := fmt.Sprint(e["ce_type"])
			if typ != senseAttached && typ != senseDetached {
				continue
			}
			var d map[string]any
			_ = json.Unmarshal([]byte(e["data"].(string)), &d)
			d["type"] = typ
			out = append(out, d)
		}
		return out
	}
	eventually(t, "two attached", func() bool { return len(life()) == 2 })
	got := map[string]any{}
	for _, d := range life() {
		got[fmt.Sprint(d["organ"])] = d["session_id"]
	}
	if got["ear"] != "hs-1" || got["eye"] != "sg-1" {
		t.Fatalf("sense-attached: %v", life())
	}
	eye := got["eye"]

	organs := func() map[string]OrganView {
		code, raw := do(t, http.MethodGet, a.srv.URL+"/bodies/a/organs", nil)
		var v map[string]OrganView
		if code != http.StatusOK || json.Unmarshal(raw, &v) != nil {
			t.Fatalf("organs: %d %s", code, raw)
		}
		return v
	}
	if o := organs(); o["ear"].Session != "hs-1" || o["eye"].Session != eye {
		t.Fatalf("organs: %+v", o)
	}
	if s := a.body.Self(); s.Ears[0].Session != "hs-1" || s.Eyes[0].Session != eye {
		t.Fatalf("self: %+v", s)
	}

	// The hearing session fails: detached says which, attached the new one.
	publish(t, rdb, HearingStream, "/senses/hearing", "speechrecog.session-closed", "hs-1",
		map[string]any{"session_id": "hs-1", "reason": "failed"})
	eventually(t, "hearing again", func() bool { return len(life()) == 4 })
	l := life()
	if l[2]["type"] != senseDetached || l[2]["organ"] != "ear" || l[2]["session_id"] != "hs-1" ||
		l[3]["type"] != senseAttached || l[3]["organ"] != "ear" || l[3]["session_id"] == "hs-1" || l[3]["session_id"] == "" {
		t.Fatalf("reopened: %v", l[2:])
	}
	if o := organs(); o["ear"].Session != l[3]["session_id"] {
		t.Fatalf("organs after reopen: %+v, want %v", o["ear"], l[3]["session_id"])
	}
}
