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
	const at = `{"bt": 1798711200.12, "bn": "urn:body:a:", "n": "hands", `
	const held = `{"bn": "urn:thing:coffee-1:", "n": "held", "vs": "a cup of\n black coffee"}`
	for _, c := range []struct {
		pack string
		said []string
	}{
		{`[` + at + `"vb": false}]`, []string{"current-state: "}},
		{`[` + at + `"v": 0}]`, []string{"current-state: Your hands are empty now."}},
		{`[` + at + `"v": 2}, ` + held + `, {"bn": "urn:thing:rock:", "n": "held"}]`,
			[]string{"current-state: In your hands now: coffee-1 (a cup of black coffee); rock."}},
		{`[` + at + `"v": 1}, {"bn": "urn:thing:phone-1:", "n": "held", "vs": "a black phone"}, {"n": "put", "vs": "a black phone", "by": "b"},
			{"bn": "urn:thing:coffee-1:", "n": "taken", "vs": "a cup of black coffee"}, {"bn": "urn:thing:rock:", "n": "put"}]`,
			[]string{"current-state: In your hands now: phone-1 (a black phone).",
				"recognition-complete: b put phone-1 (a black phone) in your hand.",
				"recognition-complete: coffee-1 (a cup of black coffee) is gone from your hand.",
				"recognition-complete: rock is in your hand now."}},
		{`[{"bt": 1798711200.12, "bn": "urn:dev:narrator:", "n": "description", "vs": "Your left arm has gone to sleep."}]`,
			[]string{"recognition-complete: Your left arm has gone to sleep."}},
	} {
		code, raw := post(t, in, c.pack)
		pub.mu.Lock()
		first := pub.got[0]
		pub.mu.Unlock()
		if code != http.StatusAccepted || first.Subject != out["session_id"] || first.Traceparent != "00-trace" ||
			first.Data["started_at"] != "2026-12-31T10:00:00.120Z" || first.Data["session_id"] != out["session_id"] {
			t.Fatalf("%s: %d %s, %+v", c.pack, code, raw, first)
		}
		if got := pub.said(); !reflect.DeepEqual(got, c.said) {
			t.Fatalf("%s:\n got %q\nwant %q", c.pack, got, c.said)
		}
	}

	// What it is doing stands beside the hands; the side a pack does not tell is
	// as it was told last, and what was felt moves neither.
	for _, c := range []struct{ pack, said string }{
		{`[` + at + `"v": 0}, {"bn": "urn:body:a:", "n": "state", "vs": " asleep, her head\n on the desk. "}]`,
			"current-state: Others see you now: asleep, her head on the desk. Your hands are empty now."},
		{`[` + at + `"v": 1}, {"bn": "urn:thing:rock:", "n": "held"}]`,
			"current-state: Others see you now: asleep, her head on the desk. In your hands now: rock."},
		{`[{"bn": "urn:dev:narrator:", "n": "description", "vs": "Cold."}]`, "recognition-complete: Cold."},
		{`[{"bn": "urn:body:a:", "n": "state", "vs": "writing"}]`, "current-state: Others see you now: writing. In your hands now: rock."},
		{`[` + at + `"vb": false}]`, "current-state: Others see you now: writing."},
		{`[{"bn": "urn:body:a:", "n": "state", "vs": ""}]`, "current-state: "},
	} {
		if code, raw := post(t, in, c.pack); code != http.StatusAccepted {
			t.Fatalf("%s: %d %s", c.pack, code, raw)
		}
		if got := pub.said(); !reflect.DeepEqual(got, []string{c.said}) {
			t.Fatalf("%s:\n got %q\nwant %q", c.pack, got, c.said)
		}
	}

	// Of what was done: the thing is its source, words that came as words keep theirs.
	if code, _ := post(t, in, `[{"bn": "urn:thing:cup:", "n": "put", "t": -2}, {"bn": "urn:dev:narrator:", "n": "description", "vs": "Cold."}]`); code != http.StatusAccepted {
		t.Fatal(code)
	}
	pub.mu.Lock()
	defer pub.mu.Unlock()
	cup, cold := pub.got[0].Data, pub.got[1].Data
	if cup["source"] != "urn:thing:cup:" || cup["input_type"] != "hands" || cold["source"] != "urn:dev:narrator:" || cold["input_type"] != "description" {
		t.Fatalf("%v, %v", cup, cold)
	}
	from, err := time.Parse(time.RFC3339, cup["started_at"].(string))
	if ago := time.Since(from); err != nil || ago < 1900*time.Millisecond || ago > 10*time.Second {
		t.Fatalf("two seconds before it came, told as %s ago (%v)", ago, err)
	}
}

func TestWhatIsNotTaken(t *testing.T) {
	_, pub, cs := rig(t)
	out, _ := call(t, cs, "open", map[string]any{"idle_timeout_ms": 0})
	in := out["proprioception_in"].(string)
	for _, bad := range []string{`[]`, `{}`, `nonsense`, `[{"n": "feet", "v": 2}]`, `[{"n": "hands"}]`, `[{"n": "hands", "vb": true}]`,
		`[{"n": "hands", "v": 1}]`, `[{"bn": "urn:thing:cup:", "n": "held"}]`, `[{"n": "hands", "v": 0}, {"n": "hands", "v": 0}]`,
		`[{"n": "hands", "v": 1}, {"n": "held"}]`, `[{"n": "put"}]`, `[{"bn": "urn:dev:x:", "n": "description"}]`,
		`[{"bn": "urn:dev:x:", "n": "description", "vs": "You sit.", "is_state": true}]`, `[{"n": "hands", "v": 0, "new_": 1}]`,
		`[{"n": "state"}]`, `[{"n": "state", "vs": "a"}, {"n": "state", "vs": "b"}]`} {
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
	if code, _ := post(t, in, `[{"n": "hands", "v": 0}]`); code != http.StatusServiceUnavailable {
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
	if _, refusal := call(t, cs, "open", nil); !strings.HasPrefix(refusal, "capacity") {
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
	if _, refusal := call(t, cs, "close", id); refusal != "" {
		t.Fatalf("closed again: %q", refusal)
	}
	if _, refusal := call(t, cs, "close", map[string]any{"session_id": "x"}); !strings.HasPrefix(refusal, "unknown_session") {
		t.Fatalf("never opened: %q", refusal)
	}
	if code, _ := post(t, out["proprioception_in"].(string), `[{"n": "hands", "v": 0}]`); code != http.StatusGone {
		t.Fatalf("told after its end: %d", code)
	}
	if got := pub.said(); !reflect.DeepEqual(got, []string{"session-closed: idle", "session-closed: closed"}) {
		t.Fatalf("%q", got)
	}
}
