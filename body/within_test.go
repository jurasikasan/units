package body

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jurasikasan/units/shared/events"
)

// fakeSpace is whoever plays space: it answers what a body asks of it.
type fakeSpace struct {
	mu     sync.Mutex
	asked  []string // "take coffee-1 by a", "give coffee-1 by a to b", "a goes from inn by door"
	at     string   // where whoever asks is
	answer func(how, thing string) (int, string)
	srv    *httptest.Server
}

func newFakeSpace(t *testing.T) *fakeSpace {
	f := &fakeSpace{at: "inn", answer: func(how, thing string) (int, string) {
		if how == "take" {
			return http.StatusOK, `{"id": "` + thing + `", "description": "a ` + thing + `"}`
		}
		return http.StatusNoContent, ""
	}}
	m := http.NewServeMux()
	m.HandleFunc("POST /things/{id}/{how}", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ By, To string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		how, id := r.PathValue("how"), r.PathValue("id")
		line := how + " " + id + " by " + in.By
		if in.To != "" {
			line += " to " + in.To
		}
		f.mu.Lock()
		f.asked = append(f.asked, line)
		answer := f.answer
		f.mu.Unlock()
		code, out := answer(how, id)
		w.WriteHeader(code)
		_, _ = io.WriteString(w, out)
	})
	m.HandleFunc("GET /occupants/{body}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"name": r.PathValue("body"), "location": f.at})
	})
	m.HandleFunc("POST /occupants/{body}/go", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ From, Exit string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		f.asked = append(f.asked, r.PathValue("body")+" goes from "+in.From+" by "+in.Exit)
		answer := f.answer
		f.mu.Unlock()
		code, out := answer("go", in.Exit)
		if code == http.StatusNoContent {
			code, out = http.StatusOK, `{"location": "street"}`
		}
		w.WriteHeader(code)
		_, _ = io.WriteString(w, out)
	})
	f.srv = httptest.NewServer(m)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeSpace) moves(to string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.at = to
}

func (f *fakeSpace) answers(a func(how, thing string) (int, string)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answer = a
}

func (f *fakeSpace) was() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.asked
	f.asked = nil
	return out
}

// fakeWithin is proprioception: it says what it is told, as a state, in the
// shortest words; slow, it says nothing until let.
type fakeWithin struct {
	rdb *redis.Client
	srv *httptest.Server
	in  *httptest.Server

	mu    sync.Mutex
	n     int
	gone  map[string]bool
	mute  bool
	packs []string // what it was told, in short
}

func newFakeWithin(t *testing.T, rdb *redis.Client) *fakeWithin {
	f := &fakeWithin{rdb: rdb, gone: map[string]bool{}}
	f.in = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/in/")
		raw, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.gone[id] {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error": "unknown_session"}`)
			return
		}
		var p []felt
		doing := ""
		if json.Unmarshal(raw, &p) == nil && len(p) > 0 && p[0].Name == "state" && p[0].BaseName == "urn:body:a:" {
			if doing = *p[0].VS; doing != "" {
				doing = "doing: " + doing + "; "
			}
			p = p[1:]
		}
		if len(p) == 0 || p[0].BaseName != "urn:body:a:" || p[0].Name != "hands" ||
			r.Header.Get("Content-Type") != "application/senml+json" {
			w.WriteHeader(http.StatusBadRequest) // the body's asking whether the session is there, too
			return
		}
		text, did, held := "", "", 0
		if p[0].V != nil {
			text = "holds:"
		}
		for _, rec := range p[1:] {
			id := strings.TrimSuffix(strings.TrimPrefix(rec.BaseName, "urn:thing:"), ":")
			if rec.Name == "held" {
				text += " " + id + " (" + *rec.VS + ")"
				held++
				continue
			}
			if rec.Name == "description" && rec.BaseName == "urn:body:a:" {
				did += "; told: " + *rec.VS
				continue
			}
			did += fmt.Sprintf("; %s %s by %q", rec.Name, id, rec.By)
		}
		if p[0].V != nil && *p[0].V != held || p[0].V == nil && (p[0].VB == nil || *p[0].VB) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		text = doing + text
		line := text + did
		f.packs = append(f.packs, line)
		w.WriteHeader(http.StatusAccepted)
		if f.mute {
			return
		}
		fields, _ := events.Fields("/senses/proprioception", events.Event{Type: "propriorecog.current-state", Subject: id,
			Data: map[string]any{"session_id": id, "text": text, "started_at": stamp(time.UnixMilli(int64(math.Round(p[0].BaseTime * 1000))))}})
		_ = rdb.XAdd(context.Background(), &redis.XAddArgs{Stream: ProprioceptionStream, Values: fields}).Err()
	}))
	t.Cleanup(f.in.Close)
	srv := mcp.NewServer(&mcp.Implementation{Name: "proprioception", Version: "0"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "open"}, func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, map[string]any, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.n++
		id := fmt.Sprintf("ps-%d", f.n)
		return nil, map[string]any{"session_id": id, "proprioception_in": f.in.URL + "/in/" + id}, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "close"}, func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, map[string]any, error) {
		return nil, map[string]any{"ok": true}, nil
	})
	f.srv = serve(srv)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeWithin) told() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.packs...)
}

