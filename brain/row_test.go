package brain

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	// answer, when set, is what each act answers.
	answer func(tool string) string
	// only, when set, is the tools it has.
	only []string
	// yields are those of them that say they give way.
	yields []string
	// srv is the body's MCP once it has a URL: tools may come and go.
	srv *mcp.Server
	// gone: it does not answer.
	gone atomic.Bool
	// now, when set, is what its resource body://now reads.
	now atomic.Pointer[string]
}

func (f *handyBody) says(now string) { f.now.Store(&now) }

func (f *handyBody) url(t *testing.T) string {
	srv := mcp.NewServer(&mcp.Implementation{Name: "body", Version: "0"}, nil)
	f.srv = srv
	names := f.only
	if names == nil {
		names = []string{"speak_aloud", "skip_turn", "phone__read", "phone__send", "phone__set_alarm", "look_around", "pick_up"}
	}
	f.gets(names...)
	if f.now.Load() != nil {
		srv.AddResource(&mcp.Resource{URI: nowURI, Name: "now"}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: nowURI, Text: *f.now.Load()}}}, nil
		})
	}
	door := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, PropagateRequestCancellation: true})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.gone.Load() {
			http.Error(w, "gone", http.StatusServiceUnavailable)
			return
		}
		door.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s.URL + "/bodies/ann"
}

// gets gives it tools.
func (f *handyBody) gets(names ...string) {
	for _, name := range names {
		var meta mcp.Meta
		if slices.Contains(f.yields, name) {
			meta = mcp.Meta{GivesWay: true}
		}
		f.srv.AddTool(&mcp.Tool{Meta: meta, Name: name, InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				f.mu.Lock()
				f.calls = append(f.calls, name)
				f.mu.Unlock()
				if f.during != nil {
					f.during(ctx, name)
				}
				out := `{"done":"` + name + `"}`
				if f.answer != nil {
					out = f.answer(name)
				}
				if name == Mouth && f.cut {
					out = `{"spoken":"I'll","completion_cause":"barge-in"}`
				}
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: out}}}, nil
			})
	}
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	body := &handyBody{}
	r := rowRig(t, 3, body, callsInTurn("look_around", "phone__read", "phone__send", "look_around", "phone__read", "phone__send"),
		func(c *Config) { c.MaxWait = 100 * time.Millisecond })
	r.see("s1", "a cat", time.Now().UTC(), "")
	r.quiet(3)
	if c := r.mind.Counts.Snapshot(); c["rows_bounded"] != 1 || c["went_on"] != 2 || c["acts"] != 3 {
		t.Fatalf("counts: %v", c)
	}
	r.see("s2", "a dog", time.Now().UTC(), "")
	r.quiet(6)
}

// What its own act brings (a new scene after each look around) starts a
// thought as ever, and does not begin the count anew: once at the bound, one
// thought a percept and no more.
func TestWhatItsOwnActBringsDoesNotResetTheBound(t *testing.T) {
	t.Parallel()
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
	r.see("s0", "a cat", time.Now().UTC(), "")
	r.quiet(7) // the cat, then the six scenes; the seventh look brings nothing
	c := r.mind.Counts.Snapshot()
	if c["went_on"] != 0 || c["rows_bounded"] != 5 {
		t.Fatalf("counts: %v", c)
	}
}

