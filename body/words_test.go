package body

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
)

// told is a ready bus somewhere: it keeps what is posted there and answers
// status.
type told struct {
	*httptest.Server
	mu     sync.Mutex
	status int
	slow   time.Duration
	got    []string // "<sender><name>=<words>"
	at     []float64
}

func newTold(t *testing.T) *told {
	f := &told{status: http.StatusAccepted}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var recs []struct {
			BN string  `json:"bn"`
			BT float64 `json:"bt"`
			N  string  `json:"n"`
			VS *string `json:"vs"`
		}
		if json.Unmarshal(raw, &recs) != nil || len(recs) != 1 || recs[0].VS == nil || r.Header.Get("Content-Type") != "application/senml+json" {
			t.Errorf("not a record: %s", raw)
			return
		}
		f.mu.Lock()
		f.got = append(f.got, recs[0].BN+recs[0].N+"="+*recs[0].VS)
		f.at = append(f.at, recs[0].BT)
		status, slow := f.status, f.slow
		f.mu.Unlock()
		time.Sleep(slow)
		w.WriteHeader(status)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *told) all() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.got, " | ")
}

func (f *told) answer(status int) {
	f.mu.Lock()
	f.status = status
	f.mu.Unlock()
}

func marker(t *testing.T, rdb *redis.Client, session, request string) {
	t.Helper()
	publish(t, rdb, SpeechStream, "/abilities/speaking", speechMarker, session, map[string]any{"session_id": session, "request_id": request, "text": "x"})
}

func complete(t *testing.T, rdb *redis.Client, session, request, spoken string) {
	t.Helper()
	publish(t, rdb, SpeechStream, "/abilities/speaking", speakComplete, session,
		map[string]any{"session_id": session, "request_id": request, "completion_cause": "normal", "spoken": spoken})
}

