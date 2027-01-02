package brain

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// UNIT-165: somebody lives at the seat. The door here is as seat CONTRACT
// §1.1 has it, no more: of a standing turn the latest request is held.

type fakeSeat struct {
	mu    sync.Mutex
	turns []*seatTurn // every one held, in order
	held  *seatTurn
	down  bool
	hits  int
}

type seatTurn struct {
	req      map[string]any
	n        int64
	ids      []string
	at       time.Time
	answer   chan map[string]any
	replaced chan struct{}
}

func (f *fakeSeat) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req map[string]any
	_ = json.NewDecoder(r.Body).Decode(&req)
	t := &seatTurn{req: req, at: time.Now(), answer: make(chan map[string]any, 1), replaced: make(chan struct{})}
	rt, _ := req["realtime"].(map[string]any)
	t.n = int64(rt["n"].(float64))
	for _, id := range rt["ids"].([]any) {
		t.ids = append(t.ids, id.(string))
	}
	refuse := func(code int, typ string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"type": typ, "message": typ}})
	}
	f.mu.Lock()
	f.hits++
	if f.down {
		f.mu.Unlock()
		refuse(http.StatusServiceUnavailable, "down")
		return
	}
	if f.held != nil {
		close(f.held.replaced)
	}
	f.held = t
	f.turns = append(f.turns, t)
	f.mu.Unlock()
	select {
	case msg := <-t.answer:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": msg}}})
	case <-t.replaced:
		refuse(http.StatusConflict, "replaced")
	case <-r.Context().Done():
		f.mu.Lock()
		if f.held == t {
			f.held = nil
		}
		f.mu.Unlock()
	}
}

func (f *fakeSeat) all() []*seatTurn {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.turns)
}

func (f *fakeSeat) now() *seatTurn {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.held
}

// says answers the turn held; false: none is.
func (f *fakeSeat) says(tool, text string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.held == nil {
		return false
	}
	msg := map[string]any{"role": "assistant", "content": text}
	if tool != "" {
		msg = map[string]any{"role": "assistant", "content": "",
			"tool_calls": []any{toolCall(fmt.Sprint("call_seat_", f.held.n), tool, `{"text":"`+text+`"}`)}}
	}
	f.held.answer <- msg
	f.held = nil
	return true
}

// lines are a turn's messages in short: role, words, calls.
func (t *seatTurn) lines() []string {
	var out []string
	for _, m := range t.req["messages"].([]any)[1:] {
		m := m.(map[string]any)
		line := m["role"].(string) + ":"
		switch c := m["content"].(type) {
		case string:
			line += " " + c
		case []any:
			for _, p := range c {
				if p := p.(map[string]any); p["type"] == "text" {
					line += " " + p["text"].(string)
				} else {
					line += " <picture>"
				}
			}
		}
		calls, _ := m["tool_calls"].([]any)
		for _, c := range calls {
			line += " " + c.(map[string]any)["function"].(map[string]any)["name"].(string)
		}
		out = append(out, line)
	}
	return out
}

func (t *seatTurn) has(words string) bool {
	return strings.Contains(strings.Join(t.lines(), "\n"), words)
}

func liveRig(t *testing.T, body *handyBody, tune func(*Config)) (*rig, *fakeSeat) {
	t.Helper()
	door := &fakeSeat{}
	srv := httptest.NewServer(door)
	t.Cleanup(srv.Close)
	r := newRigWith(t, func(c *Config) {
		c.Recall = 100
		if tune != nil {
			tune(c)
		}
	}, func(r *rig) {
		if body != nil {
			r.mind.Body = &Body{URL: body.url(t)}
		}
		r.mind.SetPolicy(&Policy{Model: Model{URL: srv.URL, Name: "ann"}, Timeout: time.Minute, Images: true, Seat: true, Realtime: true})
	})
	return r, door
}

func (r *rig) turn(door *fakeSeat, what string, ok func(*seatTurn) bool) *seatTurn {
	r.t.Helper()
	var got *seatTurn
	eventually(r.t, what, func() bool {
		got = door.now()
		return got != nil && ok(got)
	})
	return got
}

