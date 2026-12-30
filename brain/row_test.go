package brain

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// UNIT-273: acts in a row. The body here has things in its hands: a phone
// that reads and sends, an alarm, and eyes to look around with.
type handyBody struct {
	mu    sync.Mutex
	calls []string
	// during, when set, runs inside each act: what the act brings about, or
	// what happens meanwhile.
	during func(ctx context.Context, tool string)
	// cut: speak_aloud answers as cut by a barge-in.
	cut bool
	// only, when set, is the tools it has.
	only []string
}

func (f *handyBody) url(t *testing.T) string {
	srv := mcp.NewServer(&mcp.Implementation{Name: "body", Version: "0"}, nil)
	names := f.only
	if names == nil {
		names = []string{"speak_aloud", "skip_turn", "phone__read", "phone__send", "phone__set_alarm", "look_around"}
	}
	for _, name := range names {
		srv.AddTool(&mcp.Tool{Name: name, InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				f.mu.Lock()
				f.calls = append(f.calls, name)
				f.mu.Unlock()
				if f.during != nil {
					f.during(ctx, name)
				}
				out := `{"done":"` + name + `"}`
				if name == Mouth && f.cut {
					out = `{"spoken":"I'll","completion_cause":"barge-in"}`
				}
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: out}}}, nil
			})
	}
	s := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	t.Cleanup(s.Close)
	return s.URL
}

func (f *handyBody) did() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, " ")
}

// callsInTurn answers the k-th request with the k-th tool, the last one from then on.
func callsInTurn(tools ...string) func(int) map[string]any {
	return func(k int) map[string]any {
		return map[string]any{"role": "assistant", "content": "",
			"tool_calls": []any{toolCall("call_"+strconv.Itoa(k), tools[min(k, len(tools))-1], `{"text":"words"}`)}}
	}
}

func rowRig(t *testing.T, acts int, body *handyBody, answer func(int) map[string]any, tune func(*Config)) *rig {
	return newRigWith(t, func(c *Config) {
		c.ActsInRow, c.Recall = acts, 20
		if tune != nil {
			tune(c)
		}
	}, func(r *rig) {
		r.model.answer = answer
		r.mind.Body = &Body{URL: body.url(t)}
	})
}

func (r *rig) hearNow(id, text string) {
	now := time.Now().UTC()
	r.hear(id, text, now, now.Add(time.Millisecond))
}

// quiet waits for n requests and that no more come.
func (r *rig) quiet(n int) {
	r.t.Helper()
	eventually(r.t, strconv.Itoa(n)+" requests", func() bool { return len(r.model.got()) >= n })
	time.Sleep(400 * time.Millisecond)
	if got := len(r.model.got()); got != n {
		r.t.Fatalf("the model was asked %d times, want %d", got, n)
	}
}

func toolNames(req map[string]any) string {
	var out []string
	tools, _ := req["tools"].([]any)
	for _, tl := range tools {
		out = append(out, tl.(map[string]any)["function"].(map[string]any)["name"].(string))
	}
	return strings.Join(out, " ")
}

func lastMessage(req map[string]any) map[string]any {
	msgs := req["messages"].([]any)
	return msgs[len(msgs)-1].(map[string]any)
}

// Off, by default and at 1: one act, and stillness until a percept.
func TestOffAnActStartsNothing(t *testing.T) {
	for _, acts := range []int{0, 1} {
		body := &handyBody{}
		r := rowRig(t, acts, body, callsInTurn("phone__read"), nil)
		r.hearNow("u1", "a message came")
		r.quiet(1)
		if _, told := r.log.lines("thought")[0]["row"]; told || body.did() != "phone__read" {
			t.Fatalf("off: %v, did %s", r.log.lines("thought")[0], body.did())
		}
		if c := r.mind.Counts.Snapshot(); c["went_on"] != 0 || c["rows_bounded"] != 0 {
			t.Fatalf("counts: %v", c)
		}
	}
}

