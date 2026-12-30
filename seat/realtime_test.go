package seat

import (
	"bytes"
	"context"
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// UNIT-165: a standing turn, asked for anew each time something comes.

func standingRequest(seat, id string, n int, said string) map[string]any {
	return chatRequest(seat, map[string]any{"tool_choice": "auto", "realtime": map[string]any{"id": id, "n": n, "ids": []string{"", "p1"}},
		"messages": []any{map[string]any{"role": "system", "content": "be a mind"}, map[string]any{"role": "user", "content": said}}})
}

// postBody is post, with the answer's body.
func postBody(t *testing.T, url string, body any) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func turnOf(t *testing.T, e sse) Turn {
	t.Helper()
	var out Turn
	if e.kind != "turn" || json.Unmarshal([]byte(e.data), &out) != nil {
		t.Fatalf("not a turn: %+v", e)
	}
	return out
}

// A later request takes the held turn's place at once: the page has the new
// one before the old is gone, the old one's caller is told, an answer to the
// old one is refused with where to send it, and is taken there once.
func TestAStandingTurnIsReplaced(t *testing.T) {
	s := New(time.Minute)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	events := watch(t, srv.URL+"/seats/b/events")

	alone := ask(t, context.Background(), srv.URL, chatRequest("b", nil))
	single := turnOf(t, next(t, events))
	one := ask(t, context.Background(), srv.URL, standingRequest("b", "s", 1, "one"))
	first := turnOf(t, next(t, events))
	two := ask(t, context.Background(), srv.URL, standingRequest("b", "s", 2, "two"))
	second := turnOf(t, next(t, events))
	if first.Replaces != "" || second.Replaces != first.ID || !strings.Contains(string(second.Request), `"ids":["","p1"]`) {
		t.Fatalf("turns: %+v, %+v", first, second)
	}
	if e := next(t, events); e.kind != "gone" || !strings.Contains(e.data, first.ID) || !strings.Contains(e.data, `"replaced"`) {
		t.Fatalf("gone: %+v", e)
	}
	if r := <-one; r.code != http.StatusConflict || r.body["error"].(map[string]any)["type"] != "replaced" {
		t.Fatalf("the caller of the replaced: %d %v", r.code, r.body)
	}

	// A request that comes after a later one of its own holds nothing.
	if r := <-ask(t, context.Background(), srv.URL, standingRequest("b", "s", 1, "late")); r.code != http.StatusConflict {
		t.Fatalf("a late request: %d", r.code)
	}
	if p := pending(t, srv.URL, "b"); len(p) != 2 || p[0].ID != single.ID || p[1].ID != second.ID {
		t.Fatalf("held: %+v", p)
	}

	hello := map[string]any{"text": "hello"}
	at := func(id string) string { return srv.URL + "/seats/b/turns/" + id + "/answer" }
	code, body := postBody(t, at(first.ID), hello)
	if code != http.StatusGone || body["turn"] != second.ID {
		t.Fatalf("an answer to the replaced: %d %v", code, body)
	}
	if code, _ := postBody(t, srv.URL+"/seats/a/turns/"+first.ID+"/answer", hello); code != http.StatusNotFound {
		t.Fatalf("another seat's replaced turn: %d", code)
	}
	if code, _ := postBody(t, at(second.ID), hello); code != http.StatusOK {
		t.Fatalf("sent where it was told: %d", code)
	}
	if code, _ := postBody(t, at(second.ID), hello); code != http.StatusConflict {
		t.Fatalf("sent once more: %d", code)
	}
	if r := <-two; r.code != http.StatusOK {
		t.Fatalf("the answer: %d %v", r.code, r.body)
	}
	// Between an answer and the next request nothing is held.
	if code, body := postBody(t, at(first.ID), hello); code != http.StatusGone || body["turn"] != "" {
		t.Fatalf("with none held: %d %v", code, body)
	}
	if code := post(t, at(single.ID), map[string]any{"tool_call": map[string]any{"name": "skip_turn"}}); code != http.StatusOK {
		t.Fatalf("the turn that stands alone: %d", code)
	}
	if r := <-alone; r.code != http.StatusOK {
		t.Fatalf("its caller: %d", r.code)
	}
	if c := s.Counts.Snapshot(); c["replaced"] != 2 || c["answered"] != 2 || c["held"] != 3 {
		t.Fatalf("counts: %v", c)
	}
	for _, bad := range []any{map[string]any{"n": 1}, map[string]any{"id": "s"}} {
		if r := <-ask(t, context.Background(), srv.URL, chatRequest("b", map[string]any{"realtime": bad})); r.code != http.StatusBadRequest {
			t.Fatalf("%v: %d", bad, r.code)
		}
	}
}

// However answers and replacements cross, an answer taken (200) reaches the
// caller, once, and one refused (410) does not.
func TestAnAnswerCrossingAReplacementIsNeverLost(t *testing.T) {
	s := New(time.Minute)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	const turns = 150
	var mu sync.Mutex
	reached := map[string]int{}
	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(context.Background())
	taken := map[string]bool{}
	asked, answering := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(answering)
		for k := 0; ; {
			select {
			case <-asked:
				return
			default:
			}
			if p := s.Pending("b"); len(p) > 0 {
				time.Sleep(time.Duration(rand.IntN(3000)) * time.Microsecond) // reading it
				said := "say " + strconv.Itoa(k)
				if post(t, srv.URL+"/seats/b/turns/"+p[0].ID+"/answer", map[string]any{"text": said}) == http.StatusOK {
					taken[said] = true
					k++
				}
			}
		}
	}()
	for n := 1; n <= turns; n++ {
		wg.Add(1)
		got := ask(t, ctx, srv.URL, standingRequest("b", "s", n, "x"))
		go func() {
			defer wg.Done()
			if r := <-got; r.code == http.StatusOK {
				said := r.body["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)["content"].(string)
				mu.Lock()
				reached[said]++
				mu.Unlock()
			}
		}()
		time.Sleep(time.Millisecond)
	}
	close(asked)
	<-answering
	eventually(t, "what was taken reached the caller", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(reached) == len(taken)
	})
	cancel()
	wg.Wait()
	if c := s.Counts.Snapshot(); len(taken) < 10 || c["replaced"] < 10 || len(reached) != len(taken) {
		t.Fatalf("taken %d, reached %d, %v", len(taken), len(reached), c)
	}
	for said := range taken {
		if reached[said] != 1 {
			t.Fatalf("%q reached its caller %d times", said, reached[said])
		}
	}
}

