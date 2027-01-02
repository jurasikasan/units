package body

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// UNIT-295: a body with barge_in and a pause_wait, asked to speak while
// somebody else is speaking, waits for a pause and says the phrase whole.

const pasha = "urn:body:pasha:"

func waiting(wait string) Spec {
	return Spec{Senses: []string{"hearing"}, BargeIn: true, PauseWait: wait}
}

// begins and ends are somebody's input on a's ear, seen by the body.
func (r *phraseRig) begins(t *testing.T, id, source string) {
	t.Helper()
	publish(t, r.rdb, HearingStream, "/senses/hearing", startOfSpeech, "hs-1",
		map[string]any{"session_id": "hs-1", "request_id": id, "source": source})
	eventually(t, id+" open", func() bool { return r.open(id) })
}

func (r *phraseRig) ends(t *testing.T, id string) {
	t.Helper()
	publish(t, r.rdb, HearingStream, "/senses/hearing", endOfSpeech, "hs-1",
		map[string]any{"session_id": "hs-1", "request_id": id, "text": "so it goes"})
	eventually(t, id+" ended", func() bool { return !r.open(id) })
}

func (r *phraseRig) open(id string) bool {
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	_, ok := r.b.talking[id]
	return ok
}

func (r *phraseRig) speaks() []map[string]any { _, s, _ := r.speaking.snapshot(); return s }

type saidIn struct {
	Spoken
	err  error
	took time.Duration
}

func (r *phraseRig) say(ctx context.Context, text string) <-chan saidIn {
	got := make(chan saidIn, 1)
	go func() {
		began := time.Now()
		s, err := r.b.act(ctx, "speak_aloud", speakIn{Text: text}, "", func() (any, error) { return r.b.SpeakAloud(ctx, text, "") })
		said, _ := s.(Spoken)
		got <- saidIn{said, err, time.Since(began)}
	}()
	return got
}

func (a saidIn) whole(text string) bool {
	return a.err == nil && a.Spoken.Spoken == text && a.CompletionCause == "normal" && a.CompletionReason == ""
}

const line = "hello, who is there?"

// It waits through one speaker and the next, who begins within the pause;
// nothing reaches speaking meanwhile.
func TestAPhraseWaitsForAPause(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, waiting("5s"), HostConfig{})
	r.begins(t, "utt-1", pasha)
	got := r.say(context.Background(), line)
	time.Sleep(200 * time.Millisecond)
	r.ends(t, "utt-1")
	r.begins(t, "utt-2", "urn:body:mira:")
	time.Sleep(pauseMin + pauseSpread + 100*time.Millisecond) // past any pause of the first
	if n := len(r.speaks()); n != 0 {
		t.Fatalf("spoke over the second: %d", n)
	}
	r.ends(t, "utt-2")
	ended := time.Now()
	a := <-got
	if !a.whole(line) || a.Listeners != 1 || len(r.speaks()) != 1 {
		t.Fatalf("after the pause: %+v, speaks %v", a, r.speaks())
	}
	if since := time.Since(ended); since < pauseMin {
		t.Fatalf("no pause: %s", since)
	}
	if n := r.b.Counts.BargeIns.Load(); n != 0 {
		t.Fatalf("barge_ins %d for a phrase said whole", n)
	}
}

// No pause in time: it says so in words, with who was speaking, in the shape
// of before; nothing was said, and the act carries it.
func TestNoPauseInTime(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, waiting("300ms"), HostConfig{})
	r.begins(t, "utt-1", pasha)
	out := call(t, r.cs, "speak_aloud", map[string]any{"text": line})
	want := "not said, nobody heard it: urn:body:pasha was speaking, and no pause came in 300ms"
	if out["completion_cause"] != "barge-in" || out["spoken"] != "" || out["listeners"] != float64(1) || out["completion_reason"] != want {
		t.Fatalf("%v", out)
	}
	if n := r.b.Counts.BargeIns.Load(); n != 1 || len(r.speaks()) != 0 {
		t.Fatalf("barge_ins %d, speaks %v", n, r.speaks())
	}
	done := acts(t, r.rdb, "body_a_events")
	if res, _ := done[0]["result"].(map[string]any); res["completion_reason"] != want {
		t.Fatalf("act: %v", done)
	}
}

