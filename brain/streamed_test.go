package brain

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// UNIT-243: a streamed completion, speak_aloud's text handed to the body as
// the model writes it. The model is a fake door that streams a script of
// chunks; the body a fake that takes a phrase in pieces under _meta.phrase,
// as body's CONTRACT §2.3 says.

// step is one chunk of a scripted stream: its data, after a wait. "!" is a
// chunk that is not JSON: the stream fails there.
type step struct {
	data string
	wait time.Duration
}

type fakeStream struct {
	mu       sync.Mutex
	requests []map[string]any
	script   func(k int) []step
	// plain, when set, answers the k-th request with a whole JSON
	// completion, its message this, though a stream was asked for.
	plain    func(k int) map[string]any
	lastSent []time.Time // when the k-th stream's last chunk went out
	gone     atomic.Int32
}

func (f *fakeStream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	f.requests = append(f.requests, body)
	k := len(f.requests)
	f.mu.Unlock()
	if f.plain != nil {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": f.plain(k)}}})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	fl := w.(http.Flusher)
	var last time.Time
	for _, s := range f.script(k) {
		select {
		case <-r.Context().Done():
			f.gone.Add(1)
			return
		case <-time.After(s.wait):
		}
		_, _ = w.Write([]byte("data: " + s.data + "\n\n"))
		fl.Flush()
		last = time.Now()
	}
	f.mu.Lock()
	f.lastSent = append(f.lastSent, last)
	f.mu.Unlock()
	_, _ = w.Write([]byte("data: [DONE]\n\n"))
	fl.Flush()
}

func (f *fakeStream) got() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.requests...)
}

func chunk(delta map[string]any, finish string) string {
	c := map[string]any{"index": 0, "delta": delta}
	if finish != "" {
		c["finish_reason"] = finish
	}
	b, _ := json.Marshal(map[string]any{"id": "c", "object": "chat.completion.chunk", "created": 0, "model": "m", "choices": []any{c}})
	return string(b)
}

func words(s string, wait time.Duration) step {
	return step{chunk(map[string]any{"content": s}, ""), wait}
}

func callStart(i int, id, name, args string, wait time.Duration) step {
	return step{chunk(map[string]any{"tool_calls": []any{map[string]any{"index": i, "id": id, "type": "function",
		"function": map[string]any{"name": name, "arguments": args}}}}, ""), wait}
}

func callArgs(i int, args string, wait time.Duration) step {
	return step{chunk(map[string]any{"tool_calls": []any{map[string]any{"index": i, "function": map[string]any{"arguments": args}}}}, ""), wait}
}

func done() step { return step{chunk(map[string]any{}, "tool_calls"), 0} }

// piece is one call the fake body got.
type piece struct {
	text, id   string
	more, stop bool
	at         time.Time
}

// phraseBody takes speak_aloud whole or in pieces, and skip_turn. With
// bargeAfter, a phrase is cut once that many pieces of it came: that piece
// and every later one is answered barge-in.
type phraseBody struct {
	mu         sync.Mutex
	calls      []piece
	other      []string
	bargeAfter int
	phrases    map[string]*struct {
		text string
		n    int
		cut  bool
	}
}

