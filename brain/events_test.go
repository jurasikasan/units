package brain

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jurasikasan/units/shared/events"
)

// published records what a mind would put on its stream.
type published struct {
	mu  sync.Mutex
	evs []events.Event
}

func (p *published) Publish(_ context.Context, e events.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.evs = append(p.evs, e)
	return nil
}

func (p *published) of(typ string) []events.Event {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []events.Event
	for _, e := range p.evs {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

// A thought's passport (UNIT-213): what started it, the model, its latency
// and tokens, the act by name and the traceparent sent with it, the thread
// and the entries written — after memory is written; no texts.
func TestBrainThoughtPublished(t *testing.T) {
	t.Parallel()
	body, out := &fakeBody{}, &published{}
	r := newRigWith(t, func(c *Config) { c.Quiet = map[string]bool{"sight": true} }, func(r *rig) {
		r.model.answer = func(int) map[string]any {
			return map[string]any{"role": "assistant", "content": "I greet them.",
				"tool_calls": []any{toolCall("call_1", "speak_aloud", `{"text":"hello"}`)}}
		}
		r.model.usage = map[string]any{"prompt_tokens": 120, "completion_tokens": 9, "total_tokens": 129}
		r.mind.Body = &Body{URL: body.server(t).URL}
		r.mind.Events = out
	})
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.see("look-1", "a person at the door", now.Add(-1200*time.Millisecond), "")
	r.hear("utt-1", "is anyone there?", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "brain.thought", func() bool { return len(out.of(TypeThought)) == 1 })

	e := out.of(TypeThought)[0]
	d := e.Data
	if e.Subject != self.String() || e.Traceparent == "" || d["traceparent"] != e.Traceparent {
		t.Fatalf("envelope: %+v", e)
	}
	if calls := body.got(); len(calls) != 1 || calls[0]["traceparent"] != e.Traceparent {
		t.Fatalf("the traceparent is not the act's: %v vs %s", calls, e.Traceparent)
	}
	if d["act"] != "speak_aloud" || d["model"] != "brain" || d["percepts"] != 2 || d["moments"] != 1 {
		t.Fatalf("data: %v", d)
	}
	if _, ok := d["model_ms"].(int64); !ok {
		t.Fatalf("model_ms: %v", d["model_ms"])
	}
	if u := d["usage"].(map[string]int64); u["prompt_tokens"] != 120 || u["completion_tokens"] != 9 || u["total_tokens"] != 129 {
		t.Fatalf("usage: %v", d["usage"])
	}
	refs := d["started_by"].([]map[string]any)
	if len(refs) != 2 || refs[0]["channel"] != "sight" || refs[0]["fired"] != false || refs[0]["type"] != "sightrecog.recognition-complete" ||
		refs[1]["channel"] != "hearing" || refs[1]["fired"] != true || refs[1]["ce_id"] == "" || refs[1]["ce_source"] != "/senses/hearing" {
		t.Fatalf("started_by: %v", refs)
	}
	if !d["span_start"].(time.Time).Equal(now.Add(-1200*time.Millisecond)) || !d["span_end"].(time.Time).Equal(now.Add(-500*time.Millisecond)) {
		t.Fatalf("span: %v %v", d["span_start"], d["span_end"])
	}
	// Memory first: the thread and every entry written, by id.
	es := r.threads.all()
	ids := d["entries"].([]string)
	if d["thread"] != r.threads.opened[0] || len(ids) != 4 || len(es) != 5 { // join, 2 percepts, the thought, the result
		t.Fatalf("thread %v, entries %v of %d", d["thread"], ids, len(es))
	}
	for i, id := range ids {
		if es[i+1]["id"] != id {
			t.Fatalf("entry %d: %v, not %s", i, es[i+1]["id"], id)
		}
	}
	for k, v := range d {
		if s, ok := v.(string); ok && strings.Contains(s, "anyone") {
			t.Fatalf("a text published in %s", k)
		}
	}
	if len(out.of(TypeNoThought)) != 0 {
		t.Fatal("a no-thought too")
	}
}

// A thought that did not happen (UNIT-213): the model failed; a policy
// change withdrew it after the model was asked — each a brain.no-thought
// with its reason, the model and, once asked, model_ms.
func TestBrainNoThoughtPublished(t *testing.T) {
	t.Parallel()
	out := &published{}
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	t.Cleanup(broken.Close)
	r := newRigWith(t, nil, func(r *rig) {
		r.mind.Events = out
		r.mind.SetPolicy(&Policy{Model: Model{URL: broken.URL + "/v1", Name: "broken"}})
	})
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.hear("utt-1", "hello?", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "model_error", func() bool { return len(out.of(TypeNoThought)) == 1 })
	d := out.of(TypeNoThought)[0].Data
	if d["reason"] != "model_error" || d["model"] != "broken" || d["usage"] != nil {
		t.Fatalf("data: %v", d)
	}
	if _, ok := d["model_ms"].(int64); !ok {
		t.Fatalf("model_ms: %v", d)
	}

	held := &fakeModel{hold: make(chan struct{})}
	hs := httptest.NewServer(held)
	t.Cleanup(hs.Close)
	r.mind.SetPolicy(&Policy{Model: Model{URL: hs.URL + "/v1", Name: "held"}})
	r.hear("utt-2", "anyone?", now, now.Add(500*time.Millisecond))
	eventually(t, "held", func() bool { return held.held.Load() == 1 })
	r.mind.SetPolicy(&Policy{Model: Model{URL: r.mind.Policy().Model.URL, Name: "next"}, Timeout: time.Second})
	eventually(t, "withdrawn", func() bool { return len(out.of(TypeNoThought)) == 2 })
	d = out.of(TypeNoThought)[1].Data
	if d["reason"] != "withdrawn" || d["model"] != "held" {
		t.Fatalf("data: %v", d)
	}
	if _, ok := d["model_ms"].(int64); !ok {
		t.Fatalf("model_ms: %v", d)
	}
	if len(out.of(TypeThought)) != 0 {
		t.Fatal("a thought published")
	}
}

// The brain's own stream (UNIT-213), on a real Redis: brain_<name>_events,
// ce_source /brains/<name>, the envelope of contracts/events.md.
func TestLiveOutbox(t *testing.T) {
	t.Parallel()
	c := liveRedis(t)
	stream := StreamFor("outbox-test")
	c.Del(context.Background(), stream)
	t.Cleanup(func() { c.Del(context.Background(), stream) })
	o := Outbox{Client: c, Stream: stream, Source: SourceFor("outbox-test")}
	if err := o.Publish(context.Background(), events.Event{Type: TypeThought, Subject: self.String(),
		Data: map[string]any{"model": "brain"}, Traceparent: newTraceparent()}); err != nil {
		t.Fatal(err)
	}
	got, err := c.XRange(context.Background(), "brain_outbox-test_events", "-", "+").Result()
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	v := got[0].Values
	if v["ce_source"] != "/brains/outbox-test" || v["ce_type"] != "brain.thought" || v["ce_subject"] != self.String() ||
		v["ce_traceparent"] == "" || v["data"] != `{"model":"brain"}` {
		t.Fatalf("entry: %v", v)
	}
}