func TestWhoWasSpeaking(t *testing.T) {
	t.Parallel()
	for want, who := range map[string][]string{
		"somebody was":                       {"0000a11c"},
		"somebody was ":                      nil,
		"urn:body:mira and urn:body:pasha w": {pasha, "urn:body:mira:", pasha},
	} {
		if got := (&turn{who: who, wait: time.Second}).noPause(); !strings.Contains(got, ": "+want) {
			t.Errorf("%v: %q", who, got)
		}
	}
}

// Off, by the spec or the host, is as before: at once, with no reason. A
// spec's word is before the host's.
func TestPauseWaitOffAndWhoseItIs(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, waiting("0s"), HostConfig{PauseWait: time.Minute})
	r.begins(t, "utt-1", pasha)
	out := call(t, r.cs, "speak_aloud", map[string]any{"text": line})
	if _, reason := out["completion_reason"]; reason || out["completion_cause"] != "barge-in" || out["spoken"] != "" {
		t.Fatalf("%v", out)
	}
	h := NewHost(HostConfig{HearingURL: "http://h", SpeakingURL: "http://s", PauseWait: time.Minute}, nil, nil, nil)
	for _, c := range []struct {
		spec Spec
		want time.Duration
		bad  bool
	}{
		{Spec{Senses: []string{"hearing"}, Voice: "piper_x", BargeIn: true}, time.Minute, false},
		{Spec{Senses: []string{"hearing"}, Voice: "piper_x", BargeIn: true, PauseWait: "20s"}, 20 * time.Second, false},
		{Spec{Senses: []string{"hearing"}, Voice: "piper_x"}, 0, false},
		{Spec{Senses: []string{"hearing"}, Voice: "piper_x", PauseWait: "0s"}, 0, false},
		{Spec{Senses: []string{"hearing"}, Voice: "piper_x", PauseWait: "20s"}, 0, true},
		{Spec{Senses: []string{"hearing"}, Voice: "piper_x", BargeIn: true, PauseWait: "-1s"}, 0, true},
		{Spec{Senses: []string{"hearing"}, Voice: "piper_x", BargeIn: true, PauseWait: "soon"}, 0, true},
	} {
		cfg, _, err := h.config("a", c.spec)
		if (err != nil) != c.bad || err == nil && cfg.PauseWait != c.want {
			t.Errorf("%+v: %s, %v", c.spec, cfg.PauseWait, err)
		}
	}
}

// Cancelled while it waits, or its body let go: over at once, nothing said;
// the act behind it has its turn.
func TestAWaitIsCancelled(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, waiting("1m"), HostConfig{})
	r.begins(t, "utt-1", pasha)
	ctx, cancel := context.WithCancel(context.Background())
	failed := make(chan error, 1)
	go func() {
		_, err := r.cs.CallTool(ctx, &mcp.CallToolParams{Name: "speak_aloud", Arguments: map[string]any{"text": line}})
		failed <- err
	}()
	time.Sleep(200 * time.Millisecond)
	next := r.say(context.Background(), "and I?")
	cancel()
	if err := <-failed; !errors.Is(err, context.Canceled) {
		t.Fatalf("the cancelled caller got %v", err)
	}
	act := lastAct(t, r.rdb, "body_a_events", 1)
	if res, _ := act["result"].(map[string]any); res["completion_cause"] != "cancelled" || res["spoken"] != "" ||
		at(t, act, "ended_at").Sub(at(t, act, "started_at")) > time.Second {
		t.Fatalf("cancelled: %v", act)
	}
	select {
	case a := <-next:
		t.Fatalf("the next did not wait: %+v", a)
	case <-time.After(100 * time.Millisecond):
	}
	do(t, http.MethodDelete, r.srv.URL+"/bodies/a", nil)
	if a := <-next; a.err != nil || a.CompletionCause != "cancelled" || a.took > 2*time.Second {
		t.Fatalf("let go: %+v", a)
	}
	if n := len(r.speaks()); n != 0 {
		t.Fatalf("speaks: %d", n)
	}
}