// A chat is read, its answer starts the next thought as the request's last
// message, the reply is sent; skip_turn ends the row.
func TestReadThenSendThenSkip(t *testing.T) {
	body, out := &handyBody{}, &published{}
	r := newRigWith(t, func(c *Config) { c.ActsInRow, c.Recall, c.MaxWait = 4, 20, 200*time.Millisecond }, func(r *rig) {
		r.model.answer = callsInTurn("phone__read", "phone__send", "skip_turn")
		r.mind.Body, r.mind.Events = &Body{URL: body.url(t)}, out
	})
	r.hearNow("u1", "a message came")
	r.quiet(3)
	if body.did() != "phone__read phone__send skip_turn" {
		t.Fatalf("did: %s", body.did())
	}
	last := lastMessage(r.model.got()[1])
	if last["role"] != "tool" || last["tool_call_id"] != "call_1" || last["content"] != `{"done":"phone__read"}` {
		t.Fatalf("the act's answer is not the last message: %v", last)
	}
	if !strings.Contains(toolNames(r.model.got()[1]), Mouth) {
		t.Fatal("it had not spoken, and was not offered its mouth")
	}
	c := r.mind.Counts.Snapshot()
	if c["thoughts"] != 3 || c["acts"] != 3 || c["went_on"] != 2 || c["rows_bounded"] != 0 {
		t.Fatalf("counts: %v", c)
	}
	eventually(t, "three passports", func() bool { return len(out.of(TypeThought)) == 3 })
	for i, e := range out.of(TypeThought) {
		if e.Data["row"] != i+1 || e.Data["went_on"] != (i > 0) || e.Data["span_start"].(time.Time).IsZero() ||
			(len(e.Data["started_by"].([]map[string]any)) == 0) != (i > 0) {
			t.Fatalf("passport %d: %v", i, e.Data)
		}
	}
	if l := r.log.lines("thought"); l[1]["row"] != 2.0 || l[1]["went_on"] != true || l[0]["went_on"] != false {
		t.Fatalf("log: %v", l)
	}
	// What is perceived next begins a row anew.
	r.hearNow("u2", "and another")
	eventually(t, "the next thought", func() bool { return len(out.of(TypeThought)) == 4 })
	if d := out.of(TypeThought)[3].Data; d["row"] != 1 || d["went_on"] != false {
		t.Fatalf("the next row: %v", d)
	}
}

// A promise said aloud goes on into the act promised; the mouth is withheld
// until somebody else is heard, and calling it all the same is no act.
func TestAPromiseThenTheAlarmAndNoMoreTalk(t *testing.T) {
	body := &handyBody{}
	r := rowRig(t, 6, body, callsInTurn("speak_aloud", "phone__set_alarm", "speak_aloud"), nil)
	r.hearNow("u1", "take my cake out at 13:08")
	r.quiet(3)
	if body.did() != "speak_aloud phone__set_alarm" {
		t.Fatalf("did: %s", body.did())
	}
	reqs := r.model.got()
	for i, want := range []bool{true, false, false} {
		if strings.Contains(toolNames(reqs[i]), Mouth) != want {
			t.Fatalf("request %d offered: %s", i, toolNames(reqs[i]))
		}
	}
	if c := r.mind.Counts.Snapshot(); c["ignored_calls"] != 1 {
		t.Fatalf("counts: %v", c)
	}
	r.hearNow("u2", "thank you")
	eventually(t, "it speaks again", func() bool { return strings.HasSuffix(body.did(), "speak_aloud") && len(r.model.got()) >= 4 })
}

// Words with no call, the mouth withheld, are not said and end the row.
func TestWordsAfterSpeakingAreNotSaid(t *testing.T) {
	body := &handyBody{}
	r := rowRig(t, 4, body, func(int) map[string]any {
		return map[string]any{"role": "assistant", "content": "And another thing."}
	}, nil)
	r.hearNow("u1", "hello")
	r.quiet(2)
	if c := r.mind.Counts.Snapshot(); body.did() != "speak_aloud" || c["skips"] != 1 {
		t.Fatalf("did: %s, %v", body.did(), c)
	}
}