// What an act may have brought about, by when it began, what it is and who
// tells it (UNIT-278).
func TestWhatAnActBrings(t *testing.T) {
	t.Parallel()
	at := time.Now().Truncate(time.Millisecond).Add(700 * time.Microsecond)
	const soon, late = 1500 * time.Millisecond, 5 * time.Second // the act takes 1 s, max wait is 3 s
	voice := Percept{Channel: "hearing", InputType: "speech", From: "3735928559"}
	named := Percept{Channel: "hearing", InputType: "speech", From: "urn:body:mira:"}
	phone := Percept{Channel: "sight", InputType: "description", From: "urn:thing:phone:", IsState: true}
	lying := Percept{Channel: "sight", InputType: "description", From: "urn:thing:phone:", IsState: true, Visit: `"v1"`}
	scene := Percept{Channel: "sight", InputType: "description", From: "urn:space:hall:fire:", IsState: true, Visit: `"v1"`}
	bard := Percept{Channel: "hearing", InputType: "speech", From: "urn:space:hall:bard:", IsState: true, Visit: `"v1"`}
	refusal := Percept{Channel: "sight", InputType: "description", From: "urn:space:hall:"}
	left := Percept{Channel: "sight", InputType: "description", From: "urn:body:mira:"}
	for _, c := range []struct {
		what, tool string
		p          Percept
		after      time.Duration
		want       brought
	}{
		{"a message on the phone after a refused act", "pick_up", phone, soon, notBrought},
		{"a message while it speaks", Mouth, phone, 500 * time.Millisecond, notBrought},
		{"a message after an act through another thing", "key__turn", phone, soon, notBrought},
		{"the phone after an act through it", "phone__send", phone, soon, maybeBrought},
		{"the phone long after it", "phone__send", phone, late, notBrought},
		{"the phone lying there, looked at", "look_around", lying, soon, surelyBrought},
		{"the phone lying there, dropped", "drop", lying, soon, surelyBrought},
		{"the scene looked at", "look_around", scene, soon, surelyBrought},
		{"the scene looked at, stamped to the millisecond", "look_around", scene, at.Truncate(time.Millisecond).Sub(at), surelyBrought},
		{"what the bard sings, listened to", "look_around", bard, soon, surelyBrought},
		{"the scene after an act through a thing", "lamp__toggle", scene, soon, maybeBrought},
		{"a refusal", "pick_up", refusal, soon, surelyBrought},
		{"a refusal, late", "pick_up", refusal, late, notBrought},
		{"a voice after a look", "look_around", voice, soon, notBrought},
		{"a named voice after a look", "look_around", named, soon, notBrought},
		{"a voice while it speaks", Mouth, voice, 500 * time.Millisecond, maybeBrought},
		{"a named voice while it speaks", Mouth, named, 500 * time.Millisecond, maybeBrought},
		{"a voice after it spoke", Mouth, voice, 1100 * time.Millisecond, notBrought},
		{"a voice before", Mouth, voice, -time.Second, notBrought},
		{"somebody leaves", "look_around", left, soon, maybeBrought},
	} {
		m := &Mind{Cfg: Config{MaxWait: 3 * time.Second}}
		m.row.done = []*doneAct{{start: at, end: at.Add(time.Second), tool: c.tool}}
		c.p.Started = at.Add(c.after)
		if got := m.brought(c.p); got != c.want {
			t.Errorf("%s: %d, want %d", c.what, got, c.want)
		}
	}
}

// What may be either begins the count anew once a source, until something is
// news for certain; a scene that comes late, after another act, is still the
// first act's.
func TestWhatBeginsTheCount(t *testing.T) {
	t.Parallel()
	at := time.Now()
	m := &Mind{Cfg: Config{MaxWait: 3 * time.Second, Quiet: map[string]bool{"smell": true}}}
	m.row.done = []*doneAct{
		{start: at, end: at.Add(time.Second), tool: "look_around"},
		{start: at.Add(2 * time.Second), end: at.Add(3 * time.Second), tool: "phone__send"},
	}
	p := func(from string, after time.Duration, state bool) Percept {
		return Percept{Channel: "sight", From: from, Started: at.Add(after), IsState: state}
	}
	screen := p("urn:thing:phone:", 4*time.Second, true)
	for i, c := range []struct {
		ps   []Percept
		want bool
	}{
		{[]Percept{p("urn:space:hall:fire:", 1500*time.Millisecond, true)}, false},
		{[]Percept{{Channel: "smell", Started: at.Add(time.Hour)}}, false},
		{[]Percept{screen}, true},
		{[]Percept{screen}, false},
		{[]Percept{p("urn:space:hall:fire:", 1500*time.Millisecond, true), p("urn:space:hall:", time.Minute, false)}, true},
		{[]Percept{screen}, true},
		{nil, false},
	} {
		if got := m.begins(c.ps); got != c.want {
			t.Errorf("%d: %v, want %v", i, got, c.want)
		}
	}
}

