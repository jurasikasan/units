package proprioception

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jurasikasan/units/shared/events"
)

type pubs struct {
	mu   sync.Mutex
	got  []events.Event
	fail bool
}

func (p *pubs) Publish(_ context.Context, e events.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fail {
		return errors.New("no stream")
	}
	p.got = append(p.got, e)
	return nil
}

// said is what was published since the last call: "type: text".
func (p *pubs) said() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, e := range p.got {
		text, _ := e.Data["text"].(string)
		if r, ok := e.Data["reason"].(string); ok {
			text = r
		}
		out = append(out, strings.TrimPrefix(e.Type, "propriorecog.")+": "+text)
	}
	p.got = nil
	return out
}

func rig(t *testing.T) (*Service, *pubs, *mcp.ClientSession) {
	t.Helper()
	pub := &pubs{}
	svc := &Service{Pub: pub, MaxSessions: 2, IdleTimeout: time.Minute}
	mux := http.NewServeMux()
	mux.Handle("POST /in/{session_id}", svc.InputHandler())
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	svc.InURL = srv.URL + "/"
	here, there := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := NewMCPServer(svc, "test").Connect(ctx, there, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "body"}, nil).Connect(ctx, here, nil)
	if err != nil {
		t.Fatal(err)
	}
	return svc, pub, cs
}

func call(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) (map[string]any, string) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args,
		Meta: mcp.Meta{"traceparent": "00-trace"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		return nil, res.Content[0].(*mcp.TextContent).Text
	}
	out, _ := res.StructuredContent.(map[string]any)
	return out, ""
}

func post(t *testing.T, url, body string) (int, string) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestHowTheBodyIsInWords(t *testing.T) {
	_, pub, cs := rig(t)
	out, refusal := call(t, cs, "open", nil)
	if refusal != "" {
		t.Fatal(refusal)
	}
	in := out["proprioception_in"].(string)
	const at = `"at": "2026-12-31T10:00:00.120Z"`
	const cup, phone = `{"id": "coffee-1", "description": "a cup of\n black coffee"}`, `{"id": "phone-1", "description": "a black phone"}`
	for _, c := range []struct {
		pack string
		said []string
	}{
		{`{` + at + `}`, []string{"current-state: "}},
		{`{` + at + `, "hands": null}`, []string{"current-state: "}},
		{`{` + at + `, "hands": []}`, []string{"current-state: Your hands are empty now."}},
		{`{` + at + `, "hands": [` + cup + `, {"id": "rock"}]}`,
			[]string{"current-state: In your hands now: coffee-1 (a cup of black coffee); rock."}},
		{`{` + at + `, "hands": [` + phone + `], "changed": [{` + at + `, "what": "put", "thing": ` + phone + `, "by": "b"}, {` + at + `, "what": "taken", "thing": ` + cup + `}, {` + at + `, "what": "put", "thing": {"id": "rock"}}]}`,
			[]string{"current-state: In your hands now: phone-1 (a black phone).",
				"recognition-complete: b put phone-1 (a black phone) in your hand.",
				"recognition-complete: coffee-1 (a cup of black coffee) is gone from your hand.",
				"recognition-complete: rock is in your hand now."}},
	} {
		code, raw := post(t, in, c.pack)
		pub.mu.Lock()
		first := pub.got[0]
		pub.mu.Unlock()
		if code != http.StatusAccepted || first.Subject != out["session_id"] || first.Traceparent != "00-trace" ||
			first.Data["started_at"] != "2026-12-31T10:00:00.120Z" || first.Data["is_state"] != true {
			t.Fatalf("%s: %d %s, %+v", c.pack, code, raw, first)
		}
		if got := pub.said(); !reflect.DeepEqual(got, c.said) {
			t.Fatalf("%s:\n got %q\nwant %q", c.pack, got, c.said)
		}
	}
}

func TestWhatIsNotTaken(t *testing.T) {
	_, pub, cs := rig(t)
	out, _ := call(t, cs, "open", map[string]any{"idle_timeout_ms": 0})
	in := out["proprioception_in"].(string)
	const at = `"at": "2026-12-31T10:00:00Z"`
	for _, bad := range []string{`[]`, `{}`, `nonsense`, `{` + at + `} {}`, `{` + at + `, "feet": []}`, `{` + at + `, "hands": [{}]}`,
		`{` + at + `, "changed": [{` + at + `, "what": "lost", "thing": {"id": "x"}}]}`,
		`{` + at + `, "changed": [{` + at + `, "what": "put", "thing": {}}]}`,
		`{` + at + `, "changed": [{"what": "put", "thing": {"id": "x"}}]}`} {
		if code, raw := post(t, in, bad); code != http.StatusBadRequest || !strings.Contains(raw, "bad_input") {
			t.Fatalf("%s: %d %s", bad, code, raw)
		}
	}
	if code, raw := post(t, in+"x", `[]`); code != http.StatusNotFound || !strings.Contains(raw, "unknown_session") {
		t.Fatalf("no such session: %d %s", code, raw)
	}
	pub.mu.Lock()
	pub.fail = true
	pub.mu.Unlock()
	if code, _ := post(t, in, `{`+at+`}`); code != http.StatusServiceUnavailable {
		t.Fatalf("the stream down: %d", code)
	}
	if got := pub.said(); got != nil {
		t.Fatalf("said of none of these: %q", got)
	}
}

func TestSessions(t *testing.T) {
	svc, pub, cs := rig(t)
	out, _ := call(t, cs, "open", nil)
	if _, refusal := call(t, cs, "open", map[string]any{"idle_timeout_ms": -1}); !strings.HasPrefix(refusal, "bad_argument") {
		t.Fatalf("idle -1: %q", refusal)
	}
	if _, refusal := call(t, cs, "open", map[string]any{"idle_timeout_ms": 50}); refusal != "" {
		t.Fatal(refusal)
	}
	if _, refusal := call(t, cs, "open", nil); !strings.HasPrefix(refusal, "at_capacity") {
		t.Fatalf("a third of two: %q", refusal)
	}
	for deadline := time.Now().Add(5 * time.Second); svc.Count() != 1; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("an idle session stays")
		}
	}
	id := map[string]any{"session_id": out["session_id"]}
	if _, refusal := call(t, cs, "close", id); refusal != "" {
		t.Fatal(refusal)
	}
	if _, refusal := call(t, cs, "close", id); !strings.HasPrefix(refusal, "unknown_session") {
		t.Fatalf("closed again: %q", refusal)
	}
	if got := pub.said(); !reflect.DeepEqual(got, []string{"session-closed: idle", "session-closed: closed"}) {
		t.Fatalf("%q", got)
	}
}
