package body

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeThing is a third party's MCP server, as any ready-made one is: tools,
// and resources a client may subscribe to. It knows nothing of bodies or
// organs. down makes it answer nothing (503), as a thing out of reach does.
type fakeThing struct {
	srv  *mcp.Server
	http *httptest.Server
	down atomic.Bool

	mu      sync.Mutex
	auth    []string // the Authorization header of each request
	screen  string
	dialled []string
}

func newFakeThing(t *testing.T) *fakeThing {
	f := &fakeThing{screen: "no calls"}
	f.srv = mcp.NewServer(&mcp.Implementation{Name: "phone", Version: "0"}, &mcp.ServerOptions{
		SubscribeHandler:   func(context.Context, *mcp.SubscribeRequest) error { return nil },
		UnsubscribeHandler: func(context.Context, *mcp.UnsubscribeRequest) error { return nil },
	})
	type dialIn struct {
		Number string `json:"number"`
	}
	type dialOut struct {
		Calling string `json:"calling"`
	}
	mcp.AddTool(f.srv, &mcp.Tool{Name: "dial", Description: "Call a number."},
		func(_ context.Context, _ *mcp.CallToolRequest, in dialIn) (*mcp.CallToolResult, dialOut, error) {
			f.mu.Lock()
			f.dialled = append(f.dialled, in.Number)
			f.mu.Unlock()
			if in.Number == "" {
				return nil, dialOut{}, errorString("no_number: dial what?")
			}
			return nil, dialOut{Calling: in.Number}, nil
		})
	// A name too long to call once the thing's prefix is put before it.
	mcp.AddTool(f.srv, &mcp.Tool{Name: strings.Repeat("x", 60)},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, struct{}, error) {
			return nil, struct{}{}, nil
		})
	f.srv.AddResource(&mcp.Resource{URI: "screen://main", Name: "screen", MIMEType: "text/plain"},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "screen://main", MIMEType: "text/plain", Text: f.screen}}}, nil
		})
	var pic bytes.Buffer
	_ = png.Encode(&pic, image.NewGray(image.Rect(0, 0, 4, 4)))
	f.srv.AddResource(&mcp.Resource{URI: "camera://last", Name: "camera", MIMEType: "image/png"},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "camera://last", MIMEType: "image/png", Blob: pic.Bytes()}}}, nil
		})
	f.srv.AddResource(&mcp.Resource{URI: "mic://last", Name: "mic", MIMEType: "audio/wav"},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "mic://last", MIMEType: "audio/wav", Blob: []byte("RIFF")}}}, nil
		})
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return f.srv }, nil)
	f.http = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		f.mu.Lock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(f.http.Close)
	return f
}

type errorString string

func (e errorString) Error() string { return string(e) }

func (f *fakeThing) show(screen string) {
	f.mu.Lock()
	f.screen = screen
	f.mu.Unlock()
	_ = f.srv.ResourceUpdated(context.Background(), &mcp.ResourceUpdatedNotificationParams{URI: "screen://main"})
}

func (f *fakeThing) seenAuth() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.auth...)
}

func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tool := range res.Tools {
		out = append(out, tool.Name)
	}
	return out
}

func has(all []string, s string) bool {
	for _, x := range all {
		if x == s {
			return true
		}
	}
	return false
}

func heldOf(t *testing.T, base string) []Held {
	t.Helper()
	_, raw := do(t, http.MethodGet, base+"/bodies/a", nil)
	var s Self
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	return s.Held
}