// Run 24 of the lab: at the bound with a refused act, a stranger's message on
// the phone in hand comes within max wait of it, and is read and answered.
func TestAMessageAtTheBoundIsAnswered(t *testing.T) {
	t.Parallel()
	body := &handyBody{}
	r := rowRig(t, 2, body, callsInTurn("look_around", "pick_up", "phone__read", "phone__send", "skip_turn"), nil)
	r.see("s0", "a cat", time.Now().UTC(), "")
	r.quiet(2)
	now := time.Now().UTC()
	r.send("/senses/sight", "sightrecog.recognition-complete", map[string]any{
		"request_id": "s1", "input_type": "description", "is_state": true, "source": "urn:thing:phone:",
		"text": "Anna: where are you?", "started_at": stamp(now), "ended_at": stamp(now)})
	r.quiet(4)
	if body.did() != "look_around pick_up phone__read phone__send" {
		t.Fatalf("did: %s", body.did())
	}
}

// The same act answered the same with nothing perceived between ends the row;
// with another answer, or other arguments, it goes on to the bound.
func TestTheSameActAnsweredTheSameEndsTheRow(t *testing.T) {
	t.Parallel()
	body := &handyBody{}
	r := rowRig(t, 6, body, callsInTurn("phone__set_alarm", "look_around"), nil)
	r.see("s1", "a cat", time.Now().UTC(), "")
	r.quiet(3)
	if c := r.mind.Counts.Snapshot(); c["rows_repeated"] != 1 || c["rows_bounded"] != 0 ||
		len(r.log.lines("still: the same act answered the same, waiting for a percept")) != 1 {
		t.Fatalf("counts: %v", c)
	}
	r.see("s2", "a dog", time.Now().UTC(), "")
	r.quiet(5)

	n := 0
	other := &handyBody{answer: func(string) string { n++; return strconv.Itoa(n) }}
	r = rowRig(t, 4, other, callsInTurn("look_around"), nil)
	r.see("s1", "a cat", time.Now().UTC(), "")
	r.quiet(4)
	if c := r.mind.Counts.Snapshot(); c["rows_repeated"] != 0 || c["rows_bounded"] != 1 {
		t.Fatalf("other answers: %v", c)
	}
}

func TestSameAct(t *testing.T) {
	t.Parallel()
	a := Act{Name: "x", Args: json.RawMessage(`{"a":1,"b":2}`), Result: "r"}
	same, args, result, failed := a, a, a, a
	same.Args = json.RawMessage(`{ "b": 2, "a": 1 }`)
	args.Args, result.Result, failed.IsError = json.RawMessage(`{"a":1}`), "s", true
	if !sameAct(&a, &same) || sameAct(&a, &args) || sameAct(&a, &result) || sameAct(&a, &failed) {
		t.Fatal("what makes two acts the same")
	}
}

// The policy's acts_in_row goes over the spec's, both ways, alive, and does
// not end the thought in flight.
func TestThePolicysActsInRow(t *testing.T) {
	t.Parallel()
	body := &handyBody{}
	r := rowRig(t, 1, body, func(k int) map[string]any {
		return callsInTurn([]string{"phone__read", "phone__send", "look_around"}[(k-1)%3])(k)
	}, func(c *Config) { c.MaxWait = 100 * time.Millisecond })
	set := func(n *int) {
		p := *r.mind.Policy()
		p.ActsInRow = n
		r.mind.SetPolicy(&p)
	}
	three, one := 3, 1
	set(&three)
	r.see("s1", "cat 1", time.Now().UTC(), "")
	r.quiet(3)
	set(&one)
	r.see("s2", "cat 2", time.Now().UTC(), "")
	r.quiet(4)
	set(nil) // the spec's, 1
	r.see("s3", "cat 3", time.Now().UTC(), "")
	r.quiet(5)
	set(&three)
	r.see("s4", "cat 4", time.Now().UTC(), "")
	r.quiet(8)
	if c := r.mind.Counts.Snapshot(); c["withdrawn"] != 0 || c["went_on"] != 4 {
		t.Fatalf("counts: %v", c)
	}
}