func (f *phraseBody) server(t *testing.T) *httptest.Server {
	f.phrases = map[string]*struct {
		text string
		n    int
		cut  bool
	}{}
	srv := mcp.NewServer(&mcp.Implementation{Name: "body", Version: "0"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "speak_aloud", Description: "Say something aloud."},
		func(_ context.Context, req *mcp.CallToolRequest, in struct {
			Text string `json:"text" jsonschema:"the words to say"`
		}) (*mcp.CallToolResult, map[string]any, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			m, _ := req.Params.Meta["phrase"].(map[string]any)
			p := piece{text: in.Text, at: time.Now()}
			if m == nil {
				f.calls = append(f.calls, p)
				return nil, map[string]any{"spoken": in.Text, "completion_cause": "normal", "listeners": 1}, nil
			}
			p.id, _ = m["id"].(string)
			p.more, _ = m["more"].(bool)
			p.stop, _ = m["stop"].(bool)
			f.calls = append(f.calls, p)
			ph := f.phrases[p.id]
			if ph == nil {
				ph = &struct {
					text string
					n    int
					cut  bool
				}{}
				f.phrases[p.id] = ph
			}
			switch {
			case ph.cut:
				return nil, map[string]any{"spoken": "Добрый", "completion_cause": "barge-in", "listeners": 1}, nil
			case p.stop:
				return nil, map[string]any{"spoken": ph.text, "completion_cause": "cancelled", "listeners": 1}, nil
			}
			ph.text += in.Text
			ph.n++
			if f.bargeAfter > 0 && ph.n >= f.bargeAfter {
				ph.cut = true
				return nil, map[string]any{"spoken": "Добрый", "completion_cause": "barge-in", "listeners": 1}, nil
			}
			if p.more {
				return nil, map[string]any{"spoken": "", "listeners": 0, "open": true}, nil
			}
			return nil, map[string]any{"spoken": ph.text, "completion_cause": "normal", "listeners": 1}, nil
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "skip_turn", Description: "Do nothing this turn."},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, map[string]any, error) {
			f.mu.Lock()
			f.other = append(f.other, "skip_turn")
			f.mu.Unlock()
			return nil, map[string]any{"skipped": true}, nil
		})
	s := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	t.Cleanup(s.Close)
	return s
}

func (f *phraseBody) got() []piece {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]piece(nil), f.calls...)
}

func (f *phraseBody) others() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.other...)
}

// streamRig is a brain whose policy streams, at a phraseBody.
func streamRig(t *testing.T, model *fakeStream, body *phraseBody, tune func(*Config)) *rig {
	return newRigWith(t, tune, func(r *rig) {
		ms := httptest.NewServer(model)
		t.Cleanup(ms.Close)
		r.mind.SetPolicy(&Policy{Model: Model{URL: ms.URL + "/v1", Name: "brain"}, Images: true, ImagesBy: "policy", Stream: true})
		r.mind.Body = &Body{URL: body.server(t).URL}
	})
}

func joined(ps []piece) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.text)
	}
	return b.String()
}

// The last memory entry with a tool_call, and the tool_result after it.
func rememberedAct(t *testing.T, r *rig) (call, result map[string]any) {
	t.Helper()
	es := r.threads.all()
	for i, e := range es {
		content, _ := e["content"].([]any)
		for _, b := range content {
			blk := b.(map[string]any)
			if blk["type"] == "tool_call" {
				call = blk
			}
			if blk["type"] == "tool_result" && i > 0 {
				result = blk
			}
		}
	}
	return call, result
}

