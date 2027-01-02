package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
)

// UNIT-322: what the brain had not yet thought about when it was killed is
// there when it is back, and what it had answered is not answered again. The
// brain here is a process of its own, killed as a machine kills it.

// childSpec names the variable a brain process finds its host and spec in.
const childSpec = "BRAIN_TEST_CHILD"

type child struct {
	Redis, Threads, Name string
	Spec                 Spec
}

// TestBrainProcess is that process; run as a test it does nothing.
func TestBrainProcess(*testing.T) {
	raw := os.Getenv(childSpec)
	if raw == "" {
		return
	}
	var c child
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		panic(err)
	}
	h := NewHost(HostConfig{ThreadsURL: c.Threads, Prompt: "be a mind"}, redis.NewClient(&redis.Options{Addr: c.Redis}),
		slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	h.Start(context.Background())
	if _, _, err := h.Put(context.Background(), c.Name, c.Spec); err != nil {
		panic(err)
	}
	select {}
}

// life is a brain over its deaths: its stream, its memory, its body.
type life struct {
	t       *testing.T
	c       *redis.Client
	stream  string
	child   child
	threads *fakeThreads
	body    *handyBody
	kill    func()
}

func newLife(t *testing.T) *life {
	c := liveRedis(t)
	id := uuid.NewString()[:8]
	l := &life{t: t, c: c, stream: "restart_" + id, threads: &fakeThreads{}, body: &handyBody{}, kill: func() {}}
	ts := httptest.NewServer(l.threads)
	l.child = child{Redis: c.Options().Addr, Threads: ts.URL, Name: "restart-" + id,
		Spec: Spec{Body: l.body.url(t), Senses: []string{l.stream}, Settle: "20ms", ActsInRow: 4}}
	t.Cleanup(func() {
		l.kill()
		ts.Close()
		c.Del(context.Background(), l.stream, StreamFor(l.child.Name))
	})
	return l
}

// lives starts the brain, with a model behind it, nil for nobody.
func (l *life) lives(m *fakeModel, tune func(*Spec)) {
	l.t.Helper()
	l.kill()
	c := l.child
	if m != nil {
		srv := httptest.NewServer(m)
		l.t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
		c.Spec.Policy = &PolicySpec{ModelURL: srv.URL + "/v1", Model: "m", Images: no()}
	}
	if tune != nil {
		tune(&c.Spec)
	}
	raw, _ := json.Marshal(c)
	cmd := exec.Command(os.Args[0], "-test.run=^TestBrainProcess$")
	cmd.Env = append(os.Environ(), childSpec+"="+string(raw))
	log := &bytes.Buffer{}
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		l.t.Fatal(err)
	}
	l.kill = func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		l.kill = func() {}
		if l.t.Failed() {
			l.t.Logf("its log:\n%s", log)
		}
	}
	eventually(l.t, "it is up", func() bool { return l.c.Exists(context.Background(), l.stream).Val() == 1 })
}

func (l *life) hears(text string) {
	l.t.Helper()
	at := time.Now().UTC()
	publish(l.t, l.c, l.stream, "/bodies/ann/hearing", "speechrecog.recognition-complete", map[string]any{
		"request_id": text, "text": text, "input_type": "speech", "source": "urn:zone:hall:yurii:",
		"started_at": stamp(at), "ended_at": stamp(at)})
}

func (l *life) pending(n int64) {
	l.t.Helper()
	eventually(l.t, "pending", func() bool {
		p, err := l.c.XPending(context.Background(), l.stream, "brain_"+l.child.Name).Result()
		return err == nil && p.Count == n
	})
}

// memory is what its thread holds, in short.
func (l *life) memory() string { return strings.Join((&rig{threads: l.threads}).kept(), "\n") }

func (l *life) asked(m *fakeModel, n int) string {
	l.t.Helper()
	eventually(l.t, "asked", func() bool { return len(m.got()) >= n })
	return strings.Join(newLines(m.got()[n-1]), "\n")
}