// UNIT-148: a thing put in the body's hands by whoever plays space. Its
// tools are on the body's /mcp under its prefix; a call is the body's act,
// recorded with the thing; what it shows comes to the eye, the thing named
// as the source; let go, its tools are gone.
func TestHandsCarryAThing(t *testing.T) {
	rdb := testRedis(t)
	sight := &fakeSense{kind: "sight"}
	ss := sight.server()
	defer ss.Close()
	a := startBody(t, rdb, Config{Name: "a", SightURL: ss.URL})
	eventually(t, "the eye", func() bool { return senseOn(a.body, "eye") })
	phone := newFakeThing(t)
	head := client(t, a.srv.URL)

	hold := map[string]any{"mcp": phone.http.URL, "headers": map[string]string{"Authorization": "Bearer s3cret"}}
	for _, bad := range []struct {
		thing string
		body  any
	}{
		{"Phone", hold}, {"p", hold}, {"9lives", hold},
		{"phone", map[string]any{"mcp": "ftp://x"}},
		{"phone", map[string]any{"mcp": phone.http.URL, "nose": true}},
	} {
		if code, raw := do(t, http.MethodPut, a.srv.URL+"/bodies/a/held/"+bad.thing, bad.body); code != http.StatusBadRequest {
			t.Fatalf("PUT held/%s %v: %d %s", bad.thing, bad.body, code, raw)
		}
	}
	code, raw := do(t, http.MethodPut, a.srv.URL+"/bodies/a/held/phone", hold)
	if code != http.StatusCreated || strings.Contains(string(raw), "s3cret") {
		t.Fatalf("PUT held/phone: %d %s", code, raw)
	}
	eventually(t, "the phone's tools on the body", func() bool { return has(toolNames(t, head), "phone__dial") })
	if code, _ := do(t, http.MethodPut, a.srv.URL+"/bodies/a/held/phone", hold); code != http.StatusOK {
		t.Fatalf("the same hold again: %d", code)
	}
	h := heldOf(t, a.srv.URL)
	if len(h) != 1 || h[0].ID != "phone" || !h[0].Answers || !equal(h[0].Tools, []string{"phone__dial"}) ||
		h[0].Counts["tools_left_out"] != 1 || h[0].Counts["connects"] != 1 {
		t.Fatalf("GET /bodies/a held: %+v", h)
	}
	if _, raw := do(t, http.MethodGet, a.srv.URL+"/health", nil); strings.Contains(string(raw), "s3cret") {
		t.Fatal("the thing's headers told in /health")
	}
	if auth := phone.seenAuth(); len(auth) == 0 || auth[0] != "Bearer s3cret" {
		t.Fatalf("the thing was reached without its headers: %v", auth)
	}

	if out := call(t, head, "phone__dial", map[string]any{"number": "112"}); out["calling"] != "112" {
		t.Fatalf("phone__dial: %v", out)
	}
	res, err := head.CallTool(context.Background(), &mcp.CallToolParams{Name: "phone__dial", Arguments: map[string]any{"number": ""}})
	if err != nil || !res.IsError || !strings.HasPrefix(text(res), "no_number") {
		t.Fatalf("the thing's own error: %v %v", res, err)
	}
	var calls []map[string]any
	for _, e := range entries(t, rdb, "body_a_events") {
		var d map[string]any
		_ = json.Unmarshal([]byte(e["data"].(string)), &d)
		if e["ce_type"] == actComplete && d["thing"] == "phone" {
			calls = append(calls, d)
		}
	}
	if len(calls) != 2 || calls[0]["tool"] != "dial" || calls[0]["args"].(map[string]any)["number"] != "112" ||
		calls[0]["result"].(map[string]any)["calling"] != "112" || calls[0]["is_error"] != false ||
		calls[1]["is_error"] != true || !strings.HasPrefix(calls[1]["error"].(string), "no_number") {
		t.Fatalf("the calls as acts: %v", calls)
	}

	// What it shows comes to the eye, named for the thing.
	phone.show("incoming call: Bob")
	eventually(t, "the screen at the eye", func() bool { return len(sight.posted()) == 1 })
	got := sight.posted()[0]
	if !strings.Contains(got, `"bn":"urn:thing:phone:"`) || !strings.Contains(got, `"n":"description"`) ||
		!strings.Contains(got, `"is_state":true`) || !strings.Contains(got, `"vs":"incoming call: Bob"`) || !strings.HasPrefix(got, "/in/sg-1 application/senml+json ") {
		t.Fatalf("sight_in got %s", got)
	}
	_ = phone.srv.ResourceUpdated(context.Background(), &mcp.ResourceUpdatedNotificationParams{URI: "camera://last"})
	eventually(t, "the camera at the eye", func() bool { return len(sight.posted()) == 2 })
	var pack []map[string]any
	_ = json.Unmarshal([]byte(strings.SplitN(sight.posted()[1], " ", 3)[2]), &pack)
	vd, _ := pack[0]["vd"].(string)
	if pic, err := base64.RawURLEncoding.DecodeString(vd); err != nil || pack[0]["n"] != "frame" || !bytes.HasPrefix(pic, []byte("\x89PNG")) {
		t.Fatalf("a frame: %v %v", pack, err)
	}
	// Audio: no organ takes it (hearing takes words only); dropped, counted.
	_ = phone.srv.ResourceUpdated(context.Background(), &mcp.ResourceUpdatedNotificationParams{URI: "mic://last"})
	eventually(t, "the sound dropped", func() bool { return heldOf(t, a.srv.URL)[0].Counts["dropped"] == 1 })
	// A closed eye takes nothing: dropped, counted.
	do(t, http.MethodPut, a.srv.URL+"/bodies/a/eye", map[string]any{"open": false})
	phone.show("missed call: Bob")
	eventually(t, "the screen dropped at a closed eye", func() bool { return heldOf(t, a.srv.URL)[0].Counts["dropped"] == 2 })
	if len(sight.posted()) != 2 {
		t.Fatalf("a closed eye passed it on: %v", sight.posted())
	}

	if code, _ := do(t, http.MethodDelete, a.srv.URL+"/bodies/a/held/phone", nil); code != http.StatusNoContent {
		t.Fatalf("DELETE held/phone: %d", code)
	}
	if names := toolNames(t, head); has(names, "phone__dial") {
		t.Fatalf("let go, its tools stay: %v", names)
	}
	if code, _ := do(t, http.MethodDelete, a.srv.URL+"/bodies/a/held/phone", nil); code != http.StatusNotFound {
		t.Fatalf("DELETE held/phone again: %d", code)
	}
	if len(heldOf(t, a.srv.URL)) != 0 {
		t.Fatal("still held")
	}
}