// Cases 1, 2, 7: words, then speak_aloud whose text is streamed in fragments
// that split an escape and a \u sequence. The words are not said; the text
// goes to the body in order, its first piece before the stream's last
// chunk; a key before text goes with the call, one after it is late. Memory
// keeps the call as the model wrote it and the result as the body said it;
// the passport has first_token_ms and first_spoken_ms.
func TestStreamedSpeechGoesOutAsItIsWritten(t *testing.T) {
	t.Parallel()
	model := &fakeStream{script: func(k int) []step {
		if k > 1 {
			return []step{words("thought", 0), done()}
		}
		ms := 80 * time.Millisecond
		return []step{
			words("I greet them. ", 0),
			callStart(0, "call_s", "speak_aloud", `{"voice":"x","text":"Добрый д`, ms),
			callArgs(0, `ень.\`, ms), callArgs(0, `n Ва`, ms), callArgs(0, `\u0`, ms),
			callArgs(0, `448 заказ готов.","mood":`, ms), callArgs(0, `"calm"}`, ms), done(),
		}
	}}
	body := &phraseBody{}
	r := streamRig(t, model, body, nil)
	pub := &published{}
	r.mind.Events = pub
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.hear("utt-1", "knock knock", now.Add(-time.Second), now.Add(-500*time.Millisecond))

	eventually(t, "the passport", func() bool { return len(pub.of(TypeThought)) == 1 })
	got := body.got()
	if joined(got) != "Добрый день.\n Ваш заказ готов." {
		t.Fatalf("said: %q (%+v)", joined(got), got)
	}
	if !got[0].more || got[0].id != "call_s" || got[len(got)-1].more || got[len(got)-1].stop {
		t.Fatalf("pieces: %+v", got)
	}
	model.mu.Lock()
	last := model.lastSent[0]
	model.mu.Unlock()
	if !got[0].at.Before(last) {
		t.Fatalf("the first piece at %v, the stream's last chunk at %v", got[0].at, last)
	}
	if req := model.got()[0]; req["stream"] != true {
		t.Fatalf("not streamed: %v", req["stream"])
	}
	call, result := rememberedAct(t, r)
	args, _ := call["args"].(map[string]any)
	if call["name"] != "speak_aloud" || args["text"] != "Добрый день.\n Ваш заказ готов." || args["voice"] != "x" || args["mood"] != "calm" {
		t.Fatalf("remembered call: %v", call)
	}
	if !strings.Contains(result["text"].(string), `"completion_cause":"normal"`) {
		t.Fatalf("remembered result: %v", result)
	}
	act := r.log.lines("act")
	if len(act) != 1 || act[0]["streamed"] != true || act[0]["late_args"] == nil {
		t.Fatalf("act log: %v", act)
	}
	if late := act[0]["late_args"].([]any); len(late) != 1 || late[0] != "mood" {
		t.Fatalf("late args: %v", late)
	}
	d := pub.of(TypeThought)[0].Data
	ft, ok1 := d["first_token_ms"].(int64)
	fs, ok2 := d["first_spoken_ms"].(int64)
	if !ok1 || !ok2 || fs < ft {
		t.Fatalf("passport: %v", d)
	}
	if c := r.mind.Counts.Snapshot(); c["acts"] != 1 || c["thoughts"] != 1 || c["model_errors"] != 0 {
		t.Fatalf("counts: %v", c)
	}
}

// Cases 3, 4 and arguments that cannot be read early: another first call is
// done whole at the end, the calls after the first are ignored and counted;
// speak_aloud whose arguments are not an object is not said, bad_arguments.
func TestStreamedOtherCalls(t *testing.T) {
	t.Parallel()
	model := &fakeStream{script: func(k int) []step {
		switch k {
		case 1:
			return []step{callStart(0, "c1", "skip_turn", `{`, 0), callArgs(0, `}`, 50*time.Millisecond),
				callStart(1, "c2", "speak_aloud", `{"text":"Hello there. `, 0), callArgs(1, `Bye."}`, 50*time.Millisecond), done()}
		case 2:
			return []step{callStart(0, "c3", "speak_aloud", `["Hello`, 0), callArgs(0, ` there."]`, 50*time.Millisecond), done()}
		}
		return []step{words("thought", 0), done()}
	}}
	body := &phraseBody{}
	r := streamRig(t, model, body, nil)
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.hear("utt-1", "knock knock", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "skip_turn done", func() bool { return len(body.others()) == 1 })
	r.hear("utt-2", "who?", now, now.Add(300*time.Millisecond))
	eventually(t, "the second act", func() bool { return len(r.log.lines("act")) == 2 })
	if got := body.got(); len(got) != 0 {
		t.Fatalf("said: %+v", got)
	}
	acts := r.log.lines("act")
	if acts[0]["tool"] != "skip_turn" || acts[0]["ignored_calls"] != float64(1) {
		t.Fatalf("first act: %v", acts[0])
	}
	if acts[1]["is_error"] != true || !strings.HasPrefix(acts[1]["result"].(string), "bad_arguments") {
		t.Fatalf("second act: %v", acts[1])
	}
	if c := r.mind.Counts.Snapshot(); c["ignored_calls"] != 1 {
		t.Fatalf("counts: %v", c)
	}
}

// Case 5: a stream that fails after its first piece — the phrase is closed
// with what was handed on, the act remembered, no retry; one that fails
// before any is a thought that did not happen, as today.
func TestStreamFailsMidway(t *testing.T) {
	t.Parallel()
	model := &fakeStream{script: func(k int) []step {
		return []step{callStart(0, "c1", "speak_aloud", `{"text":"Добрый день. Ваш`, 0), {"!", 100 * time.Millisecond}}
	}}
	body := &phraseBody{}
	r := streamRig(t, model, body, nil)
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.hear("utt-1", "knock knock", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "the act", func() bool { return len(r.log.lines("act")) == 1 })
	got := body.got()
	if joined(got) != "Добрый день. Ваш" || got[len(got)-1].more {
		t.Fatalf("said: %+v", got)
	}
	time.Sleep(300 * time.Millisecond)
	if n := len(model.got()); n != 1 {
		t.Fatalf("asked again: %d", n)
	}
	eventually(t, "remembered", func() bool { c, _ := rememberedAct(t, r); return c != nil })
	call, _ := rememberedAct(t, r)
	if call["args"].(map[string]any)["text"] != "Добрый день. Ваш" {
		t.Fatalf("remembered: %v", call)
	}
	if c := r.mind.Counts.Snapshot(); c["model_errors"] != 1 || c["thoughts"] != 1 || c["acts"] != 1 {
		t.Fatalf("counts: %v", c)
	}

	before := &fakeStream{script: func(int) []step { return []step{{"!", 0}} }}
	b2 := &phraseBody{}
	q := streamRig(t, before, b2, nil)
	q.hear("utt-1", "knock knock", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "a model error", func() bool { return q.mind.Counts.ModelErrors.Load() == 1 })
	if len(b2.got()) != 0 || q.mind.Counts.Thoughts.Load() != 0 {
		t.Fatalf("acted on a failed stream: %+v", b2.got())
	}
}

// Case 6: an onset before the first piece holds the thought, and a turn
// withdraws it — the stream is cancelled, nothing of it said; after the
// first piece an onset does not touch it; a barge-in told by the body
// stops the stream, and the act is what the body said.
func TestStreamedHoldAndCut(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Millisecond)
	t.Run("withdrawn before a word", func(t *testing.T) {
		model := &fakeStream{script: func(k int) []step {
			if k == 1 {
				return []step{words("hmm", 0), callStart(0, "c1", "speak_aloud", `{"text":"Answer one."}`, 600*time.Millisecond), done()}
			}
			return []step{callStart(0, "c2", "speak_aloud", `{"text":"Answer two."}`, 0), done()}
		}}
		body := &phraseBody{}
		r := streamRig(t, model, body, attentionTune)
		r.said("utt-1", "Алло?", "ru", now.Add(-time.Second), now.Add(-500*time.Millisecond))
		eventually(t, "the model asked", func() bool { return len(model.got()) == 1 })
		r.speechStart("utt-2", now)
		r.said("utt-2", "Кто это?", "ru", now, now.Add(300*time.Millisecond))
		eventually(t, "framed anew", func() bool { return len(model.got()) == 2 })
		eventually(t, "the second answer said", func() bool { return joined(body.got()) == "Answer two." })
		if c := r.mind.Counts.Snapshot(); c["reframed"] != 1 || c["held"] != 1 {
			t.Fatalf("counts: %v", c)
		}
	})
	t.Run("after a word it is an act", func(t *testing.T) {
		model := &fakeStream{script: func(k int) []step {
			return []step{callStart(0, "c1", "speak_aloud", `{"text":"Добрый день. `, 0),
				callArgs(0, `Как дела?"}`, 500*time.Millisecond), done()}
		}}
		body := &phraseBody{}
		r := streamRig(t, model, body, attentionTune)
		r.said("utt-1", "Алло?", "ru", now.Add(-time.Second), now.Add(-500*time.Millisecond))
		eventually(t, "a piece said", func() bool { return len(body.got()) == 1 })
		r.speechStart("utt-2", now)
		r.said("utt-2", "Кто это?", "ru", now, now.Add(300*time.Millisecond))
		// The next thought says it again at once: more may be there already.
		eventually(t, "the phrase closed", func() bool { return strings.HasPrefix(joined(body.got()), "Добрый день. Как дела?") })
		eventually(t, "the act", func() bool { return len(r.log.lines("act")) >= 1 })
		if c := r.mind.Counts.Snapshot(); c["reframed"] != 0 || c["held"] != 0 || c["acts"] < 1 {
			t.Fatalf("counts: %v", c)
		}
	})
	t.Run("a barge-in stops the stream", func(t *testing.T) {
		model := &fakeStream{script: func(k int) []step {
			if k > 1 {
				return []step{words("thought", 0), done()}
			}
			s := []step{callStart(0, "c1", "speak_aloud", `{"text":"Добрый день. `, 0)}
			for i := 0; i < 10; i++ {
				s = append(s, callArgs(0, "Ещё слово. ", 100*time.Millisecond))
			}
			return append(s, callArgs(0, `"}`, 0), done())
		}}
		body := &phraseBody{bargeAfter: 2}
		r := streamRig(t, model, body, nil)
		r.said("utt-1", "Алло?", "ru", now.Add(-time.Second), now.Add(-500*time.Millisecond))
		eventually(t, "the act", func() bool { return len(r.log.lines("act")) == 1 })
		eventually(t, "the stream let go", func() bool { return model.gone.Load() == 1 })
		act := r.log.lines("act")[0]
		if !strings.Contains(act["result"].(string), `"completion_cause":"barge-in"`) {
			t.Fatalf("act: %v", act)
		}
		if n := len(body.got()); n > 3 {
			t.Fatalf("fed on after the cut: %d pieces", n)
		}
		eventually(t, "remembered", func() bool { c, _ := rememberedAct(t, r); return c != nil })
		call, _ := rememberedAct(t, r)
		if text := call["args"].(map[string]any)["text"].(string); !strings.HasPrefix(text, "Добрый день. Ещё слово.") {
			t.Fatalf("remembered: %v", call)
		}
	})
}

