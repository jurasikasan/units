package body

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestWakeWords(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		wake []string
		text string
		want string
	}{
		{nil, "Mira-2, get up!", "Mira 2"}, // its own name
		{nil, "Mira, get up!", ""},
		{[]string{"Алис*", "fire"}, "Тихо, АЛИСУ не буди.", "АЛИСУ"},
		{[]string{"Алис*", "fire"}, "Fire!", "Fire"},
		{[]string{"Алис*", "fire"}, "The fireplace is out.", ""},
		{[]string{"wake up"}, "It is time to wake, up with you", "wake up"},
		{[]string{"wake up"}, "wake", ""},
		{[]string{}, "mira 2", ""}, // nothing said wakes it
	} {
		b := &Body{Cfg: Config{Name: "mira-2", WakeWords: c.wake}}
		if got := b.calledBy(c.text); got != c.want {
			t.Errorf("%q of %q: %q, want %q", c.wake, c.text, got, c.want)
		}
	}
	if CheckWakeWords([]string{"Алиса", "*"}) != nil || CheckWakeWords([]string{"?!"}) == nil || CheckWakeWords(make([]string, 65)) == nil {
		t.Error("CheckWakeWords")
	}
}

func TestHowASleeperIsSeen(t *testing.T) {
	t.Parallel()
	for how, want := range map[string]string{
		"":                              "asleep",
		" her head\n on the desk. ":     "asleep, her head on the desk",
		"Asleep, her head on the desk":  "asleep, her head on the desk",
		"asleep.":                       "asleep",
		"asleepish":                     "asleep, asleepish",
		strings.Repeat("z", maxState):   "!",
		strings.Repeat("я", maxState-8): "asleep, " + strings.Repeat("я", maxState-8),
	} {
		got, err := CheckSleep(how)
		if err != nil {
			got = "!"
		}
		if got != want {
			t.Errorf("%q: %q, want %q", how, got, want)
		}
	}
	for d, want := range map[time.Duration]string{20 * time.Second: "less than a minute", 59*time.Minute + 50*time.Second: "1 h",
		12 * time.Minute: "12 min", 8*time.Hour + 50*time.Minute: "8 h 50 min"} {
		if got := howLong(d); got != want {
			t.Errorf("%s: %q, want %q", d, got, want)
		}
	}
}

// sleeper is a body "a" with every sense a fake, and what is told of it.
type sleeper struct {
	*testing.T
	*running
	head     *mcp.ClientSession
	in       *fakeWithin
	hear     func(typ string, data map[string]any)
	see      func(data map[string]any)
	percepts func() string
}

func newSleeper(t *testing.T) *sleeper {
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing"}
	sight := &fakeSense{kind: "sight"}
	hs, ss := hearing.server(), sight.server()
	t.Cleanup(hs.Close)
	t.Cleanup(ss.Close)
	in := newFakeWithin(t, rdb)
	a := startBody(t, rdb, Config{Name: "a", HearingURL: hs.URL, SightURL: ss.URL, ProprioceptionURL: in.srv.URL})
	eventually(t, "its senses open", func() bool {
		s := getSelf(t, a.srv.URL)
		return s.Ears[0].Sense && s.Eyes[0].Sense && len(in.told()) == 1
	})
	self := getSelf(t, a.srv.URL)
	s := &sleeper{T: t, running: a, head: client(t, a.srv.URL), in: in}
	s.hear = func(typ string, data map[string]any) {
		publish(t, rdb, HearingStream, "/senses/hearing", typ, self.Ears[0].Session, data)
	}
	s.see = func(data map[string]any) {
		publish(t, rdb, SightStream, "/senses/sight", "sightrecog.recognition-complete", self.Eyes[0].Session, data)
	}
	// What is on its stream since it was made, but its organs' and its sense's.
	s.percepts = func() string {
		var got []string
		for _, e := range entries(t, rdb, "body_a_events") {
			var d struct{ Text, By, Source, Tool string }
			_ = json.Unmarshal([]byte(e["data"].(string)), &d)
			switch typ := e["ce_type"].(string); typ {
			case "speechrecog.recognition-complete", "sightrecog.recognition-complete", "levelrecog.recognition-complete", "speechrecog.start-of-input":
				got = append(got, strings.TrimSpace("* "+d.Text))
			case stateChanged, fellAsleep:
				got = append(got, strings.TrimSpace(strings.TrimPrefix(typ, "body.")+" "+d.By))
			case woke:
				got = append(got, "woke "+d.By+" "+d.Source)
			case actStart, actComplete:
				got = append(got, strings.TrimPrefix(typ, "body.")+" "+d.Tool)
			}
		}
		return strings.Join(got, " | ")
	}
	return s
}

