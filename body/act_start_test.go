package body

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// UNIT-230: every call that runs tells its start on the body's stream
// (body.act-start) before its completion, paired by a body-made act_id, the
// same started_at in both; a held thing's calls too, the thing named; a call
// refused before it runs gets neither.
func TestAnActsStartIsTold(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	a := startBody(t, rdb, Config{Name: "a", SpaceURL: "http://space.test"})
	head := client(t, a.srv.URL)
	phone := newFakeThing(t)
	if code, raw := do(t, http.MethodPut, a.srv.URL+"/bodies/a/held/phone", map[string]any{"mcp": phone.http.URL}); code != http.StatusNoContent {
		t.Fatalf("PUT held/phone: %d %s", code, raw)
	}
	eventually(t, "the phone's tools", func() bool { return has(toolNames(t, head), "phone__dial") })

	call(t, head, "skip_turn", nil)
	// Refused before it runs: a bad thing, an unknown tool.
	if res, err := head.CallTool(context.Background(), &mcp.CallToolParams{Name: "pick_up", Arguments: map[string]any{"thing": "Bad Thing"}}); err != nil || !res.IsError {
		t.Fatalf("pick_up of a bad thing: %v %v", res, err)
	}
	if _, err := head.CallTool(context.Background(), &mcp.CallToolParams{Name: "fly"}); err == nil {
		t.Fatal("an unknown tool ran")
	}
	call(t, head, "phone__dial", map[string]any{"number": "112"})

	type act struct {
		typ  string
		data map[string]any
	}
	var got []act
	for _, e := range entries(t, rdb, "body_a_events") {
		typ, _ := e["ce_type"].(string)
		if typ != actStart && typ != actComplete {
			continue
		}
		var d map[string]any
		_ = json.Unmarshal([]byte(e["data"].(string)), &d)
		got = append(got, act{typ, d})
	}
	if len(got) != 4 {
		t.Fatalf("two acts, each a start and a completion: %v", got)
	}
	for i, want := range []struct{ tool, thing string }{{"skip_turn", ""}, {"dial", "phone"}} {
		start, done := got[2*i], got[2*i+1]
		if start.typ != actStart || done.typ != actComplete {
			t.Fatalf("%s: %s then %s", want.tool, start.typ, done.typ)
		}
		id, _ := start.data["act_id"].(string)
		if len(id) != 36 || done.data["act_id"] != id || start.data["started_at"] != done.data["started_at"] ||
			start.data["tool"] != want.tool || done.data["tool"] != want.tool {
			t.Fatalf("%s: start %v, completion %v", want.tool, start.data, done.data)
		}
		if thing, _ := start.data["thing"].(string); thing != want.thing || done.data["thing"] != start.data["thing"] {
			t.Fatalf("%s: thing %v / %v", want.tool, start.data["thing"], done.data["thing"])
		}
		if _, ok := start.data["result"]; ok {
			t.Fatalf("a start carries no result: %v", start.data)
		}
	}
	if got[0].data["act_id"] == got[2].data["act_id"] {
		t.Fatal("two acts, one act_id")
	}
	if args, _ := got[2].data["args"].(map[string]any); args["number"] != "112" {
		t.Fatalf("the thing's call's args: %v", got[2].data)
	}
}
