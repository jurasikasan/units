package brain

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestAttentionLevels(t *testing.T) {
	t.Parallel()
	att, err := ParseAttention("hearing.speech:reframe, door:interrupt, sight:next, hearing.quality:interrupt")
	if err != nil {
		t.Fatal(err)
	}
	plain := &Policy{}
	reframes := &Policy{Reframe: true}
	seat := &Policy{Reframe: true, Seat: true}
	for _, c := range []struct {
		att           map[string]Level
		channel, kind string
		pol           *Policy
		want          Level
	}{
		{att, "hearing", "speech", plain, Reframe},
		{att, "hearing", "dtmf", plain, Next}, // hearing itself is not named
		{att, "hearing", "level", plain, Next},
		{att, "hearing", "quality", plain, Interrupt}, // a line type, named by its own key
		{att, "door", "", plain, Interrupt},
		{att, "door", "knock", plain, Interrupt},
		{att, "sight", "video", reframes, Next}, // named next stays next
		{att, "body", "", reframes, Reframe},    // not named: the policy reframes
		{att, "body", "", plain, Next},
		{nil, "hearing", "speech", reframes, Reframe}, // reframe: true, no attention: every channel
		{nil, "hearing", "level", reframes, Next},     // but no line type
		{nil, "hearing", "tones", reframes, Next},
		{nil, "hearing", "quality", reframes, Next},
		{map[string]Level{"hearing": Reframe}, "hearing", "level", plain, Next},
		{map[string]Level{"hearing": Reframe}, "hearing", "dtmf", plain, Reframe},
		{att, "hearing", "speech", seat, Next}, // a seat takes no reframe
		{nil, "door", "", seat, Next},
		{att, "door", "", seat, Interrupt}, // interrupt stays: it stops acts
	} {
		if got := levelOf(c.att, c.channel, c.kind, c.pol); got != c.want {
			t.Errorf("%v %s.%s %+v: %v, want %v", c.att, c.channel, c.kind, c.pol, got, c.want)
		}
	}
	for _, bad := range []string{"hearing:loud", ":reframe", "hearing.:reframe", "reframe"} {
		if _, err := ParseAttention(bad); err == nil {
			t.Errorf("%q taken", bad)
		}
	}
}

func TestTheJudge(t *testing.T) {
	t.Parallel()
	b, err := BuildBackchannel(&BackchannelSpec{Max: "700ms", Words: 2,
		List: map[string][]string{"ru": {"угу", "ага", "да", "так", "ну"}, "*": {"mhm"}}})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	said := func(text, lang string, d time.Duration) Percept {
		return Percept{Text: text, Language: lang, InputType: "speech", Started: at, Ended: at.Add(d)}
	}
	for _, c := range []struct {
		p    Percept
		want Verdict
	}{
		{said("угу", "ru", 300*time.Millisecond), BackchannelVerdict},
		{said("Угу.", "ru", 300*time.Millisecond), BackchannelVerdict},
		{said("ну да", "ru-RU", 600*time.Millisecond), BackchannelVerdict},
		{said("mhm", "en", 200*time.Millisecond), BackchannelVerdict}, // "*"
		{said("Кто это?", "ru", 500*time.Millisecond), Turn},
		{said("Нет", "ru", 300*time.Millisecond), Turn},
		{said("Да?", "ru", 300*time.Millisecond), Turn},
		{said("угу", "ru", 900*time.Millisecond), Turn}, // too long
		{said("ну да так", "ru", 600*time.Millisecond), Turn},
		{said("угу", "en", 300*time.Millisecond), Turn}, // not in en's list nor "*"
		{said("", "ru", 0), Turn},
		{Percept{Told: "dtmf: 1", InputType: "dtmf", Started: at, Ended: at}, Turn},
	} {
		if got := b.Judge(c.p, Doing{}); got != c.want {
			t.Errorf("%q %s %v: %v, want %v", c.p.Text, c.p.Language, c.p.Ended.Sub(c.p.Started), got, c.want)
		}
	}
	none, _ := BuildBackchannel(nil)
	if none.Judge(said("угу", "ru", 300*time.Millisecond), Doing{}) != Turn {
		t.Fatal("with no list, a backchannel")
	}
	if _, err := BuildBackchannel(&BackchannelSpec{Max: "soon"}); err == nil {
		t.Fatal("a bad max taken")
	}
}