// once: a phrase stands in what was told or remembered one time.
func (l *life) once(what, in, phrase string) {
	l.t.Helper()
	if n := strings.Count(in, phrase); n != 1 {
		l.t.Fatalf("%s has %q %d times:\n%s", what, phrase, n, in)
	}
}

func TestKilledBeforeTheThought(t *testing.T) {
	t.Parallel()
	l := newLife(t)
	l.lives(&fakeModel{}, func(s *Spec) { s.Settle, s.MaxWait = "1m", "1m" })
	l.hears("hello")
	l.pending(1)
	m := &fakeModel{answer: callsInTurn("speak_aloud", "skip_turn")}
	l.lives(m, nil)
	l.once("the request", l.asked(m, 1), "hello")
	l.pending(0)
}

// The stand-in for a model of 30 s is one that never answers.
func TestKilledWhileTheModelThinks(t *testing.T) {
	t.Parallel()
	l := newLife(t)
	slow := &fakeModel{hold: make(chan struct{})}
	l.lives(slow, nil)
	l.hears("hello")
	eventually(t, "the model thinks", func() bool { return slow.held.Load() == 1 })
	l.hears("are you there") // meanwhile
	l.pending(2)
	m := &fakeModel{answer: callsInTurn("speak_aloud", "skip_turn")}
	l.lives(m, nil)
	req := l.asked(m, 1)
	l.once("the request", req, "hello")
	l.once("the request", req, "are you there")
	l.pending(0)
	eventually(t, "remembered", func() bool { return strings.Contains(l.memory(), "answer {") })
	l.once("memory", l.memory(), "hello")

	// Answered, it is not answered again.
	last := &fakeModel{answer: callsInTurn("skip_turn")}
	l.lives(last, nil)
	l.hears("and now")
	l.once("the request", l.asked(last, 1), "and now")
	l.pending(0)
	eventually(t, "the turn skipped", func() bool { return strings.HasSuffix(l.body.did(), " skip_turn") })
	if said := strings.Count(l.body.did(), "speak_aloud"); said != 1 || len(last.got()) != 1 {
		t.Fatalf("done: %s; asked %d times", l.body.did(), len(last.got()))
	}
	l.once("the request", l.asked(last, 1), "hello")
}

// Killed while it speaks: what it heard and what it began to say are
// remembered, and it does not say it again.
func TestKilledInTheMiddleOfAnAct(t *testing.T) {
	t.Parallel()
	for _, streams := range []bool{false, true} {
		t.Run(map[bool]string{false: "whole", true: "streamed"}[streams], func(t *testing.T) {
			t.Parallel()
			killedSpeaking(t, streams)
		})
	}
}

func killedSpeaking(t *testing.T, streams bool) {
	l := newLife(t)
	speaks, over := make(chan struct{}, 8), make(chan struct{})
	defer close(over)
	l.body.during = func(_ context.Context, tool string) {
		if tool == Mouth {
			speaks <- struct{}{}
			<-over
		}
	}
	// A call that is streamed is remembered when it is whole.
	first, did := "call speak_aloud", "(did speak_aloud"
	if streams {
		first, did = `"hello"`, `"hello"`
	}
	srv := httptest.NewServer(&fakeStream{script: func(int) []step {
		return []step{callStart(0, "call_s", Mouth, `{"text":"Good day`, 0), callArgs(0, ` to you"}`, time.Minute)}
	}})
	defer func() { srv.CloseClientConnections(); srv.Close() }()
	l.lives(&fakeModel{answer: callsInTurn("speak_aloud")}, func(s *Spec) {
		if streams {
			s.Policy.ModelURL, s.Policy.Stream = srv.URL+"/v1", true
		}
	})
	l.hears("hello")
	<-speaks
	l.pending(0)
	eventually(t, "remembered", func() bool { return strings.Contains(l.memory(), first) })
	m := &fakeModel{answer: callsInTurn("skip_turn")}
	l.lives(m, nil)
	l.hears("go on")
	req := l.asked(m, 1)
	l.once("the request", req, `"hello"`)
	l.once("the request", req, did)
	l.pending(0)
	eventually(t, "it spoke once", func() bool { return l.body.did() == "speak_aloud skip_turn" })
}