// Whoever was speaking is gone with no end of it: the ear's session closed
// frees the wait; and one everybody left says it to nobody.
func TestASpeakerGoneWithoutAnEnd(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, waiting("1m"), HostConfig{})
	r.begins(t, "utt-1", pasha)
	got := r.say(context.Background(), line)
	publish(t, r.rdb, HearingStream, "/senses/hearing", "speechrecog.session-closed", "hs-1", map[string]any{"session_id": "hs-1", "reason": "failed"})
	if a := <-got; !a.whole(line) {
		t.Fatalf("%+v", a)
	}
	r = newPhraseRig(t, waiting("1m"), HostConfig{})
	r.begins(t, "utt-1", pasha)
	got = r.say(context.Background(), line)
	do(t, http.MethodDelete, r.srv.URL+"/bodies/a/mouth/targets/line", nil)
	r.ends(t, "utt-1")
	if a := <-got; a.err != nil || a.Listeners != 0 || a.CompletionCause != "" || len(r.speaks()) != 0 {
		t.Fatalf("to nobody: %+v", a)
	}
}

// Cut before a word of it was out, it is said again after them; cut with
// some of it spoken, it is over, as ever.
func TestCutBeforeAWordWaitsAgain(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, waiting("5s"), HostConfig{})
	r.speaking.speakFor, r.speaking.wordAfter = 400*time.Millisecond, 200*time.Millisecond
	got := r.say(context.Background(), line)
	eventually(t, "it begins", func() bool { return len(r.speaks()) == 1 })
	r.begins(t, "utt-1", pasha)
	eventually(t, "it is cut", func() bool { return len(r.speaking.bargedIn()) == 1 })
	r.ends(t, "utt-1")
	if a := <-got; !a.whole(line) || len(r.speaks()) != 2 || r.speaks()[1]["text"] != line {
		t.Fatalf("%+v, speaks %v", a, r.speaks())
	}
	r.speaking.mu.Lock()
	r.speaking.wordAfter = 0
	r.speaking.mu.Unlock()
	got = r.say(context.Background(), line)
	eventually(t, "it begins", func() bool { return len(r.speaks()) == 3 })
	r.begins(t, "utt-2", pasha)
	r.ends(t, "utt-2")
	if a := <-got; a.CompletionCause != "barge-in" || a.Spoken.Spoken != "hello," || a.CompletionReason != "" || len(r.speaks()) != 3 {
		t.Fatalf("already sounding: %+v", a)
	}
}

// A phrase that grows waits too: its pieces are taken meanwhile and said
// together, whatever was handed on before it was cut.
func TestAGrowingPhraseWaits(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, waiting("5s"), HostConfig{})
	r.speaking.wordAfter = time.Minute // cut whenever: nothing of it is out
	r.begins(t, "utt-1", pasha)
	for _, s := range []string{"Hello, ", "who "} {
		if out := more(t, r.cs, "p1", s); out["open"] != true {
			t.Fatalf("while it waits: %v", out)
		}
	}
	r.ends(t, "utt-1")
	eventually(t, "it begins", func() bool { return len(r.speaks()) == 1 })
	more(t, r.cs, "p1", "is ")
	eventually(t, "a piece handed on", func() bool { return len(r.speaking.appended()) == 1 })
	r.begins(t, "utt-2", pasha)
	eventually(t, "it is cut", func() bool { return len(r.speaking.bargedIn()) == 1 })
	r.ends(t, "utt-2")
	if out := last(t, r.cs, "p1", "there?"); out["spoken"] != "Hello, who is there?" || out["completion_cause"] != "normal" {
		t.Fatalf("%v", out)
	}
	if done := acts(t, r.rdb, "body_a_events"); len(done) != 1 {
		t.Fatalf("one act: %v", done)
	}
}