func TestSpecTakesAttention(t *testing.T) {
	t.Parallel()
	h := NewHost(HostConfig{Prompt: "p"}, nil, nil)
	b, err := h.Build("a", Spec{Senses: []string{"s"}, Attention: "hearing.speech:reframe",
		Backchannel: &BackchannelSpec{List: map[string][]string{"ru": {"угу"}}}})
	if err != nil || b.Cfg.Attention["hearing.speech"] != Reframe || b.Cfg.Backchannel.Max != DefaultBackchannelMax ||
		!b.Cfg.Backchannel.List["ru"]["угу"] {
		t.Fatalf("%+v %v", b.Cfg, err)
	}
	if _, err := h.Build("a", Spec{Senses: []string{"s"}, Attention: "hearing:soon"}); err == nil {
		t.Fatal("a bad attention taken")
	}
	p, err := BuildPolicy(&PolicySpec{ModelURL: "http://seat:8080/v1", Model: "bob", Seat: true})
	if err != nil || !p.Seat {
		t.Fatalf("%+v %v", p, err)
	}
	if bc, err := ParseBackchannelEnv(`{"max":"500ms","words":1,"list":{"ru":["угу"]}}`); err != nil || bc.Max != "500ms" {
		t.Fatalf("%+v %v", bc, err)
	}
}

// attentionRig is a brain at hearing.speech:reframe with a backchannel
// list, a body, and a model that holds its first answer until let go.
func attentionRig(t *testing.T, body *fakeBody) *rig {
	bc, _ := BuildBackchannel(&BackchannelSpec{List: map[string][]string{"ru": {"угу", "ага", "да", "так", "ну"}}})
	return newRigWith(t, func(c *Config) {
		c.Attention = map[string]Level{"hearing.speech": Reframe}
		c.Backchannel = bc
		c.ModelTimeout = 30 * time.Second
	}, func(r *rig) {
		r.model.hold = make(chan struct{})
		r.model.answer = func(k int) map[string]any {
			return map[string]any{"role": "assistant", "content": "", "tool_calls": []any{
				toolCall("call_"+string(rune('0'+k)), "speak_aloud", `{"text":"answer `+string(rune('0'+k))+`"}`)}}
		}
		r.mind.Body = &Body{URL: body.server(t).URL}
	})
}

func (r *rig) speechStart(id string, at time.Time) {
	r.send("/senses/hearing", "speechrecog.start-of-input", map[string]any{
		"request_id": id, "input_type": "speech", "started_at": stamp(at)})
}

func (r *rig) said(id, text, lang string, start, end time.Time) {
	r.send("/senses/hearing", "speechrecog.recognition-complete", map[string]any{
		"request_id": id, "completion_cause": "success", "text": text, "input_type": "speech", "language": lang,
		"started_at": stamp(start), "ended_at": stamp(end)})
}

// heldAnswer brings a rig to a held thought whose answer is in: the first
// thought asked, their speech begins, the model answers.
func heldAnswer(t *testing.T, r *rig, body *fakeBody, now time.Time) {
	t.Helper()
	r.said("utt-1", "Алло?", "ru", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "the model asked", func() bool { return r.model.held.Load() == 1 })
	r.speechStart("utt-2", now)
	eventually(t, "the thought held", func() bool { return r.mind.Counts.Held.Load() == 1 })
	r.model.hold <- struct{}{} // the first answer comes, while they speak
	eventually(t, "the answer in", func() bool { return len(r.model.got()) == 1 })
	time.Sleep(200 * time.Millisecond)
	if n := len(body.got()); n != 0 {
		t.Fatalf("a held answer acted: %v", body.got())
	}
}

// UNIT-228: a speech onset during a thought holds it; its answer is kept
// and not acted; a short «угу» from the list releases it and it is acted,
// with held_ms in its passport; the «угу» stays for the next thought.
func TestABackchannelReleasesAHeldAnswer(t *testing.T) {
	t.Parallel()
	body := &fakeBody{}
	r := attentionRig(t, body)
	pub := &published{}
	r.mind.Events = pub
	now := time.Now().UTC().Truncate(time.Millisecond)
	heldAnswer(t, r, body, now)

	r.said("utt-2", "угу", "ru", now, now.Add(300*time.Millisecond))
	eventually(t, "the held answer acted", func() bool { return len(body.got()) >= 1 })
	if a := body.got()[0]["args"].(map[string]any)["text"]; a != "answer 1" {
		t.Fatalf("acted: %v", body.got())
	}
	close(r.model.hold)
	eventually(t, "the next thought, with the «угу»", func() bool { return len(r.model.got()) == 2 })
	if texts := strings.Join(userTexts(r.model.got()[1]), "\n"); !strings.Contains(texts, `"угу"`) {
		t.Fatalf("the next thought: %s", texts)
	}
	c := r.mind.Counts.Snapshot()
	if c["held"] != 1 || c["released"] != 1 || c["backchannels"] != 1 || c["reframed"] != 0 || c["thoughts"] < 1 {
		t.Fatalf("counts: %v", c)
	}
	eventually(t, "the passport", func() bool { return len(pub.of(TypeThought)) >= 1 })
	if ms, ok := pub.of(TypeThought)[0].Data["held_ms"].(int64); !ok || ms < 100 {
		t.Fatalf("held_ms: %v", pub.of(TypeThought)[0])
	}
	if l := r.log.lines("thought released: a backchannel, the answer goes on"); len(l) != 1 {
		t.Fatalf("log: %v", l)
	}
}