// UNIT-291: a target with an in is told in words that the mouth began, when
// the first of its sound goes out, and what was spoken, when it is. Who was
// not there at the beginning, or refused it, is not told the words; who is
// taken away meanwhile is told it ended.
func TestTheMouthIsToldInWords(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	speaking := &fakeSpeaking{rdb: rdb}
	sp := speaking.server()
	defer sp.Close()
	a := startBody(t, rdb, Config{Name: "a", SpeakingURL: sp.URL + "/", Voice: "piper_lessac"})
	base := a.srv.URL + "/bodies/a/mouth/targets/"
	put := func(id string, body map[string]any) {
		t.Helper()
		if code, raw := do(t, http.MethodPut, base+id, body); code >= 300 {
			t.Fatalf("PUT %s: %d %s", id, code, raw)
		}
	}
	const as = "urn:body:a:"
	both, only, late, leaves, closed := newTold(t), newTold(t), newTold(t), newTold(t), newTold(t)
	closed.answer(http.StatusConflict)
	ear := newSink(t, 1)
	put("both", map[string]any{"to": ear.addr(), "in": both.URL, "as": as})
	put("only", map[string]any{"in": only.URL, "as": as})
	put("leaves", map[string]any{"in": leaves.URL, "as": as})
	put("closed", map[string]any{"in": closed.URL, "as": as})
	for name, bad := range map[string]map[string]any{
		"nobody's":     {"in": only.URL},
		"no separator": {"in": only.URL, "as": "urn:body:a"},
		"no URL":       {"in": "ear:8080", "as": as},
		"nowhere":      {"as": as},
	} {
		if code, _ := do(t, http.MethodPut, base+"bad", bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	self := a.body.Self().Mouth
	if self.Targets["both"] != ear.addr() || self.Targets["only"] != "" || len(self.Targets) != 4 ||
		self.Words["both"] != both.URL || self.Words["only"] != only.URL {
		t.Fatalf("told of itself: %+v", self)
	}

	// The mouth's own session, as an act opened it.
	call(t, clientAt(t, a.srv.URL+"/bodies/a/mcp"), "speak_aloud", map[string]any{"text": "hi"})
	if got := only.all(); got != "" {
		t.Fatalf("told before a sound went out: %s", got)
	}
	marker(t, rdb, "spk-1", "utt-9")
	eventually(t, "the beginning", func() bool { return only.all() != "" && both.all() != "" && leaves.all() != "" && closed.all() != "" })
	marker(t, rdb, "spk-1", "utt-9") // its next sentence
	put("late", map[string]any{"in": late.URL, "as": as})
	put("both", map[string]any{"to": ear.addr(), "in": both.URL, "as": as}) // the same again
	do(t, http.MethodDelete, base+"leaves", nil)
	eventually(t, "the end for who left", func() bool { return strings.Count(leaves.all(), "|") == 1 })
	time.Sleep(50 * time.Millisecond)
	complete(t, rdb, "spk-1", "utt-8", "another phrase") // not the one playing
	complete(t, rdb, "spk-1", "utt-9", "Hello there.")
	want := "urn:body:a:start-of-input=speech | urn:body:a:speech="
	eventually(t, "the words", func() bool { return only.all() == want+"Hello there." && both.all() == want+"Hello there." })
	if got := leaves.all(); got != want {
		t.Errorf("who left: %s", got)
	}
	if late.all() != "" || closed.all() != "urn:body:a:start-of-input=speech" {
		t.Errorf("came late: %q, refused: %q", late.all(), closed.all())
	}
	if only.at[1] <= only.at[0] {
		t.Errorf("times: %v", only.at)
	}

	// The next phrase finds who came; the mouth closed cuts it; its session's
	// end leaves none open.
	marker(t, rdb, "spk-1", "utt-10")
	eventually(t, "who came", func() bool { return late.all() != "" })
	do(t, http.MethodPut, a.srv.URL+"/bodies/a/mouth", map[string]any{"open": false})
	eventually(t, "the cut", func() bool { return late.all() == want })
	do(t, http.MethodPut, a.srv.URL+"/bodies/a/mouth", map[string]any{"open": true})
	complete(t, rdb, "spk-1", "utt-10", "unheard")
	marker(t, rdb, "spk-1", "utt-11")
	eventually(t, "the third", func() bool { return strings.Count(late.all(), "start") == 2 })
	publish(t, rdb, SpeechStream, "/abilities/speaking", speakingClosed, "spk-1", map[string]any{"session_id": "spk-1", "reason": "idle"})
	eventually(t, "its end", func() bool { return late.all() == want+" | "+want })

	// Recorded with what each is paired by.
	var paired []string
	for _, e := range entries(t, rdb, "body_a_events") {
		if e["ce_type"] == organPaired || e["ce_type"] == organUnpaired {
			paired = append(paired, e["data"].(string))
		}
	}
	if !strings.Contains(paired[0], `"in":"`+both.URL) || !strings.Contains(paired[0], `"to":"`+ear.addr()) || strings.Contains(paired[1], `"to"`) {
		t.Errorf("recorded: %v", paired)
	}
}

// One who is slow to take a beginning is told each phrase in order all the
// same, and holds back nobody else.
func TestWordsKeepTheirOrder(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	sp := (&fakeSpeaking{rdb: rdb}).server()
	defer sp.Close()
	a := startBody(t, rdb, Config{Name: "a", SpeakingURL: sp.URL + "/", Voice: "piper_lessac"})
	slow, quick := newTold(t), newTold(t)
	slow.slow = 150 * time.Millisecond
	for id, f := range map[string]*told{"slow": slow, "quick": quick} {
		do(t, http.MethodPut, a.srv.URL+"/bodies/a/mouth/targets/"+id, map[string]any{"in": f.URL, "as": "urn:body:a:"})
	}
	b := a.body
	for _, p := range []string{"one", "two", "three"} {
		b.wordsBegin("s", p, "x", time.Now())
		b.wordsEnd("s", p, p, time.Now())
	}
	want := ""
	for _, p := range []string{"one", "two", "three"} {
		want += "urn:body:a:start-of-input=speech | urn:body:a:speech=" + p + " | "
	}
	want = strings.TrimSuffix(want, " | ")
	eventually(t, "the quick one", func() bool { return quick.all() == want })
	if slow.all() == want {
		t.Error("the quick one waited for the slow")
	}
	eventually(t, "the slow one", func() bool { return slow.all() == want })
}

// A mouth paired with a to only is as it was: no post, no other key told or
// recorded, whatever speaking reports.
func TestAMouthPairedBySoundOnlyIsAsItWas(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	sp := (&fakeSpeaking{rdb: rdb}).server()
	defer sp.Close()
	a := startBody(t, rdb, Config{Name: "a", SpeakingURL: sp.URL + "/", Voice: "piper_lessac"})
	line := newSink(t, 1)
	do(t, http.MethodPut, a.srv.URL+"/bodies/a/mouth/targets/call", map[string]any{"to": line.addr()})
	marker(t, rdb, "s", "r")
	a.body.wordsBegin("s", "r", "x", time.Now())
	if n := len(a.body.words.to); n != 0 {
		t.Errorf("%d told in words", n)
	}
	sent := rtp(0x11111111, 500, 10000, "sound")
	sendUDP(t, a.body.organs.mouth.addr, sent)
	got := line.next(2 * time.Second)
	if got == nil || len(got)-1 != len(sent) || string(got[1:9]) != string(sent[:8]) || string(got[13:]) != "sound" {
		t.Errorf("the packet: %x, sent %x", got, sent)
	}
	raw, _ := json.Marshal(a.body.Self().Mouth)
	if string(raw) != `{"open":true,"targets":{"call":"`+line.addr()+`"}}` {
		t.Errorf("told: %s", raw)
	}
	do(t, http.MethodDelete, a.srv.URL+"/bodies/a/mouth/targets/call", nil)
	var recorded []string
	for _, e := range entries(t, rdb, "body_a_events") {
		if e["ce_type"] == organPaired || e["ce_type"] == organUnpaired {
			recorded = append(recorded, e["data"].(string))
		}
	}
	want := `{"organ":"mouth","target":"call","to":"` + line.addr() + `"}`
	if len(recorded) != 2 || recorded[0] != want || recorded[1] != want {
		t.Errorf("recorded: %v", recorded)
	}
}

// Whoever began in words before the ear closed may end unheard: a closed ear
// holds no mouth back.
func TestAClosedEarHoldsNoMouthBack(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hs := (&fakeSense{kind: "hearing"}).server()
	defer hs.Close()
	sp := (&fakeSpeaking{rdb: rdb}).server()
	defer sp.Close()
	r := startHost(t, rdb, "bodies", HostConfig{HearingURL: hs.URL, SpeakingURL: sp.URL + "/"})
	r.srv = httptest.NewServer(r.host.Handler())
	defer r.srv.Close()
	do(t, http.MethodPut, r.srv.URL+"/bodies/a", Spec{Senses: []string{"hearing"}, Voice: "piper_lessac", BargeIn: true})
	b := r.host.Body("a")
	eventually(t, "the ear", func() bool { return senseOn(b, "ear") })
	publish(t, rdb, HearingStream, "/senses/hearing", startOfSpeech, "hs-1",
		map[string]any{"session_id": "hs-1", "source": "urn:body:b:", "request_id": "utt-1"})
	eventually(t, "another speaking", b.othersTalking)
	do(t, http.MethodPut, r.srv.URL+"/bodies/a/ear", map[string]any{"open": false})
	if b.othersTalking() {
		t.Error("held back by one it does not hear")
	}
}

// Another's phrase is taken to last as long as one of this host's may.
func TestAnInputIsOpenAsLongAsAPhrase(t *testing.T) {
	t.Parallel()
	b := &Body{Cfg: Config{BargeIn: true, SpeakTimeout: 3 * time.Minute}}
	b.talking = map[string]openInput{"utt-1": {since: time.Now().Add(-3 * time.Minute)}}
	if !b.othersTalking() {
		t.Error("forgotten while it may still be said")
	}
	b.talking["utt-1"] = openInput{since: time.Now().Add(-4 * time.Minute)}
	if b.othersTalking() {
		t.Error("held for ever")
	}
}