// Turned off with an act's answer waiting: the row is let go, nothing is asked.
func TestTurnedOffMidRow(t *testing.T) {
	t.Parallel()
	body := &handyBody{}
	r := rowRig(t, 4, body, callsInTurn("phone__read", "phone__send"), func(c *Config) { c.Settle = 300 * time.Millisecond })
	r.hearNow("u1", "hm")
	eventually(t, "the first act", func() bool { return r.mind.Counts.Acts.Load() == 1 })
	p, one := *r.mind.Policy(), 1
	p.ActsInRow = &one
	r.mind.SetPolicy(&p)
	r.quiet(1)
}

// What is perceived during the act is in the next thought, after its answer,
// and that thought is an ordinary one, mouth and all.
func TestAPerceptMeanwhileIsInTheNextThought(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	body := &handyBody{cut: true}
	r := rowRig(t, 4, body, callsInTurn("speak_aloud"), nil)
	r.hearNow("u1", "hello")
	r.quiet(1)
}

// An input at interrupt cancels an act in the middle of a row, and the row
// ends there; what was said starts the next thought.
func TestAnInterruptEndsTheRow(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	h := NewHost(HostConfig{Prompt: "p"}, nil, nil)
	one := 1
	if b, err := h.Build("a", Spec{Senses: []string{"s"}, ActsInRow: 4}); err != nil || b.Cfg.ActsInRow != 4 {
		t.Fatalf("%+v %v", b.Cfg, err)
	}
	policy := func(n int) *PolicySpec { return &PolicySpec{ModelURL: "http://m/v1", Model: "x", ActsInRow: &n} }
	if b, err := h.Build("a", Spec{Senses: []string{"s"}, ActsInRow: 4, Policy: policy(0)}); err != nil || *b.Policy.ActsInRow != 0 {
		t.Fatalf("the policy's: %+v %v", b.Policy, err)
	}
	for _, bad := range []Spec{{Senses: []string{"s"}, ActsInRow: -1}, {Senses: []string{"s"}, ActsInRow: 2, Recall: &one},
		{Senses: []string{"s"}, Policy: policy(-1)}, {Senses: []string{"s"}, Policy: policy(2), Recall: &one}} {
		if _, err := h.Build("a", bad); err == nil {
			t.Errorf("%+v taken", bad)
		}
	}
}

// While somebody waits for an answer, the same act answered the same does not
// end the row but brings its last act on; spoken or skipped, a row is as ever.
func TestWhoSpokeIsAnsweredBeforeTheRowEnds(t *testing.T) {
	t.Parallel()
	const all = "look_around phone__read phone__send phone__set_alarm pick_up skip_turn speak_aloud"
	for _, c := range []struct {
		name        string
		calls       []string
		did, offers string // what was done, and what the last request offered
		asked       int
	}{
		{"repeats itself", []string{"look_around", "look_around", "speak_aloud"}, "look_around look_around speak_aloud", "skip_turn speak_aloud", 3},
		{"skips its turn", []string{"look_around", "skip_turn"}, "look_around skip_turn", all, 2},
		{"has spoken", []string{"speak_aloud", "look_around", "phone__read", "phone__send", "pick_up"},
			"speak_aloud look_around phone__read phone__send", strings.TrimSuffix(all, " speak_aloud"), 4},
		{"calls what it is not offered, twice", []string{"look_around", "phone__read", "phone__send", "pick_up"},
			"look_around phone__read phone__send", "skip_turn speak_aloud", 5},
	} {
		t.Run(c.name, func(t *testing.T) {
			body := &handyBody{}
			r := rowRig(t, 4, body, callsInTurn(c.calls...), nil)
			r.hearNow("u1", "is it a man's or a woman's?")
			r.quiet(c.asked)
			if body.did() != c.did || toolNames(r.model.got()[c.asked-1]) != c.offers {
				t.Fatalf("did %s, offered last %s", body.did(), toolNames(r.model.got()[c.asked-1]))
			}
		})
	}
}