// A body that can only speak and skip costs no second call.
func TestATalkerIsNotAskedAgain(t *testing.T) {
	body := &handyBody{only: []string{"speak_aloud", "skip_turn"}}
	r := rowRig(t, 4, body, callsInTurn("speak_aloud"), nil)
	r.hearNow("u1", "hello")
	r.quiet(1)
	if len(r.log.lines("still: nothing is left to do")) != 1 || r.mind.Counts.WentOn.Load() != 0 {
		t.Fatal("the row's end is not told")
	}
}

// A model that never stops is stopped by the bound, though its calls differ;
// a percept begins the count anew.
func TestTheBound(t *testing.T) {
	body := &handyBody{}
	r := rowRig(t, 3, body, callsInTurn("look_around", "phone__read", "phone__send", "look_around"),
		func(c *Config) { c.MaxWait = 100 * time.Millisecond })
	r.hearNow("u1", "hm")
	r.quiet(3)
	if c := r.mind.Counts.Snapshot(); c["rows_bounded"] != 1 || c["went_on"] != 2 || c["acts"] != 3 {
		t.Fatalf("counts: %v", c)
	}
	r.hearNow("u2", "hm again")
	r.quiet(6)
}

// What its own act brings (a new scene after each look around) starts a
// thought as ever, and does not begin the count anew: once at the bound, one
// thought a percept and no more.
func TestWhatItsOwnActBringsDoesNotResetTheBound(t *testing.T) {
	body := &handyBody{}
	var r *rig
	scenes := 0
	body.during = func(context.Context, string) {
		if scenes++; scenes > 6 {
			return
		}
		now := time.Now().UTC()
		ev, err := ParseEvent(fields(t, "/senses/sight", "sightrecog.recognition-complete", map[string]any{
			"request_id": "s" + strconv.Itoa(scenes), "input_type": "description", "is_state": true, "source": "urn:zone:hall:fire:",
			"text": "flame " + strconv.Itoa(scenes), "started_at": stamp(now.Add(20 * time.Millisecond)), "ended_at": stamp(now.Add(20 * time.Millisecond))}), now)
		if err != nil {
			t.Error(err)
		}
		r.events <- ev
	}
	r = rowRig(t, 3, body, callsInTurn("look_around"), nil)
	r.hearNow("u1", "look")
	r.quiet(7) // the utterance, then the six scenes; the seventh look brings nothing
	c := r.mind.Counts.Snapshot()
	if c["went_on"] != 0 || c["rows_bounded"] != 5 {
		t.Fatalf("counts: %v", c)
	}
}

// Its own voice come back begins while it speaks: not news. A reply after
// the phrase is.
func TestNews(t *testing.T) {
	at := time.Now()
	m := &Mind{Cfg: Config{MaxWait: 3 * time.Second, Quiet: map[string]bool{"sight": true}}}
	p := func(ch string, after time.Duration) Percept { return Percept{Channel: ch, Started: at.Add(after)} }
	if !m.news(p("hearing", 0)) || m.news(p("sight", 0)) {
		t.Fatal("before any act: what starts thoughts is news, a quiet channel is not")
	}
	m.row.last = &doneAct{start: at, end: at.Add(time.Second), tool: Mouth}
	if m.news(p("hearing", 500*time.Millisecond)) || !m.news(p("hearing", 1100*time.Millisecond)) || !m.news(p("hearing", -time.Second)) {
		t.Fatal("around a phrase")
	}
	m.row.last.tool = "look_around"
	if m.news(p("hearing", 3*time.Second)) || !m.news(p("hearing", 5*time.Second)) {
		t.Fatal("after another act")
	}
}