func (f *fakeWithin) last() string {
	p := f.told()
	if len(p) == 0 {
		return ""
	}
	return p[len(p)-1]
}

func (f *fakeWithin) opened() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.n
}

// nowOf is what a head reads from body://now.
func nowOf(t *testing.T, head *mcp.ClientSession) string {
	t.Helper()
	res, err := head.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: NowURI})
	if err != nil {
		t.Fatal(err)
	}
	var now []Now
	if err := json.Unmarshal([]byte(res.Contents[0].Text), &now); err != nil || now == nil {
		t.Fatalf("body://now: %s", res.Contents[0].Text)
	}
	var out []string
	for _, n := range now {
		out = append(out, n.Channel+": "+n.Text)
	}
	return strings.Join(out, "; ")
}

// does is an act of the hands: its error's words, "" when done.
func does(t *testing.T, head *mcp.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	res, err := head.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		return text(res)
	}
	return ""
}

func ids(hs []Held) string {
	var out []string
	for _, h := range hs {
		out = append(out, h.ID)
	}
	return strings.Join(out, " ")
}

// What the body does with its own hands: room is its own to say, before space
// is asked; space's refusal is the act's answer; done, it is in the hands.
func TestTheBodysOwnHands(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	sp := newFakeSpace(t)
	a := startBody(t, rdb, Config{Name: "a", SpaceURL: sp.srv.URL + "/", Hands: 2})
	head := client(t, a.srv.URL)
	thing := func(id string) map[string]any { return map[string]any{"thing": id} }
	check := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: %q, want %q", what, got, want)
		}
	}

	if s := getSelf(t, a.srv.URL); s.Held != nil {
		t.Fatalf("nobody told it what it holds: %v", s.Held)
	}
	check("drop, not knowing: asked all the same", does(t, head, "drop", thing("cup")), "")
	check("pick_up", does(t, head, "pick_up", thing("cup")), "")
	check("again", does(t, head, "pick_up", thing("cup")), "You hold the cup already.")
	check("a second", does(t, head, "pick_up", thing("key")), "")
	check("a third", does(t, head, "pick_up", thing("lamp")), "Your hands are full: you hold cup, key.")
	check("give what it has not", does(t, head, "give", map[string]any{"thing": "lamp", "to": "b"}), "You hold no lamp.")
	check("give", does(t, head, "give", map[string]any{"thing": "key", "to": "b"}), "")
	check("held", ids(a.body.HeldThings()), "cup")
	check("asked of space", strings.Join(sp.was(), "; "), "drop cup by a; take cup by a; take key by a; give key by a to b")

	sp.answers(func(string, string) (int, string) {
		return http.StatusConflict, `{"error": "Nothing called ship can be picked up here."}`
	})
	check("space refuses", does(t, head, "pick_up", thing("ship")), "Nothing called ship can be picked up here.")
	check("a drop refused stays held", does(t, head, "drop", thing("cup"))+ids(a.body.HeldThings()), "Nothing called ship can be picked up here.cup")
	sp.answers(func(string, string) (int, string) { return http.StatusInternalServerError, "oops" })
	check("space fails", does(t, head, "pick_up", thing("ship")), "space: 500 oops")
	if got := does(t, head, "give", map[string]any{"thing": "cup", "to": "B B"}); !strings.HasPrefix(got, "bad_argument: to") {
		t.Fatalf("give to no name: %s", got)
	}

	// Each is one act on the stream, a refused one an error with its words.
	errs := 0
	for _, e := range entries(t, rdb, "body_a_events") {
		if e["ce_type"] == actComplete && strings.Contains(e["data"].(string), `"error":"Your hands are full: you hold cup, key."`) {
			errs++
		}
	}
	if errs != 1 {
		t.Fatalf("the refusal on the stream: %d", errs)
	}
}

