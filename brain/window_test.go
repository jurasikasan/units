package brain

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// UNIT-283: a recall that stands still between cuts.

func TestWindowFirst(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		w           Window
		last, first int64
	}{
		{Window{High: 20}, 0, 1}, {Window{High: 20}, 20, 1}, {Window{High: 20}, 21, 2}, {Window{High: 20}, 100, 81},
		{Window{High: 20, Low: 20}, 100, 81},
		{Window{High: 0}, 7, 8},
		{Window{High: 10, Low: 4}, 10, 1}, {Window{High: 10, Low: 4}, 11, 7}, {Window{High: 10, Low: 4}, 16, 7}, {Window{High: 10, Low: 4}, 17, 13},
	} {
		if got := c.w.First(c.last); got != c.first {
			t.Errorf("%+v of %d: %d, want %d", c.w, c.last, got, c.first)
		}
	}
	// However it grows: never more than high, never under low, and still
	// between cuts.
	w, cuts := Window{High: 50, Low: 20}, 0
	for last := int64(51); last < 1000; last++ {
		first := w.First(last)
		if n := last - first + 1; n > 50 || n < 20 {
			t.Fatalf("at %d: %d recalled", last, n)
		}
		if first != w.First(last-1) {
			cuts++
		}
	}
	if cuts != 32 { // 949 entries in steps of 30, the first at 51
		t.Fatalf("%d cuts", cuts)
	}
}

// messagesOf is a request's messages, each as its JSON.
func messagesOf(req map[string]any) []string {
	var out []string
	for _, m := range req["messages"].([]any) {
		raw, _ := json.Marshal(m)
		out = append(out, string(raw))
	}
	return out
}

func within(prefix, of []string) bool {
	return len(prefix) <= len(of) && reflect.DeepEqual(prefix, of[:len(prefix)])
}

// Between cuts each request begins as the last one did, up to what was then
// new; a cut parts no call from its answer; a brain made anew on the same
// thread goes on from the same start.
func TestTheRecallStandsStill(t *testing.T) {
	t.Parallel()
	marks := func(c *Config) { c.Recall, c.RecallLow = 14, 5 }
	setup := func(r *rig) {
		r.model.answer = func(k int) map[string]any {
			return map[string]any{"role": "assistant", "content": "so", "tool_calls": []any{toolCall("call_"+strconv.Itoa(k), "phone__read", `{"k":`+strconv.Itoa(k)+`}`)}}
		}
		r.mind.Body = &Body{URL: (&handyBody{}).url(t)}
	}
	r := newRigWith(t, marks, setup)
	talk := func(r *rig, n int, said string) {
		for i := 1; i <= n; i++ {
			r.hearNow(fmt.Sprint(said, i), fmt.Sprint(said, " ", i))
			eventually(t, "a thought remembered", func() bool { return len(r.log.lines("thought")) == i && r.mind.Counts.Acts.Load() == int64(i) })
			time.Sleep(30 * time.Millisecond) // its act's answer is written after it
		}
	}
	talk(r, 19, "word") // 58 entries: the next request is short of a cut
	reqs, cuts := r.model.got(), 0
	for i := range reqs {
		ms := messagesOf(reqs[i])
		if len(ms)-2 > 14 { // but the system prompt and the new moment
			t.Fatalf("request %d recalls %d", i, len(ms)-2)
		}
		if all := strings.Join(ms, ""); strings.Contains(all, "not remembered") || strings.Contains(all, "what came of an act") {
			t.Fatalf("request %d: a call parted from its answer: %s", i, all)
		}
		if i == 0 {
			continue
		}
		before := messagesOf(reqs[i-1])
		if !within(before[:len(before)-1], ms) {
			cuts++
		}
	}
	// 1 join and 3 entries a thought; a cut each 9 entries past the 14th.
	if cuts != 5 {
		t.Fatalf("%d cuts in 19 requests", cuts)
	}
	last := messagesOf(reqs[len(reqs)-1])

	again := newRigWith(t, marks, func(a *rig) {
		setup(a)
		a.mind.Memory = &Memory{URL: r.mind.Memory.URL, Self: self}
	})
	talk(again, 1, "anew")
	if ms := messagesOf(again.model.got()[0]); !within(last[:len(last)-1], ms) {
		t.Fatalf("made anew it begins elsewhere:\n%v\n%v", last, ms)
	}
	if l := again.log.lines("thought")[0]; l["recalled"].(float64) < 5 {
		t.Fatalf("the log: %v", l)
	}
}

// The tokens a provider took from its cache are in the log line and the
// passport when it tells them, a 0 too, streamed or not; else in neither.
func TestCachedTokensTold(t *testing.T) {
	t.Parallel()
	for _, stream := range []bool{false, true} {
		for _, details := range []map[string]any{nil, {"cached_tokens": 0}, {"cached_tokens": 96}} {
			usage := map[string]any{"prompt_tokens": 120, "completion_tokens": 9, "total_tokens": 129}
			if details != nil {
				usage["prompt_tokens_details"] = details
			}
			out := &published{}
			r := newRigWith(t, nil, func(r *rig) {
				r.model.usage, r.mind.Events = usage, out
				if stream {
					raw, _ := json.Marshal(map[string]any{"id": "c", "object": "chat.completion.chunk", "choices": []any{}, "usage": usage})
					ms := httptest.NewServer(&fakeStream{script: func(int) []step { return []step{words("hm", 0), {string(raw), 0}} }})
					t.Cleanup(ms.Close)
					r.mind.SetPolicy(&Policy{Model: Model{URL: ms.URL + "/v1", Name: "brain"}, Stream: true})
				}
			})
			r.hearNow("u1", "hello")
			eventually(t, "the passport", func() bool { return len(out.of(TypeThought)) == 1 })
			line := r.log.lines("thought")[0]
			told, ok := out.of(TypeThought)[0].Data["usage"].(map[string]int64)["cached_tokens"]
			if line["prompt_tokens"] != 120.0 {
				t.Fatalf("stream %v: the log: %v", stream, line)
			}
			if details == nil {
				if _, logged := line["cached_tokens"]; ok || logged {
					t.Fatalf("stream %v: told though the provider did not: %v", stream, line)
				}
				continue
			}
			want := details["cached_tokens"].(int)
			if !ok || told != int64(want) || line["cached_tokens"] != float64(want) {
				t.Fatalf("stream %v: %v, want %d; the log: %v", stream, told, want, line)
			}
		}
	}
}

func TestSpecTakesRecallLow(t *testing.T) {
	t.Parallel()
	h := NewHost(HostConfig{Prompt: "p"}, nil, nil)
	hundred := 100
	if b, err := h.Build("a", Spec{Senses: []string{"s"}, Recall: &hundred, RecallLow: 40}); err != nil || b.Cfg.Window() != (Window{100, 40}) {
		t.Fatalf("%+v %v", b.Cfg, err)
	}
	if b, err := h.Build("a", Spec{Senses: []string{"s"}}); err != nil || b.Cfg.Window() != (Window{DefaultRecall, 0}) {
		t.Fatalf("the default: %+v %v", b.Cfg, err)
	}
	for _, bad := range []Spec{{Recall: &hundred, RecallLow: 101}, {RecallLow: -1}, {RecallLow: 1, ActsInRow: 2}} {
		bad.Senses = []string{"s"}
		if _, err := h.Build("a", bad); err == nil {
			t.Errorf("%+v taken", bad)
		}
	}
}