func attentionTune(c *Config) {
	bc, _ := BuildBackchannel(&BackchannelSpec{List: map[string][]string{"ru": {"угу"}}})
	c.Attention = map[string]Level{"hearing.speech": Reframe}
	c.Backchannel = bc
}

// An interrupt cancels the phrase in flight: the body is told to stop it.
func TestStreamedInterrupt(t *testing.T) {
	t.Parallel()
	model := &fakeStream{script: func(k int) []step {
		if k > 1 {
			return []step{words("thought", 0), done()}
		}
		s := []step{callStart(0, "c1", "speak_aloud", `{"text":"Добрый день. `, 0)}
		for i := 0; i < 20; i++ {
			s = append(s, callArgs(0, "Ещё слово. ", 100*time.Millisecond))
		}
		return append(s, callArgs(0, `"}`, 0), done())
	}}
	body := &phraseBody{}
	r := streamRig(t, model, body, func(c *Config) { c.Attention = map[string]Level{"door": Interrupt} })
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.said("utt-1", "Алло?", "ru", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "a piece said", func() bool { return len(body.got()) >= 1 })
	r.send("/senses/door", "doorrecog.recognition-complete", map[string]any{
		"request_id": "d-1", "completion_cause": "success", "text": "the door breaks in",
		"started_at": stamp(now), "ended_at": stamp(now)})
	eventually(t, "the act", func() bool { return len(r.log.lines("act")) >= 1 }) // the next thought acts too
	act := r.log.lines("act")[0]
	got := body.got()
	stopped := false
	for _, p := range got {
		stopped = stopped || p.id == "c1" && p.stop
	}
	if act["interrupted"] != true || !stopped || !strings.Contains(act["result"].(string), "cancelled") {
		t.Fatalf("act %v, pieces %+v", act, got)
	}
}