// Told by whoever plays space: a gift is refused by full hands, the world's
// word is not; the whole is how things are; out of the world nothing is known.
func TestToldWhatItHolds(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	a := startBody(t, rdb, Config{Name: "a", Hands: 2})
	tell := func(method, path string, body any) int {
		t.Helper()
		code, _ := do(t, method, a.srv.URL+"/bodies/a/held"+path, body)
		return code
	}
	held := func(want string) {
		t.Helper()
		if got := ids(a.body.HeldThings()); got != want {
			t.Fatalf("holds %q, want %q", got, want)
		}
	}
	put := func(path string, body map[string]any, want int) {
		t.Helper()
		if code := tell(http.MethodPut, path, body); code != want {
			t.Fatalf("PUT held%s %v: %d, want %d", path, body, code, want)
		}
	}
	put("/cup", map[string]any{"description": "a cup", "by": "b"}, 204)
	put("/key", map[string]any{"description": "a key"}, 204)
	code, raw := do(t, http.MethodPut, a.srv.URL+"/bodies/a/held/lamp", map[string]any{"by": "b"})
	if code != http.StatusConflict || strings.TrimSpace(string(raw)) != "The hands of a are full." {
		t.Fatalf("a gift to full hands: %d %s", code, raw)
	}
	put("/lamp", map[string]any{"description": "a lamp"}, 204)
	put("/cup", map[string]any{"description": "an empty cup", "by": "b"}, 204)
	held("cup key lamp")
	put("", map[string]any{"things": []any{map[string]any{"id": "lamp"}, map[string]any{"id": "rope"}}}, 204)
	held("lamp rope")
	for _, bad := range []map[string]any{{}, {"things": []any{map[string]any{"id": "No"}}},
		{"things": []any{map[string]any{"id": "cup"}, map[string]any{"id": "cup"}}}} {
		put("", bad, 400)
	}
	held("lamp rope")
	if code := tell(http.MethodDelete, "", nil); code != 204 || getSelf(t, a.srv.URL).Held != nil {
		t.Fatalf("untold: %d, %v", code, getSelf(t, a.srv.URL).Held)
	}
	put("", map[string]any{"things": []any{}}, 204)
	if h := getSelf(t, a.srv.URL).Held; h == nil || len(h) != 0 {
		t.Fatalf("empty hands are known to be empty: %v", h)
	}
}