// kept are the texts in memory, calls and answers in short.
func (r *rig) kept() []string {
	var out []string
	for _, e := range r.threads.all() {
		blocks, _ := e["content"].([]any)
		for _, b := range blocks {
			switch b := b.(map[string]any); b["type"] {
			case "text":
				out = append(out, b["text"].(string))
			case "tool_call":
				out = append(out, "call "+b["name"].(string)+" "+string(must(json.Marshal(b["args"]))))
			case "tool_result":
				out = append(out, "answer "+b["text"].(string))
			}
		}
	}
	return out
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// What comes while a turn is held is before the person at once, nobody
// answering; each once, in order, by the same id in every turn, and in memory
// as it came, however long it is read.
func TestLiveAFeedNobodyAnswers(t *testing.T) {
	t.Parallel()
	r, door := liveRig(t, nil, func(c *Config) { c.KeepDefault, c.Quiet = 100*time.Millisecond, map[string]bool{"sight": true} })
	r.turn(door, "a turn with nothing perceived", func(t *seatTurn) bool { return true })
	now := time.Now().UTC()
	for i := range 6 { // each past the last one's lifetime
		at := now.Add(time.Duration(i) * time.Second)
		if i%2 == 0 {
			r.hear(fmt.Sprint("u", i), fmt.Sprint("line ", i), at, at)
		} else {
			r.see(fmt.Sprint("s", i), fmt.Sprint("line ", i), at, "")
		}
		sent := time.Now()
		got := r.turn(door, "the line", func(t *seatTurn) bool { return t.has(fmt.Sprint("line ", i)) })
		if took := got.at.Sub(sent); took > time.Second {
			t.Fatalf("line %d took %v", i, took)
		}
	}
	r.startHearing("u9", now) // somebody goes on speaking: nobody waits for it
	r.see("s9", "line 9", now.Add(time.Minute), "")
	last := r.turn(door, "the line under a speech", func(t *seatTurn) bool { return t.has("line 9") })
	if lines := last.lines(); len(lines) != 7 {
		t.Fatalf("the feed: %q", lines)
	}
	ids := map[string]string{}
	for _, turn := range door.all() {
		if len(turn.ids) != len(turn.lines())+1 || turn.ids[0] != "" {
			t.Fatalf("ids %q of %q", turn.ids, turn.lines())
		}
		for i, line := range turn.lines() {
			if id := turn.ids[i+1]; id == "" || ids[id] != "" && ids[id] != line {
				t.Fatalf("%q is %q, was %q", id, line, ids[id])
			}
			ids[turn.ids[i+1]] = line
		}
	}
	if len(ids) != 7 {
		t.Fatalf("one id each: %v", ids)
	}
	eventually(t, "all remembered", func() bool { return len(r.kept()) == 7 })
	for i, line := range r.kept() {
		if "user: "+line != last.lines()[i] {
			t.Fatalf("memory %q, feed %q", r.kept(), last.lines())
		}
	}
	if c := r.mind.Counts.Snapshot(); c["expired"]+c["overflow"]+c["thoughts"]+c["model_errors"] != 0 {
		t.Fatalf("counts: %v", c)
	}
}

// An act with nothing perceived; another at once, while the first is still
// done; what is heard meanwhile; each done once, in order, and paired with its
// answer in the turn and in what a model recalls after.
func TestLiveActsWhenever(t *testing.T) {
	t.Parallel()
	going := make(chan struct{})
	body := &handyBody{during: func(_ context.Context, tool string) {
		if tool == Mouth {
			<-going
		}
	}}
	r, door := liveRig(t, body, nil)
	r.turn(door, "a turn", func(t *seatTurn) bool { return toolNames(t.req) != "" })
	door.says("", "good evening")
	during := r.turn(door, "a turn while it speaks", func(t *seatTurn) bool { return t.has(Mouth) })
	if got := during.lines(); len(got) != 1 || got[0] != "assistant: "+Mouth {
		t.Fatalf("a call not answered yet: %q", got)
	}
	r.hearNow("u1", "who is there?")
	heard := r.turn(door, "heard while it speaks", func(t *seatTurn) bool { return t.has("who is there?") })
	if !heard.has(`(while you were saying "good evening")`) {
		t.Fatalf("told against it: %q", heard.lines())
	}
	door.says("pick_up", "lamp")
	r.turn(door, "a turn with an act waiting", func(t *seatTurn) bool { return true })
	if body.did() != Mouth {
		t.Fatalf("one act at a time: %s", body.did())
	}
	close(going)
	after := r.turn(door, "both answered", func(t *seatTurn) bool { return strings.Count(strings.Join(t.lines(), "\n"), "tool:") == 2 })
	want := []string{"assistant: " + Mouth, `tool: {"done":"speak_aloud"}`, "user: ", "assistant: pick_up", `tool: {"done":"pick_up"}`}
	for i, line := range after.lines() {
		if len(after.lines()) != len(want) || !strings.HasPrefix(line, want[i]) {
			t.Fatalf("the feed: %q", after.lines())
		}
	}
	if after.ids[1] != during.ids[1] || after.ids[2] != after.ids[1] || after.ids[3] != heard.ids[2] || after.ids[5] != after.ids[4] {
		t.Fatalf("ids: %q, %q, %q", during.ids, heard.ids, after.ids)
	}
	door.says(SkipTurn, "")
	eventually(t, "each done once", func() bool { return body.did() == Mouth+" pick_up "+SkipTurn })

	// A model takes over: it is told nothing anew, and recalls it as it was.
	r.turn(door, "a turn", func(t *seatTurn) bool {
		return t.has(SkipTurn) && strings.Count(strings.Join(t.lines(), "\n"), "tool:") == 3
	})
	model := httptest.NewServer(r.model)
	defer model.Close()
	r.mind.SetPolicy(&Policy{Model: Model{URL: model.URL + "/v1", Name: "brain"}})
	eventually(t, "the turn withdrawn", func() bool { return door.now() == nil })
	time.Sleep(300 * time.Millisecond)
	if n := len(r.model.got()); n != 0 {
		t.Fatalf("the model was asked %d times of what the person had", n)
	}
	r.hearNow("u2", "are you there?")
	eventually(t, "a thought", func() bool { return len(r.model.got()) == 1 })
	recalled := (&seatTurn{req: r.model.got()[0]}).lines()
	if recalled[0] != "user: "+NotRecalled {
		t.Fatalf("the person's own act begins it, and nothing is said before it: %q", recalled)
	}
	recalled = recalled[1:]
	if len(recalled) != 8 || !slices.Equal(recalled[:5], after.lines()) || !strings.Contains(recalled[7], "are you there?") {
		t.Fatalf("recalled: %q", recalled)
	}
}

// Nothing happening: one turn, held; nothing in memory. A turn grown old is
// asked for anew, and that is not an entry either.
func TestLiveAQuietRoom(t *testing.T) {
	t.Parallel()
	r, door := liveRig(t, nil, nil)
	first := r.turn(door, "a turn", func(t *seatTurn) bool { return true })
	time.Sleep(1200 * time.Millisecond)
	if door.now() != first || len(door.all()) != 1 {
		t.Fatalf("%d turns in a quiet room", len(door.all()))
	}
	p := *r.mind.Policy()
	p.Timeout = 2 * time.Second
	r.mind.SetPolicy(&p)
	eventually(t, "renewed before its time runs out", func() bool { return len(door.all()) >= 3 })
	if got := len(door.all()); got != 3 || len(r.kept()) != 0 || r.mind.Counts.ModelErrors.Load() != 0 {
		t.Fatalf("%d turns, memory %q", got, r.kept())
	}
}

// A door that is down is asked again after a while, not in a loop, and what
// is perceived meanwhile is remembered, and told when it is back.
func TestLiveTheDoorIsDown(t *testing.T) {
	t.Parallel()
	r, door := liveRig(t, nil, nil)
	r.turn(door, "a turn", func(t *seatTurn) bool { return true })
	door.mu.Lock()
	door.down = true
	door.mu.Unlock()
	for i := range 5 {
		r.hearNow(fmt.Sprint("u", i), fmt.Sprint("line ", i))
		time.Sleep(200 * time.Millisecond)
	}
	eventually(t, "remembered", func() bool { return len(r.kept()) == 5 })
	door.mu.Lock()
	hits := door.hits
	door.down = false
	door.mu.Unlock()
	if hits > 4 {
		t.Fatalf("asked %d times in a second", hits)
	}
	r.turn(door, "all told", func(t *seatTurn) bool { return len(t.lines()) == 5 })
}

// Memory down: the feed goes on, and every line is written when it is back,
// once, in order, though an answer to a write was lost.
func TestLiveMemoryIsDown(t *testing.T) {
	t.Parallel()
	r, door := liveRig(t, nil, nil)
	r.turn(door, "a turn", func(t *seatTurn) bool { return true })
	r.hearNow("u0", "line 0")
	eventually(t, "remembered", func() bool { return len(r.kept()) == 1 })
	r.threads.mu.Lock()
	r.threads.down = true
	r.threads.mu.Unlock()
	for i := 1; i < 4; i++ {
		r.hearNow(fmt.Sprint("u", i), fmt.Sprint("line ", i))
		r.turn(door, "told all the same", func(t *seatTurn) bool { return t.has(fmt.Sprint("line ", i)) })
	}
	r.threads.mu.Lock()
	r.threads.down, r.threads.deaf = false, 1
	r.threads.mu.Unlock()
	eventually(t, "written", func() bool { return len(r.kept()) >= 4 })
	time.Sleep(200 * time.Millisecond)
	if got := r.kept(); len(got) != 4 {
		t.Fatalf("memory: %q", got)
	}
	for i, line := range r.kept() {
		if !strings.Contains(line, fmt.Sprint("line ", i)) {
			t.Fatalf("memory: %q", r.kept())
		}
	}
}

// A slow seat turned realtime: what its turn held is told, past its lifetime
// or not. A percept nobody was shown is thought about by who comes next. The
// ids are memory's: another seat after has the same.
func TestLiveTheModeChangedAlive(t *testing.T) {
	t.Parallel()
	r, door := liveRig(t, nil, func(c *Config) { c.KeepDefault = 100 * time.Millisecond })
	live := *r.mind.Policy()
	r.model.hold = make(chan struct{})
	model := httptest.NewServer(r.model)
	defer model.Close()
	r.turn(door, "a turn", func(t *seatTurn) bool { return true })
	r.mind.SetPolicy(&Policy{Model: Model{URL: model.URL + "/v1", Name: "ann"}, Timeout: time.Minute, Seat: true})
	eventually(t, "the turn withdrawn", func() bool { return door.now() == nil })
	now := time.Now().UTC()
	r.hear("u1", "line 1", now, now)
	eventually(t, "a slow turn", func() bool { return r.model.held.Load() == 1 })
	r.hear("u2", "line 2", now.Add(time.Second), now.Add(time.Second))
	eventually(t, "buffered", func() bool { return r.mind.Buffered() == 1 })
	r.mind.SetPolicy(&live)
	first := r.turn(door, "both told", func(t *seatTurn) bool { return t.has("line 1") && t.has("line 2") })
	eventually(t, "remembered", func() bool { return len(r.kept()) == 2 })
	other := live
	other.Model.Name = "bob"
	r.mind.SetPolicy(&other)
	second := r.turn(door, "another seat", func(t *seatTurn) bool { return t.req["model"] == "bob" })
	if !slices.Equal(first.ids, second.ids) || !slices.Equal(first.lines(), second.lines()) {
		t.Fatalf("%q %q, then %q %q", first.ids, first.lines(), second.ids, second.lines())
	}
	if n := len(r.kept()); n != 2 {
		t.Fatalf("remembered once: %q", r.kept())
	}
}

// A picture is before the person with its words until they answer, and in
// words from then on; a state told again is a repeat here too.
func TestLivePicturesAndRepeats(t *testing.T) {
	t.Parallel()
	r, door := liveRig(t, nil, nil)
	sha := r.store.put([]byte("a face"))
	r.turn(door, "a turn", func(t *seatTurn) bool { return true })
	r.see("s1", "a face", time.Now().UTC(), sha)
	r.turn(door, "the picture", func(t *seatTurn) bool { return t.has("a face <picture>") })
	r.hearNow("u1", "look")
	r.turn(door, "still there", func(t *seatTurn) bool { return t.has("look") && t.has("a face <picture>") })
	door.says("", "hm")
	r.turn(door, "its words", func(t *seatTurn) bool { return t.has("assistant: hm") && t.has("a face") && !t.has("<picture>") })
	r.room(1, "a kitchen")
	r.turn(door, "the kitchen", func(t *seatTurn) bool { return t.has("a kitchen") })
	time.Sleep(200 * time.Millisecond)
	n := len(door.all())
	r.room(2, "a kitchen")
	eventually(t, "a repeat", func() bool { return r.mind.Counts.Repeats.Load() == 1 })
	time.Sleep(300 * time.Millisecond)
	if len(door.all()) != n {
		t.Fatal("a repeat made a turn")
	}
}

// A turn holds the recall window, and never drops what no turn has shown.
func TestLiveTheWindow(t *testing.T) {
	t.Parallel()
	r, door := liveRig(t, nil, func(c *Config) { c.Recall, c.RecallLow = 6, 3 })
	r.turn(door, "a turn", func(t *seatTurn) bool { return true })
	for i := range 12 {
		r.hearNow(fmt.Sprint("b", i), fmt.Sprintf("burst %02d", i))
	}
	r.turn(door, "a burst past the window, whole", func(t *seatTurn) bool { return t.has("burst 11") })
	seen := map[string]bool{}
	for _, turn := range door.all() {
		for i := range 12 {
			if words := fmt.Sprintf("burst %02d", i); turn.has(words) {
				seen[words] = true
			}
		}
	}
	if len(seen) != 12 {
		t.Fatalf("shown: %v", seen)
	}
	r.hearNow("u", "after")
	got := r.turn(door, "the next", func(t *seatTurn) bool { return t.has("after") })
	if n := len(got.lines()); n > 6 || n < 3 {
		t.Fatalf("%d entries: %q", n, got.lines())
	}
}

func TestLiveIsASeats(t *testing.T) {
	t.Parallel()
	p, err := BuildPolicy(&PolicySpec{ModelURL: "http://seat:8080/v1", Model: "ann", Realtime: true, Stream: true})
	if err != nil || !p.Realtime || !p.Seat || p.Stream {
		t.Fatalf("%+v, %v", p, err)
	}
	slow, _ := BuildPolicy(&PolicySpec{ModelURL: "http://seat:8080/v1", Model: "ann", Seat: true})
	if slow.Realtime || samePolicy(p, slow) {
		t.Fatal("the slow seat is the default, and another policy")
	}
}

// What is at interrupt stops an act there as anywhere, and holds no turn.
func TestLiveAnActIsInterrupted(t *testing.T) {
	t.Parallel()
	over := make(chan struct{}) // a stateless body is not told of a cancel: let it go when the test ends
	defer close(over)
	r, door := liveRig(t, &handyBody{during: func(_ context.Context, tool string) {
		if tool == Mouth {
			<-over
		}
	}}, func(c *Config) { c.Attention = map[string]Level{"hearing": Interrupt} })
	r.turn(door, "a turn", func(t *seatTurn) bool { return toolNames(t.req) != "" })
	door.says(Mouth, "a long story")
	eventually(t, "it speaks", func() bool { return r.mind.att.doing().Phase == "acting" })
	time.Sleep(50 * time.Millisecond)
	r.hearNow("u1", "stop!")
	r.turn(door, "stopped, and told", func(t *seatTurn) bool { return t.has("tool: cancelled") && t.has("stop!") })
	door.says("pick_up", "lamp")
	r.turn(door, "and the next is done", func(t *seatTurn) bool { return t.has(`{"done":"pick_up"}`) })
	if c := r.mind.Counts.Snapshot(); c["interrupted"] != 1 || c["held"] != 0 {
		t.Fatalf("counts: %v", c)
	}
}

// A thing's tools come to the hands a while after it is taken, and go when it
// is dropped, given away or dead, with nothing perceived: the held turn offers
// what the body has within two seconds, and there is nothing else new in it.
func TestLiveTheToolsChange(t *testing.T) {
	t.Parallel()
	body := &handyBody{only: []string{"skip_turn"}}
	r, door := liveRig(t, body, nil)
	offers := func(want string) func(*seatTurn) bool {
		return func(t *seatTurn) bool { return toolNames(t.req) == want }
	}
	within := func(what, want string, sent time.Time) *seatTurn {
		t.Helper()
		got := r.turn(door, what, offers(want))
		if took := got.at.Sub(sent); took > 2*time.Second {
			t.Fatalf("%s: after %v", what, took)
		}
		return got
	}
	r.turn(door, "a turn", offers("skip_turn"))
	r.hearNow("u1", "take the phone")
	first := r.turn(door, "words", func(t *seatTurn) bool { return t.has("take the phone") })

	sent := time.Now()
	body.srv.AddTool(&mcp.Tool{Name: "phone__send", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "sent"}}}, nil
		})
	taken := within("the phone's tools", "phone__send skip_turn", sent)
	if !slices.Equal(taken.ids, first.ids) || !slices.Equal(taken.lines(), first.lines()) {
		t.Fatalf("the feed: %q %q, was %q %q", taken.ids, taken.lines(), first.ids, first.lines())
	}
	turns := len(door.all())
	time.Sleep(2500 * time.Millisecond)
	if n := len(door.all()); n != turns {
		t.Fatalf("%d turns more with the same tools", n-turns)
	}
	door.says("phone__send", "hello")
	r.turn(door, "it is done", func(t *seatTurn) bool { return t.has("tool: sent") })

	sent = time.Now()
	body.srv.RemoveTools("phone__send")
	within("no phone", "skip_turn", sent)
}

// A body that does not answer changes nothing; one that answers again, or for
// the first time, has its tools offered.
func TestLiveTheBodyIsGoneAndBack(t *testing.T) {
	t.Parallel()
	body := &handyBody{only: []string{"skip_turn"}}
	body.gone.Store(true)
	r, door := liveRig(t, body, nil)
	r.turn(door, "a turn with no tools", func(t *seatTurn) bool { return toolNames(t.req) == "" })
	body.gone.Store(false)
	r.turn(door, "its tools", func(t *seatTurn) bool { return toolNames(t.req) == "skip_turn" })
	body.gone.Store(true)
	turns := len(door.all())
	time.Sleep(1500 * time.Millisecond)
	if n := len(door.all()); n != turns {
		t.Fatalf("%d turns more of a body that is gone", n-turns)
	}
}