// UNIT-228: a short turn that is not a backchannel — «Кто это?», «Нет» —
// withdraws the held answer: nothing of it acted, and the next thought is
// framed at once with the old percepts and their words.
func TestATurnWithdrawsAHeldAnswer(t *testing.T) {
	t.Parallel()
	for _, words := range []string{"Кто это?", "Нет"} {
		t.Run(words, func(t *testing.T) {
			body := &fakeBody{}
			r := attentionRig(t, body)
			now := time.Now().UTC().Truncate(time.Millisecond)
			heldAnswer(t, r, body, now)

			r.said("utt-2", words, "ru", now, now.Add(400*time.Millisecond))
			close(r.model.hold)
			eventually(t, "the thought framed anew", func() bool { return len(r.model.got()) == 2 })
			texts := userTexts(r.model.got()[1])
			if len(texts) != 2 || !strings.HasSuffix(texts[0], `"Алло?"`) || !strings.HasSuffix(texts[1], `"`+words+`"`) {
				t.Fatalf("the next thought: %q", texts)
			}
			eventually(t, "its answer acted", func() bool { return len(body.got()) == 1 })
			time.Sleep(100 * time.Millisecond)
			if calls := body.got(); len(calls) != 1 || calls[0]["args"].(map[string]any)["text"] != "answer 2" {
				t.Fatalf("acted: %v", calls)
			}
			c := r.mind.Counts.Snapshot()
			if c["held"] != 1 || c["released"] != 0 || c["reframed"] != 1 || c["thoughts"] != 1 {
				t.Fatalf("counts: %v", c)
			}
			// Memory holds the withdrawn thought's percept once, with the next.
			eventually(t, "remembered", func() bool { return strings.Contains(memoryText(r), "answer 2") })
			if all := memoryText(r); strings.Count(all, "Алло?") != 1 {
				t.Fatalf("memory: %v", all)
			}
		})
	}
}

// UNIT-228: under hearing.speech:reframe a level's start and a quality
// line hold nothing: the answer is acted as it comes.
func TestLinesHoldNothing(t *testing.T) {
	t.Parallel()
	body := &fakeBody{}
	r := attentionRig(t, body)
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.said("utt-1", "Алло?", "ru", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "the model asked", func() bool { return r.model.held.Load() == 1 })
	r.send("/senses/hearing", "levelrecog.start-of-input", map[string]any{
		"request_id": "lvl-1", "input_type": "level", "finding": "silence", "started_at": stamp(now)})
	r.send("/senses/hearing", "qualityrecog.recognition-complete", map[string]any{
		"request_id": "q-1", "completion_cause": "success", "input_type": "quality", "expected": 150, "lost": 3,
		"started_at": stamp(now), "ended_at": stamp(now.Add(time.Second))})
	time.Sleep(100 * time.Millisecond)
	close(r.model.hold)
	eventually(t, "the answer acted", func() bool { return len(body.got()) >= 1 })
	if c := r.mind.Counts.Snapshot(); c["held"] != 0 || c["reframed"] != 0 {
		t.Fatalf("counts: %v", c)
	}
}

// slowBody is a body whose one tool, walk, goes on until it is cancelled;
// it records the MCP cancellation it gets.
type slowBody struct {
	walking   atomic.Int32
	cancelled atomic.Int32 // notifications/cancelled received
	stopped   atomic.Int32 // walks whose context ended
}

func (f *slowBody) server(t *testing.T) *httptest.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "body", Version: "0"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "walk", Description: "Walk on."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, map[string]any, error) {
			f.walking.Add(1)
			select {
			case <-ctx.Done():
				f.stopped.Add(1)
				return nil, nil, ctx.Err()
			case <-time.After(10 * time.Second):
				return nil, map[string]any{"walked": true}, nil
			}
		})
	srv.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "notifications/cancelled" {
				f.cancelled.Add(1)
			}
			return next(ctx, method, req)
		}
	})
	s := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil))
	t.Cleanup(s.Close)
	return s
}