// What space says of a thing while it is being asked about it is newer than
// its answer; a place is kept for a thing being picked up.
func TestToldWhileAsking(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	sp := newFakeSpace(t)
	a := startBody(t, rdb, Config{Name: "a", SpaceURL: sp.srv.URL, Hands: 1})
	head := client(t, a.srv.URL)
	sp.answers(func(_, thing string) (int, string) {
		if code, _ := do(t, http.MethodPut, a.srv.URL+"/bodies/a/held/key", map[string]any{"by": "b"}); code != http.StatusConflict {
			t.Errorf("a gift while the hand reaches out: %d", code)
		}
		if code, _ := do(t, http.MethodDelete, a.srv.URL+"/bodies/a/held/"+thing, nil); code != http.StatusNoContent {
			t.Errorf("taken at once: %d", code)
		}
		return http.StatusOK, `{"id": "` + thing + `"}`
	})
	if got := does(t, head, "pick_up", map[string]any{"thing": "cup"}); got != "" || ids(a.body.HeldThings()) != "" {
		t.Fatalf("picked up and taken: %q, holds %q", got, ids(a.body.HeldThings()))
	}
	do(t, http.MethodPut, a.srv.URL+"/bodies/a/held/cup", map[string]any{})
	sp.answers(func(_, thing string) (int, string) {
		if code, _ := do(t, http.MethodPut, a.srv.URL+"/bodies/a/held/"+thing, map[string]any{"by": "b"}); code != http.StatusNoContent {
			t.Errorf("given back at once: %d", code)
		}
		return http.StatusNoContent, ""
	})
	if got := does(t, head, "give", map[string]any{"thing": "cup", "to": "b"}); got != "" || ids(a.body.HeldThings()) != "cup" {
		t.Fatalf("given and given back: %q, holds %q", got, ids(a.body.HeldThings()))
	}
}

// Its own sense is told how the hands are, whole, and what came or went by no
// act of its own; what the sense says is so now is body://now, never what was
// so before.
func TestTheSenseOfItself(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	sp := newFakeSpace(t)
	in := newFakeWithin(t, rdb)
	a := startBody(t, rdb, Config{Name: "a", SpaceURL: sp.srv.URL, Hands: 2, ProprioceptionURL: in.srv.URL})
	head := client(t, a.srv.URL)
	tell := func(method, path string, body any) {
		t.Helper()
		if code, raw := do(t, method, a.srv.URL+"/bodies/a/held"+path, body); code != http.StatusNoContent {
			t.Fatalf("%s held%s: %d %s", method, path, code, raw)
		}
	}
	last := func(want string) {
		t.Helper()
		eventually(t, want, func() bool { return in.last() == want })
	}
	now := func(want string) {
		t.Helper()
		if got := nowOf(t, head); got != want {
			t.Fatalf("now %q, want %q", got, want)
		}
	}
	eventually(t, "its sense told", func() bool { return len(in.told()) == 1 })
	last("")
	now("")
	tell(http.MethodPut, "", map[string]any{"things": []any{}})
	now("proprioception: holds:")
	if got := does(t, head, "pick_up", map[string]any{"thing": "cup"}); got != "" {
		t.Fatal(got)
	}
	now("proprioception: holds: cup (a cup)")
	last("holds: cup (a cup)")
	tell(http.MethodPut, "/key", map[string]any{"description": "a key", "by": "b"})
	last(`holds: cup (a cup) key (a key); put key by "b"`)
	tell(http.MethodDelete, "/cup", nil)
	last(`holds: key (a key); taken cup by ""`)
	now("proprioception: holds: key (a key)")
	told := len(in.told())
	tell(http.MethodPut, "", map[string]any{"things": []any{map[string]any{"id": "key", "description": "a key"}}})
	if a.body.Now(context.Background()); len(in.told()) != told {
		t.Fatalf("the same again is nothing new: %v", in.told()[told:])
	}

	// What it says passes on to the body's stream, under its channel.
	n := 0
	for _, e := range entries(t, rdb, "body_a_events") {
		if e["ce_type"] == "propriorecog.current-state" && e["ce_source"] == "/bodies/a/proprioception" {
			n++
		}
	}
	if n != told {
		t.Fatalf("republished %d of %d", n, told)
	}

	// A sense that says nothing of a change: silence, not what was.
	in.mu.Lock()
	in.mute = true
	in.mu.Unlock()
	tell(http.MethodDelete, "/key", nil)
	began := time.Now()
	now("")
	if d := time.Since(began); d < nowWait/2 || d > 4*nowWait {
		t.Fatalf("waited %s", d)
	}
	// Restarted, it is told how the body is anew.
	in.mu.Lock()
	in.mute = false
	in.gone["ps-1"] = true
	in.mu.Unlock()
	eventually(t, "opened again", func() bool { return in.opened() == 2 })
	eventually(t, "what is so now, said again", func() bool { return nowOf(t, head) == "proprioception: holds:" })
}