func (s *sleeper) api(method, path string, body any, want int) string {
	s.Helper()
	code, raw := do(s.T, method, s.srv.URL+"/bodies/a/"+path, body)
	if code != want {
		s.Fatalf("%s %s %v: %d %s, want %d", method, path, body, code, raw, want)
	}
	return string(raw)
}

func (s *sleeper) says(who, text string) {
	s.hear("speechrecog.start-of-input", map[string]any{"request_id": text, "source": "urn:body:" + who + ":"})
	s.hear("speechrecog.recognition-complete", map[string]any{"request_id": text, "source": "urn:body:" + who + ":", "text": text})
}

func (s *sleeper) asleep() bool { st := getSelf(s.T, s.srv.URL).State; return st != nil && st.Asleep }

// told is the last the body's own sense was told in words.
func (s *sleeper) told() string {
	packs := s.in.told()
	for i := len(packs) - 1; i >= 0; i-- {
		if _, did, ok := strings.Cut(packs[i], "; told: "); ok {
			return did
		}
	}
	return ""
}

// One lies down by its own act, is seen asleep and may only wake up; talk goes
// by it and its name wakes it, which it is told.
func TestOneSleepsUntilItsNameIsSaid(t *testing.T) {
	t.Parallel()
	s := newSleeper(t)
	s.says("tikhon", "good night")
	eventually(t, "talk heard awake", func() bool { return strings.HasSuffix(s.percepts(), "* good night") })
	offered(t, s.head, "fall_asleep", "go", "look_around", "set_state", "skip_turn")

	out := call(t, s.head, "fall_asleep", map[string]any{"text": "her head on the desk"})
	if st, _ := out["state"].(map[string]any); st["text"] != "asleep, her head on the desk" || st["asleep"] != true {
		t.Fatalf("fall_asleep: %v", out)
	}
	offered(t, s.head, wakeUp)
	for _, tool := range []string{"set_state", "go", "skip_turn", "fall_asleep"} {
		if got := does(t, s.head, tool, map[string]any{}); !strings.HasPrefix(got, "asleep: ") {
			t.Fatalf("%s asleep: %q", tool, got)
		}
	}
	if got := nowOf(t, s.head); !strings.Contains(got, "asleep, her head on the desk") {
		t.Fatalf("what is so now: %q", got)
	}
	s.says("mira", "she sleeps, and so does anna")
	s.hear("levelrecog.recognition-complete", map[string]any{"finding": "silence"})
	s.hear("speechrecog.recognition-complete", map[string]any{"source": "urn:space:hall:radio:", "text": "this is a", "is_state": true})
	s.see(map[string]any{"source": "urn:body:mira:", "text": "a tall woman, a"})
	s.see(map[string]any{"source": "urn:thing:phone:", "text": "a phone that lies there"})
	eventually(t, "slept through", func() bool { return s.body.Counts.SleptThrough.Load() == 6 })
	if !s.asleep() {
		t.Fatal("it woke")
	}
	s.says("tikhon", "A! Get up.")
	eventually(t, "awake", func() bool { return !s.asleep() })
	eventually(t, "what woke it heard", func() bool { return strings.HasSuffix(s.percepts(), "* A! Get up.") })
	offered(t, s.head, "fall_asleep", "go", "look_around", "set_state", "skip_turn")
	want := "* | * good night | act-start fall_asleep | state-changed | fell-asleep itself | act-complete fall_asleep | " +
		"state-changed | woke words urn:body:tikhon: | * A! Get up."
	if got := s.percepts(); got != want {
		t.Fatalf("its stream:\n%s\nwant\n%s", got, want)
	}
	eventually(t, "its sense told", func() bool {
		return s.told() == "You wake up: tikhon said “A”. You slept for less than a minute; what went on around you meanwhile you do not know."
	})
}