// What is perceived during the act is in the next thought, after its answer,
// and that thought is an ordinary one, mouth and all.
func TestAPerceptMeanwhileIsInTheNextThought(t *testing.T) {
	body := &handyBody{}
	var r *rig
	var once sync.Once
	body.during = func(context.Context, string) { once.Do(func() { r.hearNow("u2", "stop") }) }
	r = rowRig(t, 4, body, callsInTurn("speak_aloud", "skip_turn"), nil)
	r.hearNow("u1", "go on")
	r.quiet(2)
	req := r.model.got()[1]
	msgs := req["messages"].([]any)
	if msgs[len(msgs)-2].(map[string]any)["role"] != "tool" || !strings.Contains(userParts(t, req)[0]["text"].(string), `"stop"`) {
		t.Fatalf("messages: %v", msgs)
	}
	if !strings.Contains(toolNames(req), Mouth) || r.mind.Counts.WentOn.Load() != 0 {
		t.Fatal("somebody spoke, and it may not answer")
	}
}

// A phrase cut by a barge-in is not gone on from: their words come.
func TestACutPhraseIsNotGoneOnFrom(t *testing.T) {
	body := &handyBody{cut: true}
	r := rowRig(t, 4, body, callsInTurn("speak_aloud"), nil)
	r.hearNow("u1", "hello")
	r.quiet(1)
}

// An input at interrupt cancels an act in the middle of a row, and the row
// ends there; what was said starts the next thought.
func TestAnInterruptEndsTheRow(t *testing.T) {
	body := &handyBody{}
	hold := make(chan struct{})
	defer close(hold) // before the servers are closed, which wait for it
	body.during = func(_ context.Context, tool string) {
		if tool == "phone__send" {
			<-hold
		}
	}
	r := rowRig(t, 5, body, callsInTurn("phone__read", "phone__send", "skip_turn"),
		func(c *Config) { c.Attention = map[string]Level{"hearing.speech": Interrupt} })
	r.hearNow("u1", "a message came")
	eventually(t, "the second act", func() bool { return body.did() == "phone__read phone__send" })
	r.speechStart("u2", time.Now().UTC())
	eventually(t, "the act cancelled", func() bool { return r.mind.Counts.Interrupted.Load() == 1 })
	r.quiet(2)
	r.hearNow("u2", "stop")
	r.quiet(3)
	if !strings.Contains(userParts(t, r.model.got()[2])[0]["text"].(string), `"stop"`) {
		t.Fatal("the next thought is not about what was said")
	}
}

// A thought that goes on is held and withdrawn as any: words at reframe while
// the model is asked again are in the thought framed anew.
func TestReframeInARow(t *testing.T) {
	body := &handyBody{}
	r := newRigWith(t, func(c *Config) {
		c.ActsInRow, c.Recall, c.ModelTimeout = 4, 20, 30*time.Second
		c.Attention = map[string]Level{"hearing.speech": Reframe}
	}, func(r *rig) {
		r.model.hold = make(chan struct{})
		r.model.answer = callsInTurn("phone__read", "skip_turn")
		r.mind.Body = &Body{URL: body.url(t)}
	})
	r.hearNow("u1", "a message came")
	r.model.hold <- struct{}{}
	eventually(t, "asked again", func() bool { return r.model.held.Load() == 2 })
	r.hearNow("u2", "stop")
	eventually(t, "withdrawn", func() bool { return r.model.withdrawn.Load() == 1 })
	close(r.model.hold)
	r.quiet(2)
	if !strings.Contains(userParts(t, r.model.got()[1])[0]["text"].(string), `"stop"`) || r.mind.Counts.Reframed.Load() != 1 {
		t.Fatalf("the thought framed anew: %v", lastMessage(r.model.got()[1]))
	}
}