// Killed after it looked around and before it answered who spoke: they are
// answered, and what they said is neither told nor remembered twice. A person
// who lives there from then on has it once too.
func TestKilledBeforeWhoSpokeIsAnswered(t *testing.T) {
	t.Parallel()
	for _, realtime := range []bool{false, true} {
		t.Run(map[bool]string{false: "a model", true: "a realtime seat"}[realtime], func(t *testing.T) {
			t.Parallel()
			l := newLife(t)
			never := make(chan struct{})
			defer close(never)
			first := &fakeModel{answer: func(k int) map[string]any {
				if k == 2 {
					<-never
				}
				return callsInTurn("look_around")(k)
			}}
			l.lives(first, nil)
			l.hears("what is here")
			l.asked(first, 2)
			l.pending(1)
			if realtime {
				door := &fakeSeat{}
				srv := httptest.NewServer(door)
				defer func() { srv.CloseClientConnections(); srv.Close() }()
				l.lives(nil, func(s *Spec) {
					s.Policy = &PolicySpec{ModelURL: srv.URL, Model: "ann", Realtime: true, Images: no()}
				})
				l.pending(0)
				eventually(t, "a turn", func() bool { return door.now() != nil && door.now().has("what is here") })
				l.hears("well?")
				eventually(t, "the next turn", func() bool { return door.now().has("well?") })
				l.once("the turn", strings.Join(door.now().lines(), "\n"), "what is here")
				l.pending(0)
			} else {
				m := &fakeModel{answer: callsInTurn("speak_aloud", "skip_turn")}
				l.lives(m, nil)
				req := l.asked(m, 1)
				l.once("the request", req, "what is here")
				if !strings.HasSuffix(req, `"what is here"`) {
					t.Fatalf("asked with: %s", req)
				}
				l.pending(0)
				eventually(t, "remembered", func() bool { return strings.Contains(l.memory(), "call speak_aloud") })
			}
			l.once("memory", l.memory(), "what is here")
		})
	}
}

// What waits for whoever takes over waits through a restart too.
func TestTheTailOutlivesARestart(t *testing.T) {
	t.Parallel()
	l := newLife(t)
	l.lives(nil, func(s *Spec) { s.BufferMax = 2 })
	for _, w := range []string{"one", "two", "three"} {
		l.hears(w)
	}
	first := l.c.XRange(context.Background(), l.stream, "-", "+").Val()[0].ID
	eventually(t, "the one pushed out is done with", func() bool {
		p, err := l.c.XPending(context.Background(), l.stream, "brain_"+l.child.Name).Result()
		return err == nil && p.Count == 2 && p.Lower != first
	})
	m := &fakeModel{answer: callsInTurn("skip_turn")}
	l.lives(m, nil)
	if req := l.asked(m, 1); strings.Contains(req, "one") || !strings.Contains(req, "two") || !strings.Contains(req, "three") {
		t.Fatalf("asked with: %s", req)
	}
	l.pending(0)
}