// A thing that stops answering: its tools gone until it answers again,
// counted; then they are back.
func TestAThingGoneSilent(t *testing.T) {
	rdb := testRedis(t)
	a := startBody(t, rdb, Config{Name: "a"})
	phone := newFakeThing(t)
	head := client(t, a.srv.URL)
	if code, raw := do(t, http.MethodPut, a.srv.URL+"/bodies/a/held/phone", map[string]any{"mcp": phone.http.URL}); code != http.StatusCreated {
		t.Fatalf("PUT: %d %s", code, raw)
	}
	eventually(t, "its tools", func() bool { return has(toolNames(t, head), "phone__dial") })
	phone.down.Store(true)
	eventually(t, "its tools gone", func() bool { return !has(toolNames(t, head), "phone__dial") })
	h := heldOf(t, a.srv.URL)
	if len(h) != 1 || h[0].Answers || h[0].Counts["lost"] != 1 {
		t.Fatalf("held while silent: %+v", h)
	}
	phone.down.Store(false)
	eventually(t, "its tools back", func() bool { return has(toolNames(t, head), "phone__dial") })
	if out := call(t, head, "phone__dial", map[string]any{"number": "1"}); out["calling"] != "1" {
		t.Fatalf("after it came back: %v", out)
	}
	if c := heldOf(t, a.srv.URL)[0].Counts["connects"]; c != 2 {
		t.Fatalf("connects: %d", c)
	}
	// A thing that never answered is held all the same, with no tools.
	if code, _ := do(t, http.MethodPut, a.srv.URL+"/bodies/a/held/lamp", map[string]any{"mcp": "http://127.0.0.1:1/mcp"}); code != http.StatusCreated {
		t.Fatalf("PUT lamp: %d", code)
	}
	for _, x := range heldOf(t, a.srv.URL) {
		if x.ID == "lamp" && (x.Answers || len(x.Tools) != 0) {
			t.Fatalf("lamp: %+v", x)
		}
	}
}

// pick_up, drop and give are acts answered at once: the body records them
// and does not know what is around it or what it holds.
func TestPickUpDropGive(t *testing.T) {
	rdb := testRedis(t)
	a := startBody(t, rdb, Config{Name: "a"})
	head := client(t, a.srv.URL)
	if out := call(t, head, "pick_up", map[string]any{"thing": "phone"}); out["thing"] != "phone" {
		t.Fatalf("pick_up: %v", out)
	}
	if out := call(t, head, "drop", map[string]any{"thing": "phone"}); out["thing"] != "phone" {
		t.Fatalf("drop: %v", out)
	}
	if out := call(t, head, "give", map[string]any{"thing": "phone", "to": "b"}); out["thing"] != "phone" || out["to"] != "b" {
		t.Fatalf("give: %v", out)
	}
	for _, bad := range []struct {
		tool string
		args map[string]any
	}{{"pick_up", map[string]any{"thing": "Phone!"}}, {"give", map[string]any{"thing": "phone", "to": "B B"}}} {
		res, err := head.CallTool(context.Background(), &mcp.CallToolParams{Name: bad.tool, Arguments: bad.args})
		if err != nil || !res.IsError || !strings.HasPrefix(text(res), "bad_argument") {
			t.Fatalf("%s %v: %v %v", bad.tool, bad.args, res, err)
		}
	}
	var got []string
	for _, e := range entries(t, rdb, "body_a_events") {
		var d struct {
			Tool string         `json:"tool"`
			Args map[string]any `json:"args"`
		}
		_ = json.Unmarshal([]byte(e["data"].(string)), &d)
		if e["ce_type"] == actComplete {
			got = append(got, d.Tool+":"+d.Args["thing"].(string))
		}
	}
	if !equal(got, []string{"pick_up:phone", "drop:phone", "give:phone"}) {
		t.Fatalf("acts: %v", got)
	}
}

// UNIT-284: go is an act answered at once: the body records it, and does not
// know what exits are around it or where they lead.
func TestGo(t *testing.T) {
	rdb := testRedis(t)
	a := startBody(t, rdb, Config{Name: "a"})
	head := client(t, a.srv.URL)
	if out := call(t, head, "go", map[string]any{"exit": "door"}); out["exit"] != "door" || len(out) != 1 {
		t.Fatalf("go: %v", out)
	}
	res, err := head.CallTool(context.Background(), &mcp.CallToolParams{Name: "go", Arguments: map[string]any{"exit": "The Door"}})
	if err != nil || !res.IsError || !strings.HasPrefix(text(res), "bad_argument: exit:") {
		t.Fatalf("no exit's name: %v %v", res, err)
	}
	var got []string
	for _, e := range entries(t, rdb, "body_a_events") {
		if e["ce_type"] == actComplete {
			got = append(got, e["data"].(string))
		}
	}
	var d struct {
		Tool    string            `json:"tool"`
		Args    map[string]string `json:"args"`
		IsError bool              `json:"is_error"`
	}
	if len(got) != 1 || json.Unmarshal([]byte(got[0]), &d) != nil || d.Tool != "go" || d.Args["exit"] != "door" || d.IsError {
		t.Fatalf("its act: %v", got)
	}
}