// UNIT-228: an input at interrupt cancels the act in flight at once — the
// body gets MCP's cancellation — and the act is remembered as cancelled;
// the tick is free for what came.
func TestInterruptCancelsTheActInFlight(t *testing.T) {
	t.Parallel()
	body := &slowBody{}
	r := newRigWith(t, func(c *Config) {
		c.Attention = map[string]Level{"door": Interrupt}
	}, func(r *rig) {
		r.model.answer = func(k int) map[string]any {
			if k == 1 {
				return map[string]any{"role": "assistant", "content": "", "tool_calls": []any{toolCall("call_1", "walk", `{}`)}}
			}
			return map[string]any{"role": "assistant", "content": "the door!"}
		}
		r.mind.Body = &Body{URL: body.server(t).URL}
	})
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.said("utt-1", "go for a walk", "en", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "walking", func() bool { return body.walking.Load() == 1 })

	asked := time.Now()
	r.send("/senses/door", "doorrecog.recognition-complete", map[string]any{
		"request_id": "d-1", "completion_cause": "success", "text": "the door breaks in",
		"started_at": stamp(now), "ended_at": stamp(now)})
	eventually(t, "the act cancelled", func() bool { return len(r.log.lines("act")) == 1 })
	if took := time.Since(asked); took > 2*time.Second {
		t.Fatalf("cancelled after %v", took)
	}
	act := r.log.lines("act")[0]
	if act["interrupted"] != true || act["result"] != "cancelled" || act["tool"] != "walk" {
		t.Fatalf("act: %v", act)
	}
	eventually(t, "the body saw the cancel", func() bool { return body.cancelled.Load() == 1 && body.stopped.Load() == 1 })
	eventually(t, "the next thought, with the door", func() bool { return len(r.model.got()) == 2 })
	if texts := strings.Join(userTexts(r.model.got()[1]), "\n"); !strings.Contains(texts, "the door breaks in") {
		t.Fatalf("the next thought: %s", texts)
	}
	eventually(t, "remembered", func() bool {
		for _, e := range r.threads.all() {
			content, _ := e["content"].([]any)
			for _, b := range content {
				if b.(map[string]any)["type"] == "tool_result" && b.(map[string]any)["text"] == "cancelled" {
					return true
				}
			}
		}
		return false
	})
	if c := r.mind.Counts.Snapshot(); c["interrupted"] != 1 || c["act_errors"] != 0 || c["acts"] < 1 {
		t.Fatalf("counts: %v", c)
	}
}

// UNIT-228: at a seat a speech onset holds nothing, even at reframe.
func TestASeatIsNotHeld(t *testing.T) {
	t.Parallel()
	body := &fakeBody{}
	r := attentionRig(t, body)
	p := *r.mind.Policy()
	p.Seat = true
	r.mind.SetPolicy(&p)
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.said("utt-1", "Алло?", "ru", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "the model asked", func() bool { return r.model.held.Load() == 1 })
	r.speechStart("utt-2", now)
	time.Sleep(100 * time.Millisecond)
	close(r.model.hold)
	eventually(t, "the answer acted", func() bool { return len(body.got()) >= 1 })
	if c := r.mind.Counts.Snapshot(); c["held"] != 0 || c["reframed"] != 0 {
		t.Fatalf("counts: %v", c)
	}
}

// userTexts is the text parts of every user message of a request.
func userTexts(req map[string]any) []string {
	var out []string
	for _, m := range req["messages"].([]any) {
		msg := m.(map[string]any)
		if msg["role"] != "user" {
			continue
		}
		if parts, ok := msg["content"].([]any); ok {
			for _, p := range parts {
				out = append(out, p.(map[string]any)["text"].(string))
			}
		}
	}
	return out
}

// memoryText is every text of the rig's memory, the calls' args too.
func memoryText(r *rig) string {
	var lines []string
	for _, e := range r.threads.all() {
		content, _ := e["content"].([]any)
		for _, b := range content {
			blk := b.(map[string]any)
			if tx, _ := blk["text"].(string); tx != "" {
				lines = append(lines, tx)
			}
			if args, ok := blk["args"].(map[string]any); ok {
				if tx, _ := args["text"].(string); tx != "" {
					lines = append(lines, tx)
				}
			}
		}
	}
	return strings.Join(lines, "\n")
}