// A thing put into a hand, taken from it, or showing something wakes a sleeper;
// being told all it holds does not. So does its head, by its one act.
func TestWhatWakesBesideWords(t *testing.T) {
	t.Parallel()
	s := newSleeper(t)
	falls := func() {
		t.Helper()
		if call(t, s.head, "fall_asleep", nil); !s.asleep() {
			t.Fatal("not asleep")
		}
	}
	wakes := func(by, why string) {
		t.Helper()
		eventually(t, "woken by "+by, func() bool { return !s.asleep() && strings.Contains(s.told(), why) })
		if got := s.percepts(); !strings.Contains(got[strings.LastIndex(got, "fell-asleep"):], "woke "+by) {
			t.Fatalf("its stream: %s", got)
		}
	}
	falls()
	s.api(http.MethodPut, "held/cup", map[string]any{"description": "a cup", "by": "tikhon"}, 204)
	wakes("hand urn:body:tikhon:", "You wake up: tikhon gave you the cup.")
	if got := s.told(); !strings.HasSuffix(got, `; put cup by "tikhon"`) {
		t.Fatalf("told in one: %q", got)
	}
	falls()
	s.api(http.MethodPut, "held", map[string]any{"things": []any{map[string]any{"id": "phone", "description": "a phone"}}}, 204)
	s.api(http.MethodPut, "held/phone", map[string]any{"description": "a black phone"}, 204) // held already, told anew
	if !s.asleep() {
		t.Fatal("woken by how things are")
	}
	s.see(map[string]any{"source": "urn:thing:phone:", "text": "Alarm, 08:40", "is_state": true})
	wakes("thing urn:thing:phone:", "You wake up: the phone in your hand shows something.")
	eventually(t, "the alarm seen", func() bool { return strings.HasSuffix(s.percepts(), "* Alarm, 08:40") })
	falls()
	s.api(http.MethodDelete, "held/phone", nil, 204)
	wakes("hand", "You wake up: the phone was taken from your hand.")
	falls()
	if out := call(t, s.head, wakeUp, nil); out["state"] != nil {
		t.Fatalf("wake_up: %v", out)
	}
	wakes("itself", "You wake up by yourself.")
	before := s.percepts()
	call(t, s.head, wakeUp, nil) // awake already: nothing happens
	if got := s.percepts(); got != before {
		t.Fatalf("awake, and: %s", got)
	}
}

// Whoever runs the host puts a body to sleep and wakes it; what it is doing is
// not theirs to say meanwhile. An act that waited its turn is not done.
func TestTheHostPutsToSleepAndWakes(t *testing.T) {
	t.Parallel()
	s := newSleeper(t)
	s.api(http.MethodPut, "state", map[string]any{"text": "reading"}, 200)
	s.body.actLock.Lock()
	waited := make(chan string, 1)
	go func() {
		res, err := s.head.CallTool(context.Background(), &mcp.CallToolParams{Name: "go", Arguments: map[string]any{"exit": "door"}})
		if err != nil {
			waited <- err.Error()
			return
		}
		waited <- text(res)
	}()
	time.Sleep(100 * time.Millisecond)
	if raw := s.api(http.MethodPost, "sleep", nil, 200); !strings.Contains(raw, `"text":"asleep"`) || !strings.Contains(raw, `"asleep":true`) {
		t.Fatalf("sleep: %s", raw)
	}
	s.body.actLock.Unlock()
	if got := <-waited; !strings.HasPrefix(got, "asleep: ") {
		t.Fatalf("the act that waited: %q", got)
	}
	s.api(http.MethodPost, "sleep", map[string]any{"text": "snoring"}, 200) // asleep already
	s.api(http.MethodPut, "state", map[string]any{"text": "standing"}, 409)
	s.api(http.MethodDelete, "state", nil, 409)
	s.api(http.MethodPost, "sleep", map[string]any{"how": "deeply"}, 400)
	s.api(http.MethodPost, "wake", map[string]any{"why": strings.Repeat("z", 201)}, 400)
	s.api(http.MethodPost, "wake", map[string]any{"why": "it is morning."}, 204)
	s.api(http.MethodPost, "wake", nil, 204) // awake already
	eventually(t, "its sense told", func() bool { return strings.HasPrefix(s.told(), "You wake up: it is morning. You slept for ") })
	if got, want := s.percepts(), "state-changed | state-changed | fell-asleep host | state-changed | woke host"; strings.TrimSpace(got) != want {
		t.Fatalf("its stream:\n%s\nwant\n%s", got, want)
	}
	// What it is made with.
	for words, want := range map[string]int{"Алис*": 201, "?": 400} {
		if code, raw := do(t, http.MethodPut, s.srv.URL+"/bodies/b", map[string]any{"wake_words": []string{words}}); code != want {
			t.Fatalf("wake_words %q: %d %s", words, code, raw)
		}
	}
}