// Case 8: a policy that does not stream, and a seat, ask as before; a door
// that answers a streamed request with a whole completion is read.
func TestNotStreamedAndAPlainAnswer(t *testing.T) {
	t.Parallel()
	if p, _ := BuildPolicy(&PolicySpec{ModelURL: "http://seat/v1", Model: "bob", Seat: true, Stream: true}); p.Stream {
		t.Fatal("a seat streams")
	}
	body := &fakeBody{}
	r := bodyRig(t, body, func(int) map[string]any {
		return map[string]any{"role": "assistant", "content": "", "tool_calls": []any{toolCall("c1", "speak_aloud", `{"text":"hi"}`)}}
	})
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.hear("utt-1", "knock knock", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "said", func() bool { return len(body.got()) == 1 })
	if _, ok := r.model.got()[0]["stream"]; ok {
		t.Fatalf("a policy that does not stream asked for one: %v", r.model.got()[0]["stream"])
	}

	plain := &fakeStream{plain: func(int) map[string]any {
		return map[string]any{"role": "assistant", "content": "", "tool_calls": []any{toolCall("c1", "speak_aloud", `{"text":"Hello whole."}`)}}
	}}
	pb := &phraseBody{}
	q := streamRig(t, plain, pb, nil)
	q.hear("utt-1", "knock knock", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "said whole", func() bool { return len(pb.got()) == 1 })
	if got := pb.got()[0]; got.text != "Hello whole." || got.id != "" {
		t.Fatalf("said: %+v", got)
	}
}