// UNIT-327: a brain let go in the middle of an act leaves in memory what it
// heard, the call and its one outcome. An act that ends soon is let end; one
// that gives way is broken off at once, and one that lasts, after a while.
func TestLetGoInTheMiddleOfAnAct(t *testing.T) {
	t.Parallel()
	soon := func(context.Context) { time.Sleep(300 * time.Millisecond) }
	lasts := func(ctx context.Context) { <-ctx.Done() }
	for name, c := range map[string]struct {
		tool, outcome string
		during        func(context.Context)
		within        time.Duration
		live          bool
	}{
		"ends":                 {"look_around", `answer {"done":"look_around"}`, soon, 2 * time.Second, false},
		"ends, a live seat":    {"look_around", `answer {"done":"look_around"}`, soon, 2 * time.Second, true},
		"gives way":            {"phone__read", "answer Broken off before its end: you were stopped.", lasts, 2 * time.Second, false},
		"a long phrase":        {Mouth, "answer Broken off before its end: you were stopped.", lasts, 5 * time.Second, false},
		"no telling how it is": {"look_around", "answer Broken off: you were stopped before it was known how it ended.", lasts, 5 * time.Second, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			body := &handyBody{yields: []string{"phone__read"}}
			began := make(chan struct{})
			body.during = func(ctx context.Context, _ string) {
				close(began)
				c.during(ctx)
			}
			threads := &fakeThreads{}
			ts := httptest.NewServer(threads)
			defer ts.Close()
			door := &fakeSeat{}
			var model http.Handler = &fakeModel{answer: callsInTurn(c.tool)}
			if c.live {
				model = door
			}
			ms := httptest.NewServer(model)
			defer func() { ms.CloseClientConnections(); ms.Close() }()
			h, _ := startHost(t, ts.URL)
			stream, name := "letgo_"+uuid.NewString()[:8], "letgo-"+uuid.NewString()[:8]
			t.Cleanup(func() { h.Redis.Del(context.Background(), stream, StreamFor(name)) })
			if _, _, err := h.Put(context.Background(), name, Spec{Body: body.url(t), Senses: []string{stream}, Settle: "20ms",
				Policy: &PolicySpec{ModelURL: ms.URL + "/v1", Model: "m", Images: no(), Realtime: c.live}}); err != nil {
				t.Fatal(err)
			}
			(&life{t: t, c: h.Redis, stream: stream}).hears("hello")
			if c.live {
				eventually(t, "a turn", func() bool { return door.now() != nil && door.now().has("hello") })
				door.says(c.tool, "")
			}
			<-began
			at := time.Now()
			h.Delete(context.Background(), name)
			if took := time.Since(at); took > c.within {
				t.Fatalf("let go in %s", took)
			}
			got := (&rig{threads: threads}).kept()
			if len(got) != 3 || !strings.Contains(got[0], `"hello"`) || !strings.HasPrefix(got[1], "call "+c.tool) || got[2] != c.outcome {
				t.Fatalf("memory:\n%s", strings.Join(got, "\n"))
			}
			if body.did() != c.tool {
				t.Fatalf("done: %s", body.did())
			}
		})
	}
}

// A phrase said while it is written is stopped, and its outcome is what the
// body says of it.
func TestLetGoWhileAStreamedPhraseIsSaid(t *testing.T) {
	t.Parallel()
	const cut = `{"spoken":"Good day","completion_cause":"cancelled","listeners":1}`
	body := &handyBody{answer: func(string) string { return cut }}
	began := make(chan struct{}, 8)
	body.during = func(ctx context.Context, _ string) {
		began <- struct{}{}
		if len(strings.Fields(body.did())) == 1 { // the first piece; the next call stops it
			<-ctx.Done()
		}
	}
	threads := &fakeThreads{}
	ts := httptest.NewServer(threads)
	defer ts.Close()
	ms := httptest.NewServer(&fakeStream{script: func(int) []step {
		return []step{callStart(0, "call_s", Mouth, `{"text":"Good day`, 0), callArgs(0, ` to you"}`, time.Minute)}
	}})
	defer func() { ms.CloseClientConnections(); ms.Close() }()
	h, _ := startHost(t, ts.URL)
	stream, name := "letgo_"+uuid.NewString()[:8], "letgo-"+uuid.NewString()[:8]
	t.Cleanup(func() { h.Redis.Del(context.Background(), stream, StreamFor(name)) })
	if _, _, err := h.Put(context.Background(), name, Spec{Body: body.url(t), Senses: []string{stream}, Settle: "20ms",
		Policy: &PolicySpec{ModelURL: ms.URL + "/v1", Model: "m", Images: no(), Stream: true}}); err != nil {
		t.Fatal(err)
	}
	(&life{t: t, c: h.Redis, stream: stream}).hears("hello")
	<-began
	h.Delete(context.Background(), name)
	got := (&rig{threads: threads}).kept()
	if len(got) != 3 || !strings.Contains(got[0], `"hello"`) || got[1] != `call speak_aloud {"text":"Good day"}` || got[2] != "answer "+cut {
		t.Fatalf("memory:\n%s", strings.Join(got, "\n"))
	}
}