// Answered as its time runs out: taken is taken.
func TestAnAnswerAtTheLastMoment(t *testing.T) {
	s := New(3 * time.Millisecond)
	var taken, got atomic.Int64
	var wg sync.WaitGroup
	for range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := s.Ask(context.Background(), "b", json.RawMessage(`{}`), nil); err == nil {
				got.Add(1)
			}
		}()
	}
	for until := time.Now().Add(50 * time.Millisecond); time.Now().Before(until); {
		for _, p := range s.Pending("b") {
			if s.Answer("b", p.ID, Answer{Text: "x"}) == nil {
				taken.Add(1)
			}
		}
	}
	wg.Wait()
	if taken.Load() != got.Load() {
		t.Fatalf("taken %d, got %d", taken.Load(), got.Load())
	}
}

// A page that does not keep up is let go rather than left with a gap; it
// comes again and is told what is held.
func TestAWatcherThatDoesNotKeepUp(t *testing.T) {
	s := New(time.Minute)
	ch, stop := s.Watch("b")
	defer stop()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for n := int64(1); n <= 60; n++ {
		go func() { _, _, _ = s.Ask(ctx, "b", json.RawMessage(`{}`), &Realtime{ID: "s", N: n}) }()
		eventually(t, "held", func() bool { return s.Counts.Held.Load() == n })
	}
	told := 0
	for range ch {
		told++
	}
	again, stopAgain := s.Watch("b")
	defer stopAgain()
	if e := <-again; told != 64 || e.Kind != "turn" || e.Turn.ID != s.Pending("b")[0].ID {
		t.Fatalf("told %d, then %+v", told, e)
	}
}
