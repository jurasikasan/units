package body

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// voiceRig is a body with a mouth, one who is told it in words, and a
// speaking whose phrases last until something ends them.
func voiceRig(t *testing.T, rdb *redis.Client, hc HostConfig) (*running, *fakeSpeaking, *told, *mcp.ClientSession) {
	t.Helper()
	speaking := &fakeSpeaking{rdb: rdb, speakFor: time.Hour}
	sp := speaking.server()
	t.Cleanup(sp.Close)
	hc.SpeakingURL = sp.URL + "/"
	r := startHost(t, rdb, "bodies", hc)
	r.host.Default = "a"
	if _, _, err := r.host.Put("a", Spec{Voice: "v"}); err != nil {
		t.Fatal(err)
	}
	r.body = r.host.Body("a")
	r.srv = httptest.NewServer(r.host.Handler())
	ear := newTold(t)
	if code, raw := do(t, http.MethodPut, r.srv.URL+"/bodies/a/mouth/targets/b", map[string]any{"in": ear.URL, "as": "urn:body:a:"}); code != http.StatusCreated {
		t.Fatalf("pair: %d %s", code, raw)
	}
	return r, speaking, ear, client(t, r.srv.URL)
}

// saying calls speak_aloud in the background; its answer's text and whether
// it is an error come on the channel.
func saying(cs *mcp.ClientSession, words string) <-chan *mcp.CallToolResult {
	out := make(chan *mcp.CallToolResult, 1)
	go func() {
		res, _ := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "speak_aloud", Arguments: map[string]any{"text": words}})
		out <- res
	}()
	return out
}

func ended(t *testing.T, out <-chan *mcp.CallToolResult, within time.Duration) *mcp.CallToolResult {
	t.Helper()
	select {
	case res := <-out:
		return res
	case <-time.After(within):
		t.Fatalf("the act has not ended in %s", within)
		return nil
	}
}

func sentence(t *testing.T, rdb *redis.Client, request, words string) {
	t.Helper()
	publish(t, rdb, SpeechStream, "/abilities/speaking", speechMarker, "spk-1", map[string]any{"session_id": "spk-1", "request_id": request, "text": words})
}

func (f *fakeSpeaking) spoken() (speaks, asked int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.speaks), f.asked
}

// UNIT-293: speaking killed in the middle of a phrase. The act ends with an
// error soon after it is back, with what is known to have been said; whoever
// was told the phrase began is told the same; the next act is done.
func TestSpeakingDiesInThePhrase(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	r, speaking, ear, cs := voiceRig(t, rdb, HostConfig{})
	out := saying(cs, "One. Two. Three.")
	eventually(t, "it is asked while it speaks", func() bool { _, n := speaking.spoken(); return n > 4 })
	sentence(t, rdb, "utt-1", "One.")
	sentence(t, rdb, "utt-1", "Two.")
	sentence(t, rdb, "utt-1", "Three.")
	const began = "urn:body:a:start-of-input=speech"
	eventually(t, "told it began", func() bool { return ear.all() == began })
	select {
	case res := <-out:
		t.Fatalf("a phrase that takes its time was given up: %s", text(res))
	case <-time.After(10 * r.body.Cfg.SenseCheck):
	}
	next := saying(cs, "Next.") // queued behind it
	speaking.die(false)
	res := ended(t, out, lastWord+time.Second)
	if want := `speaking: gone in the middle of the phrase (it no longer has the session); known to have been spoken: "One. Two."`; !res.IsError || text(res) != want {
		t.Fatalf("the act: %v %q", res.IsError, text(res))
	}
	eventually(t, "told its end", func() bool { return ear.all() == began+" | urn:body:a:speech=One. Two." })
	eventually(t, "the next is said, in a new session", func() bool {
		opens, speaks, _ := speaking.snapshot()
		return len(opens) == 2 && speaks[len(speaks)-1]["session_id"] == "spk-2"
	})
	// What the old one still had to say of itself begins and ends nothing.
	sentence(t, rdb, "utt-1", "Three.")
	complete(t, rdb, "spk-1", "utt-1", "One. Two. Three.")
	n, _ := speaking.spoken()
	complete(t, rdb, "spk-2", "utt-"+string(rune('0'+n)), "Next.")
	if res := ended(t, next, time.Second); res.IsError {
		t.Fatalf("the next act: %s", text(res))
	}
	if got := ear.all(); strings.Count(got, "|") != 1 {
		t.Fatalf("told more: %s", got)
	}
}

// Speaking that stays away is given up after a few questions; one that was
// away for one of them is not.
func TestSpeakingAwayInThePhrase(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	r, speaking, ear, cs := voiceRig(t, rdb, HostConfig{SenseCheck: 200 * time.Millisecond})
	out := saying(cs, "One.")
	eventually(t, "it speaks", func() bool { n, asked := speaking.spoken(); return n == 1 && asked > 0 })
	set := func(down bool) { speaking.mu.Lock(); speaking.down = down; speaking.mu.Unlock() }
	set(true)
	time.Sleep(r.body.Cfg.SenseCheck)
	set(false)
	_, was := speaking.spoken()
	eventually(t, "asked again", func() bool { _, n := speaking.spoken(); return n > was+3 })
	if len(out) != 0 {
		t.Fatal("given up for one question unanswered")
	}
	speaking.die(true)
	res := ended(t, out, (voiceSilent+1)*r.body.Cfg.SenseCheck+lastWord+time.Second)
	if !res.IsError || !strings.Contains(text(res), "it does not answer") || !strings.HasSuffix(text(res), `spoken: ""`) {
		t.Fatalf("the act: %v %q", res.IsError, text(res))
	}
	if ear.all() != "" {
		t.Fatalf("told of a phrase that never sounded: %s", ear.all())
	}
}

// A phrase that was reported spoken before speaking went is spoken.
func TestSpeakingDiesAfterItsLastWord(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	_, speaking, _, cs := voiceRig(t, rdb, HostConfig{})
	out := saying(cs, "One.")
	eventually(t, "it speaks", func() bool { n, _ := speaking.spoken(); return n == 1 })
	speaking.die(false)
	time.Sleep(lastWord / 2) // found gone by now, its report on its way
	complete(t, rdb, "spk-1", "utt-1", "One.")
	if res := ended(t, out, time.Second); res.IsError {
		t.Fatalf("the act: %s", text(res))
	}
}