// A call that the last act is not offered is refused as a tool refuses, and the
// model asked once more, streamed or not; the refused call is not remembered,
// and both requests are paid for.
func TestTheLastActIsAskedOnceMore(t *testing.T) {
	t.Parallel()
	r := rowRig(t, 2, &handyBody{}, callsInTurn("look_around", "pick_up", "speak_aloud"), nil)
	r.model.usage = map[string]any{"prompt_tokens": 10, "completion_tokens": 1, "total_tokens": 11}
	r.hearNow("u1", "is it a man's or a woman's?")
	r.quiet(3)
	msgs := r.model.got()[2]["messages"].([]any)
	call, answer := msgs[len(msgs)-2].(map[string]any), msgs[len(msgs)-1].(map[string]any)
	if fn := call["tool_calls"].([]any)[0].(map[string]any); fn["id"] != "call_2" || fn["function"].(map[string]any)["name"] != "pick_up" ||
		answer["role"] != "tool" || answer["tool_call_id"] != "call_2" || !strings.HasPrefix(textOf(answer), "error: pick_up was not done") {
		t.Fatalf("refused with %v, %v", call, answer)
	}
	if kept := strings.Join(r.kept(), "\n"); strings.Contains(kept, "pick_up") || !strings.Contains(kept, "call speak_aloud") {
		t.Fatalf("remembered: %s", kept)
	}
	if l := r.log.lines("thought"); len(l) != 2 || l[1]["prompt_tokens"] != 20.0 || l[1]["row"] != 2.0 {
		t.Fatalf("the thought: %v", l)
	}
	if c := r.mind.Counts.Snapshot(); c["ignored_calls"] != 1 || c["thoughts"] != 2 || c["acts"] != 2 {
		t.Fatalf("counts: %v", c)
	}

	model := &fakeStream{script: func(k int) []step {
		name := []string{"look_around", "pick_up", "speak_aloud"}[min(k, 3)-1]
		return []step{callStart(0, "call_"+strconv.Itoa(k), name, `{"text":"By the pelvis"}`, 0), done()}
	}}
	body := &handyBody{}
	r = newRigWith(t, func(c *Config) { c.ActsInRow, c.Recall = 2, 20 }, func(r *rig) {
		ms := httptest.NewServer(model)
		t.Cleanup(ms.Close)
		r.mind.SetPolicy(&Policy{Model: Model{URL: ms.URL + "/v1", Name: "brain"}, Stream: true})
		r.mind.Body = &Body{URL: body.url(t)}
	})
	r.hearNow("u1", "is it a man's or a woman's?")
	eventually(t, "spoken", func() bool { return strings.HasPrefix(body.did(), "look_around speak_aloud") })
	if n := len(model.got()); n != 3 {
		t.Fatalf("streamed: asked %d times", n)
	}
}

// A body with no mouth cannot answer: its row is as any.
func TestSpokenToWithNoMouth(t *testing.T) {
	t.Parallel()
	body := &handyBody{only: []string{"look_around", "phone__read", "skip_turn"}}
	r := rowRig(t, 2, body, callsInTurn("look_around", "phone__read"), nil)
	r.hearNow("u1", "hello")
	r.quiet(2)
	if body.did() != "look_around phone__read" {
		t.Fatalf("did: %s", body.did())
	}
}

// What an act brings starts the last thought as well as its answer does, and a
// model that failed had no last act: who spoke is answered by the next.
func TestTheLastActIsStillOwed(t *testing.T) {
	t.Parallel()
	m := &Mind{Cfg: Config{MaxWait: time.Second}, Counts: &Counts{}, Log: slog.New(slog.DiscardHandler)}
	m.row = row{max: 2, acts: 1, owes: true, done: []*doneAct{{start: time.Now(), end: time.Now(), tool: "look_around"}}}
	scene := []Percept{{Channel: "sight", From: "urn:space:hall:", IsState: true, Started: time.Now().Add(10 * time.Millisecond)}}
	on := m.nextTurn(scene)
	if !on.last || on.from != nil {
		t.Fatalf("the last act: %+v", on)
	}
	failed := on
	failed.last = false // as think leaves it when the model failed
	m.rowAfter(failed, nil, false)
	if on = m.nextTurn(scene); !on.last {
		t.Fatal("the model failed, and nobody is owed an answer")
	}
	m.rowAfter(on, nil, false)
	if on = m.nextTurn(scene); on.last {
		t.Fatal("it had its last act")
	}
}