// A policy changed while it goes on: the thought is withdrawn, and the new
// policy goes on from the same act.
func TestAPolicyChangeInARow(t *testing.T) {
	body := &handyBody{}
	r := newRigWith(t, func(c *Config) { c.ActsInRow, c.Recall, c.ModelTimeout = 4, 20, 30*time.Second }, func(r *rig) {
		r.model.hold = make(chan struct{})
		r.model.answer = callsInTurn("phone__read", "skip_turn")
		r.mind.Body = &Body{URL: body.url(t)}
	})
	r.hearNow("u1", "a message came")
	r.model.hold <- struct{}{}
	eventually(t, "asked again", func() bool { return r.model.held.Load() == 2 })
	other := *r.mind.Policy()
	other.Model.Name = "another"
	r.mind.SetPolicy(&other)
	eventually(t, "withdrawn", func() bool { return r.model.withdrawn.Load() == 1 })
	close(r.model.hold)
	r.quiet(2)
	req := r.model.got()[1]
	if req["model"] != "another" || lastMessage(req)["role"] != "tool" || body.did() != "phone__read skip_turn" {
		t.Fatalf("model %v, last %v, did %s", req["model"], lastMessage(req), body.did())
	}
}

// With no memory of the act there is no answer to go on from.
func TestNoMemoryNoRow(t *testing.T) {
	body := &handyBody{}
	r := newRigWith(t, func(c *Config) { c.ActsInRow = 4 }, func(r *rig) {
		r.threads.down = true
		r.model.answer = callsInTurn("phone__read")
		r.mind.Body = &Body{URL: body.url(t)}
	})
	r.hearNow("u1", "a message came")
	r.quiet(1)
	if len(r.log.lines("still: the act's answer is not in memory")) != 1 {
		t.Fatal("not told")
	}
}

// A quiet channel's percept taken by a thought that then was not asked for
// waits for the next one, not lost.
func TestStillKeepsQuietPercepts(t *testing.T) {
	body := &handyBody{only: []string{"speak_aloud", "skip_turn"}}
	var r *rig
	var once sync.Once
	body.during = func(context.Context, string) { once.Do(func() { r.see("s1", "a cat", time.Now().UTC(), "") }) }
	r = rowRig(t, 4, body, callsInTurn("speak_aloud", "skip_turn"), func(c *Config) { c.Quiet = map[string]bool{"sight": true} })
	r.hearNow("u1", "hello")
	r.quiet(1)
	r.hearNow("u2", "well?")
	r.quiet(2)
	if all, _ := json.Marshal(r.model.got()[1]["messages"]); !strings.Contains(string(all), "a cat") {
		t.Fatalf("lost: %s", all)
	}
}

// Under a policy that streams the mouth is withheld all the same: a second
// phrase is not handed on as it is written.
func TestStreamedInARow(t *testing.T) {
	model := &fakeStream{script: func(int) []step {
		return []step{callStart(0, "call_s", "speak_aloud", `{"text":"I'll take it out"}`, 0), done()}
	}}
	body := &handyBody{}
	r := newRigWith(t, func(c *Config) { c.ActsInRow, c.Recall = 4, 20 }, func(r *rig) {
		ms := httptest.NewServer(model)
		t.Cleanup(ms.Close)
		r.mind.SetPolicy(&Policy{Model: Model{URL: ms.URL + "/v1", Name: "brain"}, Stream: true})
		r.mind.Body = &Body{URL: body.url(t)}
	})
	r.hearNow("u1", "take my cake out at 13:08")
	eventually(t, "asked again", func() bool { return len(model.got()) == 2 })
	time.Sleep(300 * time.Millisecond)
	if len(model.got()) != 2 || body.did() != "speak_aloud" || strings.Contains(toolNames(model.got()[1]), Mouth) {
		t.Fatalf("asked %d times, did %s", len(model.got()), body.did())
	}
}

func TestSpecTakesActsInRow(t *testing.T) {
	h := NewHost(HostConfig{Prompt: "p"}, nil, nil)
	one := 1
	if b, err := h.Build("a", Spec{Senses: []string{"s"}, ActsInRow: 4}); err != nil || b.Cfg.ActsInRow != 4 {
		t.Fatalf("%+v %v", b.Cfg, err)
	}
	for _, bad := range []Spec{{Senses: []string{"s"}, ActsInRow: -1}, {Senses: []string{"s"}, ActsInRow: 2, Recall: &one}} {
		if _, err := h.Build("a", bad); err == nil {
			t.Errorf("%+v taken", bad)
		}
	}
}
