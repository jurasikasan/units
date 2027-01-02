package body

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestToolFilter(t *testing.T) {
	t.Parallel()
	for what, c := range map[string]struct {
		spec string
		has  []string
		not  []string
	}{
		"nothing said":      {`{}`, []string{"give", "phone__dial"}, nil},
		"deny":              {`{"deny": ["give"]}`, []string{"drop", "phone__dial"}, []string{"give"}},
		"allow":             {`{"allow": ["skip_turn", "phone__*"]}`, []string{"skip_turn", "phone__dial"}, []string{"give", "phone", "telephone__dial"}},
		"deny over allow":   {`{"allow": ["phone__*"], "deny": ["*__dial"]}`, []string{"phone__hang_up"}, []string{"phone__dial"}},
		"allow none":        {`{"allow": []}`, nil, []string{"skip_turn"}},
		"allow null is all": {`{"allow": null}`, []string{"skip_turn"}, nil},
	} {
		var f ToolFilter
		if err := json.Unmarshal([]byte(c.spec), &f); err != nil {
			t.Fatal(err)
		}
		if err := f.check(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		for _, n := range c.has {
			if !f.Has(n) {
				t.Errorf("%s: %s left out", what, n)
			}
		}
		for _, n := range c.not {
			if f.Has(n) {
				t.Errorf("%s: %s let through", what, n)
			}
		}
	}
	// An empty allow list is told as it was given: none, not all.
	if raw, _ := json.Marshal(ToolFilter{Allow: []string{}}); string(raw) != `{"allow":[]}` {
		t.Fatalf("told: %s", raw)
	}
}

func offered(t *testing.T, cs *mcp.ClientSession, want ...string) {
	t.Helper()
	got := toolNames(t, cs)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("offered %v, want %v", got, want)
	}
}

func unknown(t *testing.T, cs *mcp.ClientSession, name string, args any) {
	t.Helper()
	_, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Fatalf("%s: %v, want it refused as an unknown tool", name, err)
	}
}

// UNIT-255: a body made with a filter offers and does only what it leaves; a
// thing held later falls under it; changed on the living body, the same
// body, its sense session and its hold stay, and the next list is the new
// one. A refused call is no act.
func TestTheToolsABodyHas(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, Spec{Senses: []string{"hearing"},
		Tools: &ToolFilter{Deny: []string{"pick_up", "drop", "give", "go", "look_around", "set_state", "fall_asleep", "phone__dial"}}}, HostConfig{SpaceURL: "http://space.test"})
	base := r.srv.URL + "/bodies/a"
	offered(t, r.cs, "speak_aloud", "skip_turn")
	unknown(t, r.cs, "give", map[string]any{"thing": "phone", "to": "b"})

	phone := newFakeThing(t)
	if code, raw := do(t, http.MethodPut, base+"/held/phone", Given{MCP: phone.http.URL}); code != http.StatusNoContent {
		t.Fatalf("hold: %d %s", code, raw)
	}
	eventually(t, "the phone answers", func() bool { h := heldOf(t, r.srv.URL); return len(h) == 1 && h[0].Answers })
	offered(t, r.cs, "speak_aloud", "skip_turn")
	unknown(t, r.cs, "phone__dial", map[string]any{"number": "1"})
	if len(phone.dialled) != 0 || len(acts(t, r.rdb, "body_a_events")) != 0 {
		t.Fatal("a refused call was done or recorded")
	}

	opens := r.hearing.openCount()
	put := func(body string, want int) string {
		t.Helper()
		code, raw := do(t, http.MethodPut, base+"/tools", body)
		if code != want {
			t.Fatalf("PUT tools %s: %d %s", body, code, raw)
		}
		return strings.TrimSpace(string(raw))
	}
	if got := put(`{"allow": ["phone__*"]}`, http.StatusOK); got != `{"allow":["phone__*"]}` {
		t.Fatalf("answered %s", got)
	}
	offered(t, r.cs, "phone__dial")
	unknown(t, r.cs, "speak_aloud", map[string]any{"text": "hello"})
	if out := call(t, r.cs, "phone__dial", map[string]any{"number": "2"}); out["calling"] != "2" {
		t.Fatalf("dial: %v", out)
	}
	put(`{"allow": ["phone dial"]}`, http.StatusBadRequest)
	put(`{"alow": []}`, http.StatusBadRequest)
	if _, raw := do(t, http.MethodGet, base+"/tools", nil); strings.TrimSpace(string(raw)) != `{"allow":["phone__*"]}` {
		t.Fatalf("a refused change changed it: %s", raw)
	}
	put(`{}`, http.StatusOK)
	offered(t, r.cs, "speak_aloud", "look_around", "pick_up", "drop", "give", "go", "set_state", "fall_asleep", "skip_turn", "phone__dial")
	if r.hearing.openCount() != opens || len(r.hearing.closed()) != 0 || len(heldOf(t, r.srv.URL)) != 1 {
		t.Fatal("the filter's change touched the ear's session or the hands")
	}
	if code, _ := do(t, http.MethodPut, r.srv.URL+"/bodies/nobody/tools", `{}`); code != http.StatusNotFound {
		t.Fatalf("nobody's tools: %d", code)
	}
}

// A phrase begun is finished though speak_aloud is closed meanwhile; a new
// one is refused.
func TestAPhraseBegunOutlivesTheFilter(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, Spec{}, HostConfig{})
	more(t, r.cs, "p1", "Good")
	if err := r.b.SetTools(ToolFilter{Deny: []string{"speak_aloud"}}); err != nil {
		t.Fatal(err)
	}
	if out := last(t, r.cs, "p1", "bye."); out["spoken"] != "Goodbye." {
		t.Fatalf("the phrase: %v", out)
	}
	if _, err := piece(t, context.Background(), r.cs, "p2", "And", map[string]any{"more": true}); err == nil {
		t.Fatal("a new phrase was begun")
	}
}

func TestASpecsToolsRefused(t *testing.T) {
	t.Parallel()
	h := startHost(t, testRedis(t), "bodies", HostConfig{})
	srv := httptest.NewServer(h.host.Handler())
	t.Cleanup(srv.Close)
	for _, body := range []string{`{"tools": {"deny": ["pick up"]}}`, `{"tools": {"deny": [""]}}`, `{"tools": {"block": ["give"]}}`} {
		if code, raw := do(t, http.MethodPut, srv.URL+"/bodies/a", body); code != http.StatusBadRequest || !strings.Contains(string(raw), "bad_spec") {
			t.Fatalf("%s: %d %s", body, code, raw)
		}
	}
	const spec = `{"tools": {"allow": []}}`
	if code, raw := do(t, http.MethodPut, srv.URL+"/bodies/a", spec); code != http.StatusCreated || !strings.Contains(string(raw), `"tools":{"allow":[]}`) {
		t.Fatalf("made: %d %s", code, raw)
	}
	// The same spec again changes nothing, the filter set meanwhile included.
	if err := h.host.Body("a").SetTools(ToolFilter{}); err != nil {
		t.Fatal(err)
	}
	if code, _ := do(t, http.MethodPut, srv.URL+"/bodies/a", spec); code != http.StatusOK || h.host.Body("a").Tools().Allow != nil {
		t.Fatalf("the same spec: %d %v", code, h.host.Body("a").Tools())
	}
}
