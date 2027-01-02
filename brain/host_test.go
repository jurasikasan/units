package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jurasikasan/units/shared/events"
)

func call(t *testing.T, method, url string, body any) (int, []byte) {
	t.Helper()
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		r = strings.NewReader(b)
	default:
		raw, _ := json.Marshal(b)
		r = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, url, r)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func startHost(t *testing.T, threads string) (*Host, string) {
	t.Helper()
	c := liveRedis(t)
	h := NewHost(HostConfig{ThreadsURL: threads, Prompt: "be a mind"}, c, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	h.Start(ctx)
	srv := httptest.NewServer(h.Handler("test"))
	t.Cleanup(func() { srv.Close(); cancel(); h.Stop() })
	return h, srv.URL
}

// A brain made through the API thinks its body's perception and acts
// through it; its policy changes alone, memory and all kept; with no policy
// it perceives and does not think, and the next policy has what waits; the same spec changes nothing, another
// makes it anew and it finds its memory again; DELETE lets it go.
func TestHostBrainAndItsPolicy(t *testing.T) {
	t.Parallel()
	threads := &fakeThreads{}
	ts := httptest.NewServer(threads)
	defer ts.Close()
	m1, m2 := &fakeModel{}, &fakeModel{}
	answer := func(k int) map[string]any {
		return map[string]any{"role": "assistant", "content": "thought",
			"tool_calls": []any{toolCall("call_"+uuid.NewString()[:8], "skip_turn", "{}")}}
	}
	m1.answer, m2.answer = answer, answer
	s1, s2 := httptest.NewServer(m1), httptest.NewServer(m2)
	defer s1.Close()
	defer s2.Close()
	body := &fakeBody{}
	bs := body.server(t)
	h, base := startHost(t, ts.URL)
	c := h.Redis
	c.Del(context.Background(), "brain_a_events")
	stream := "host_test_" + uuid.NewString()[:8]
	subject := uuid.MustParse("00000000-0000-0000-0000-0000000000c1")

	spec := Spec{Subject: subject.String(), Body: bs.URL, Senses: []string{stream}, Settle: "20ms",
		Policy: &PolicySpec{ModelURL: s1.URL + "/v1", Model: "one", Key: "secret"}}
	code, raw := call(t, http.MethodPut, base+"/brains/a", spec)
	var l Listed
	_ = json.Unmarshal(raw, &l)
	if code != http.StatusCreated || l.Subject != subject.String() || l.Policy == nil || l.Policy.Key != "" || l.Policy.Model != "one" {
		t.Fatalf("made: %d %s", code, raw)
	}
	first := h.Mind("a")

	hear := func(text string) {
		at := time.Now()
		publish(t, c, stream, "/bodies/a/hearing", "speechrecog.recognition-complete", map[string]any{
			"request_id": uuid.NewString(), "completion_cause": "success", "text": text, "input_type": "speech",
			"started_at": stamp(at), "ended_at": stamp(at.Add(100 * time.Millisecond))})
	}
	hear("hello")
	eventually(t, "the first policy thought and acted", func() bool { return len(m1.got()) == 1 && len(body.got()) == 1 })
	// Its passport on its own stream (UNIT-213).
	eventually(t, "brain.thought on brain_a_events", func() bool {
		es, _ := c.XRange(context.Background(), "brain_a_events", "-", "+").Result()
		return len(es) > 0 && es[len(es)-1].Values["ce_source"] == "/brains/a" && es[len(es)-1].Values["ce_type"] == TypeThought
	})

	// The policy alone changes: the next thought goes to the other model,
	// recalling what came before.
	if code, raw := call(t, http.MethodPut, base+"/brains/a/policy", PolicySpec{ModelURL: s2.URL + "/v1", Model: "two"}); code != http.StatusOK {
		t.Fatalf("policy: %d %s", code, raw)
	}
	if h.Mind("a") != first {
		t.Fatal("a policy change made the brain anew")
	}
	hear("are you there")
	eventually(t, "the second policy thought", func() bool { return len(m2.got()) == 1 })
	msgs := m2.got()[0]["messages"].([]any)
	if len(msgs) < 4 || len(m1.got()) != 1 {
		t.Fatalf("the second policy did not recall the first's thought: %d messages", len(msgs))
	}

	// Its acts_in_row alone changes: alive, told back, and refused as a spec's is.
	two := PolicySpec{ModelURL: s2.URL + "/v1", Model: "two"}
	for n, want := range map[int]int{-1: http.StatusBadRequest, 4: http.StatusOK} {
		two.ActsInRow = &n
		if code, raw := call(t, http.MethodPut, base+"/brains/a/policy", two); code != want ||
			code == http.StatusOK && !strings.Contains(string(raw), `"acts_in_row":4`) {
			t.Fatalf("acts_in_row %d: %d %s", n, code, raw)
		}
	}
	if h.Mind("a") != first || first.Counts.Withdrawn.Load() != 0 {
		t.Fatal("acts_in_row in the policy made the brain anew or withdrew a thought")
	}

	// No policy: perceived, not thought, not remembered yet.
	if code, raw := call(t, http.MethodPut, base+"/brains/a/policy", "null"); code != http.StatusOK || !strings.Contains(string(raw), `"policy":null`) {
		t.Fatalf("no policy: %d %s", code, raw)
	}
	// What the second thought writes is written after its act: wait for it to settle.
	eventually(t, "the second act", func() bool { return len(body.got()) == 2 })
	written := -1
	eventually(t, "memory settled", func() bool {
		n := len(threads.all())
		settled := n == written
		written = n
		time.Sleep(50 * time.Millisecond)
		return settled
	})
	hear("anyone?")
	eventually(t, "it waits", func() bool { return first.Buffered() == 1 })
	if len(m1.got())+len(m2.got()) != 2 || len(threads.all()) != written {
		t.Fatalf("thought or remembered with no policy: %d %d", len(m1.got())+len(m2.got()), len(threads.all()))
	}

	// The same spec changes nothing but the policy it names, which has what
	// waited.
	if code, _ := call(t, http.MethodPut, base+"/brains/a", spec); code != http.StatusOK || h.Mind("a") != first {
		t.Fatalf("same spec: %d", code)
	}
	if p := h.Mind("a").Policy(); p == nil || p.Model.Name != "one" {
		t.Fatalf("the spec's policy: %+v", p)
	}
	eventually(t, "the tail thought about", func() bool { return len(m1.got()) == 2 && len(body.got()) == 3 })
	// Another spec makes it anew; it finds its thread again by its subject.
	spec.Prompt = "be another mind"
	if code, _ := call(t, http.MethodPut, base+"/brains/a", spec); code != http.StatusOK || h.Mind("a") == first {
		t.Fatalf("another spec: %d", code)
	}
	hear("again")
	eventually(t, "the new brain thought", func() bool { return len(m1.got()) == 3 })
	if len(threads.opened) != 1 {
		t.Fatalf("threads opened: %v", threads.opened)
	}

	var all []Listed
	_, raw = call(t, http.MethodGet, base+"/brains", nil)
	if json.Unmarshal(raw, &all) != nil || len(all) != 1 || all[0].Spec.Prompt != "be another mind" || strings.Contains(string(raw), "secret") {
		t.Fatalf("list: %s", raw)
	}
	if code, raw := call(t, http.MethodGet, base+"/health", nil); code != http.StatusOK || !strings.Contains(string(raw), `"a":{"buffered"`) {
		t.Fatalf("health: %s", raw)
	}
	if code, _ := call(t, http.MethodDelete, base+"/brains/a", nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	for _, path := range []string{"/brains/a", "/brains/a/policy"} {
		if code, _ := call(t, http.MethodGet, base+path, nil); code != http.StatusNotFound {
			t.Fatalf("%s after delete: %d", path, code)
		}
	}
}

// A brain let go (UNIT-220) leaves no group behind on the streams it read,
// and its own stream expires after the retention; made again under the
// name, its stream is kept again. The env's brain keeps both; a retention
// of 0 keeps the stream for ever.
func TestLettingGoLeavesNoGroupAndARetention(t *testing.T) {
	t.Parallel()
	h, base := startHost(t, "http://127.0.0.1:1")
	c, bg := h.Redis, context.Background()
	set := func(retention time.Duration, def string) {
		h.mu.Lock()
		h.Cfg.StreamRetention, h.Default = retention, def
		h.mu.Unlock()
	}
	set(time.Hour, "")
	stream := "host_letgo_" + uuid.NewString()[:8]
	groups := func() []string {
		// raw: go-redis v8 does not read Redis 7's longer XINFO GROUPS answer
		gs, err := c.Do(bg, "XINFO", "GROUPS", stream).Slice()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, g := range gs {
			kv, _ := g.([]any)
			for i := 0; i+1 < len(kv); i += 2 {
				if kv[i] == "name" {
					out = append(out, kv[i+1].(string))
				}
			}
		}
		return out
	}
	ttl := func(name string) time.Duration { d, _ := c.PTTL(bg, StreamFor(name)).Result(); return d }
	put := func(name string) {
		t.Helper()
		if code, raw := call(t, http.MethodPut, base+"/brains/"+name, Spec{Senses: []string{stream}}); code != http.StatusCreated {
			t.Fatalf("put %s: %d %s", name, code, raw)
		}
	}
	del := func(name string) {
		t.Helper()
		if code, _ := call(t, http.MethodDelete, base+"/brains/"+name, nil); code != http.StatusNoContent {
			t.Fatalf("delete %s: %d", name, code)
		}
	}
	for _, n := range []string{"letgo", "forever", "env"} {
		c.Del(bg, StreamFor(n))
		// the brain's own stream, as its thoughts would have written it
		if err := (Outbox{Client: c, Stream: StreamFor(n), Source: SourceFor(n)}).Publish(bg, events.Event{Type: TypeThought}); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { c.Del(bg, stream, StreamFor("letgo"), StreamFor("forever"), StreamFor("env")) })

	put("letgo")
	if gs := groups(); len(gs) != 1 || gs[0] != "brain_letgo" {
		t.Fatalf("groups: %v", gs)
	}
	del("letgo")
	if gs := groups(); len(gs) != 0 {
		t.Fatalf("groups after letting go: %v", gs)
	}
	if d := ttl("letgo"); d <= 59*time.Minute || d > time.Hour {
		t.Fatalf("retention: %v", d)
	}
	put("letgo") // made again before the retention ends: its stream kept
	if d := ttl("letgo"); d != -1 {
		t.Fatalf("made again, its stream still expires: %v", d)
	}

	set(0, "")
	put("forever")
	del("forever")
	if d := ttl("forever"); d != -1 {
		t.Fatalf("retention 0 expires: %v", d)
	}

	set(time.Hour, "env")
	put("env")
	del("env")
	if gs := groups(); !slices.Contains(gs, "brain_env") || ttl("env") != -1 {
		t.Fatalf("the env's brain let go: groups %v, ttl %v", gs, ttl("env"))
	}
}

func TestHostRefusesASpec(t *testing.T) {
	t.Parallel()
	h, base := startHost(t, "http://127.0.0.1:1")
	good := PolicySpec{ModelURL: "http://m/v1", Model: "x"}
	for what, spec := range map[string]any{
		"nothing to read":     Spec{},
		"a bare body alone":   Spec{Body: "http://body:8080"},
		"body not a URL":      Spec{Body: "body_a", Senses: []string{"s"}},
		"subject not a uuid":  Spec{Subject: "x", Senses: []string{"s"}},
		"recall over 1000":    Spec{Senses: []string{"s"}, Recall: new(1001)},
		"settle not duration": Spec{Senses: []string{"s"}, Settle: "soon"},
		"gate not open":       Spec{Senses: []string{"s"}, Gate: "sight:ajar"},
		"tick not yes or no":  Spec{Senses: []string{"s"}, Tick: "hearing:quiet"},
		"policy no model":     Spec{Senses: []string{"s"}, Policy: &PolicySpec{ModelURL: "http://m/v1"}},
		"policy bad URL":      Spec{Senses: []string{"s"}, Policy: &PolicySpec{ModelURL: "m", Model: "x"}},
		"unknown field":       `{"senses": ["s"], "polcy": {}}`,
	} {
		if code, raw := call(t, http.MethodPut, base+"/brains/a", spec); code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", what, code, raw)
		}
	}
	if code, _ := call(t, http.MethodPut, base+"/brains/zz/policy", good); code != http.StatusNotFound {
		t.Fatalf("policy of no brain: %d", code)
	}
	if len(h.List(false)) != 0 {
		t.Fatal("refused, yet made")
	}
}

// A body at …/bodies/<name> gives its MCP and its stream.
func TestBuildFromABodyURL(t *testing.T) {
	t.Parallel()
	h := NewHost(HostConfig{}, nil, slog.Default())
	b, err := h.Build("a", Spec{Body: "http://bodies:8080/bodies/alice/"})
	if err != nil || b.BodyMCP != "http://bodies:8080/bodies/alice/mcp" || len(b.Senses) != 1 ||
		b.Senses[0] != "body_alice_events" || b.Group != "brain_a" || b.Cfg.Self != DerivedSubject("a") || b.Policy != nil {
		t.Fatalf("%+v %v", b, err)
	}
}

// UNIT-133: self is who the mind is, put before how a mind works — the
// host's prompt when the spec names none, the spec's when it does.
func TestSelfComesBeforeThePrompt(t *testing.T) {
	t.Parallel()
	h := NewHost(HostConfig{Prompt: "how a mind works"}, nil, slog.Default())
	for _, c := range []struct {
		spec Spec
		want string
	}{
		{Spec{Senses: []string{"s"}, Self: "You are Ann.\n"}, "You are Ann.\n\nhow a mind works"},
		{Spec{Senses: []string{"s"}, Self: "You are Ann.", Prompt: "think briefly"}, "You are Ann.\n\nthink briefly"},
		{Spec{Senses: []string{"s"}, Prompt: "think briefly"}, "think briefly"},
		{Spec{Senses: []string{"s"}}, "how a mind works"},
	} {
		b, err := h.Build("a", c.spec)
		if err != nil || b.Cfg.Prompt != c.want {
			t.Errorf("%+v: prompt %q, %v; want %q", c.spec, b.Cfg.Prompt, err, c.want)
		}
	}
}

func TestPolicyReframe(t *testing.T) {
	t.Parallel()
	p, err := BuildPolicy(&PolicySpec{ModelURL: "http://seat:8080/v1", Model: "bob", Reframe: true})
	if err != nil || !p.Reframe {
		t.Fatalf("%+v %v", p, err)
	}
	q := *p
	q.Reframe = false
	if !samePolicy(p, &q) {
		t.Fatal("a change of reframe alone ends the thought in flight")
	}
}