// Three who begin at the same moment, each heard by the others only a while
// after: all are cut before a word, part, and are said whole.
func TestBodiesThatBeginTogetherPart(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing"}
	hs := hearing.server()
	defer hs.Close()
	speaking := &fakeSpeaking{rdb: rdb, speakFor: 300 * time.Millisecond, wordAfter: 150 * time.Millisecond}
	sp := speaking.server()
	defer sp.Close()
	r := startHost(t, rdb, "bodies", HostConfig{HearingURL: hs.URL, SpeakingURL: sp.URL + "/", PauseWait: 30 * time.Second})
	r.srv = httptest.NewServer(r.host.Handler())
	defer r.srv.Close()
	names := []string{"a", "b", "c"}
	bodies := map[string]*Body{}
	for _, name := range names {
		do(t, http.MethodPut, r.srv.URL+"/bodies/"+name, Spec{Senses: []string{"hearing"}, Voice: "piper_lessac", BargeIn: true})
		b := r.host.Body(name)
		eventually(t, name+"'s ear", func() bool { return senseOn(b, "ear") })
		do(t, http.MethodPut, r.srv.URL+"/bodies/"+name+"/mouth/targets/line", map[string]any{"to": newSink(t, 1).addr()})
		bodies[name] = b
	}

	// The air between them: what one says begins and ends on the others'
	// ears, 50 ms late.
	stop := make(chan struct{})
	var air sync.WaitGroup
	for _, name := range names {
		air.Add(1)
		go func() {
			defer air.Done()
			was := ""
			for {
				select {
				case <-stop:
					return
				case <-time.After(5 * time.Millisecond):
				}
				b := bodies[name]
				b.mu.Lock()
				session := b.voice
				b.mu.Unlock()
				speaking.mu.Lock()
				now := speaking.playing[session]
				speaking.mu.Unlock()
				if now == was {
					continue
				}
				before := was
				was = now
				time.AfterFunc(50*time.Millisecond, func() {
					for _, other := range names {
						if other == name {
							continue
						}
						if before != "" {
							bodies[other].endOfInput(`{"request_id":"` + before + `"}`)
						}
						if now != "" {
							bodies[other].startOfInput(`{"request_id":"` + now + `","source":"urn:body:` + name + `:"}`)
						}
					}
				})
			}
		}()
	}
	defer func() { close(stop); air.Wait() }()

	got := make(chan saidIn, len(names))
	for _, name := range names {
		go func() {
			s, err := bodies[name].SpeakAloud(context.Background(), line, "")
			got <- saidIn{Spoken: s, err: err}
		}()
	}
	for range names {
		if a := <-got; !a.whole(line) {
			t.Errorf("%+v", a)
		}
	}
	cut := speaking.bargedIn()
	slices.Sort(cut)
	if len(slices.Compact(cut)) != len(names) {
		t.Errorf("they did not begin together, nothing was tried: %v", cut)
	}
}

// The bound comes in the middle of the pause, nobody speaking: it is said.
func TestTheBoundCutsThePauseShort(t *testing.T) {
	t.Parallel()
	r := newPhraseRig(t, waiting("500ms"), HostConfig{})
	r.begins(t, "utt-1", pasha)
	got := r.say(context.Background(), line)
	time.Sleep(300 * time.Millisecond)
	r.ends(t, "utt-1") // the shortest pause would end past the bound
	if a := <-got; !a.whole(line) || a.took > 900*time.Millisecond {
		t.Fatalf("%+v", a)
	}
}
