package brain

import (
	"context"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// UNIT-324: an act that lasts and gives way to whoever speaks near.

// lastingBody has a book, whose read gives way, and a search, which does not.
// Each goes on for as long as it is not cancelled, lasts at most.
func lastingBody(lasts time.Duration) *handyBody {
	return &handyBody{only: []string{"speak_aloud", "skip_turn", "book__read", "web__search"}, yields: []string{"book__read"},
		during: func(ctx context.Context, tool string) {
			if tool != "book__read" && tool != "web__search" {
				return
			}
			select {
			case <-ctx.Done():
			case <-time.After(lasts):
			}
		}}
}

func (r *rig) speaks(id, who, typ string, more map[string]any) {
	now := time.Now().UTC()
	data := map[string]any{"request_id": id, "input_type": "speech", "source": who, "started_at": stamp(now), "ended_at": stamp(now.Add(300 * time.Millisecond))}
	for k, v := range more {
		data[k] = v
	}
	r.send("/senses/hearing", "speechrecog."+typ, data)
}

const (
	pasha = "urn:body:pasha:"
	tail  = ".recognition-complete"
)

// reading is a rig whose model reads, and the act is under way.
func reading(t *testing.T, body *handyBody, acts int, tune func(*Config), tools ...string) *rig {
	t.Helper()
	r := rowRig(t, acts, body, callsInTurn(tools...), tune)
	r.see("u0", "a book lies here", time.Now().UTC(), "") // nobody waits for an answer
	eventually(t, "the act begins", func() bool { return body.did() == tools[0] })
	time.Sleep(50 * time.Millisecond)
	return r
}

func (r *rig) answers() string {
	var out []string
	for _, s := range r.kept() {
		if a, ok := strings.CutPrefix(s, "answer "); ok {
			out = append(out, a)
		}
	}
	return strings.Join(out, " | ")
}

// It is broken off as the speech begins; memory says by whom; the thought comes
// with the words, at any length of row and any attention.
func TestALastingActGivesWayToSpeech(t *testing.T) {
	t.Parallel()
	for _, acts := range []int{1, 4} {
		body := lastingBody(10 * time.Second)
		r := reading(t, body, acts, nil, "book__read", "speak_aloud", "skip_turn")
		r.speaks("u1", pasha, "start-of-input", nil)
		eventually(t, "broken off", func() bool { return r.answers() == "Broken off before its end: pasha began to speak." })
		time.Sleep(200 * time.Millisecond)
		if n := len(r.model.got()); n != 1 {
			t.Fatalf("asked %d times before the words came", n)
		}
		r.speaks("u1", pasha, "recognition-complete", map[string]any{"text": "Ann, are you there?"})
		eventually(t, "she answers", func() bool { return strings.HasPrefix(body.did(), "book__read speak_aloud") })
		all := strings.Join(messagesOf(r.model.got()[1]), "\n")
		if !strings.Contains(all, "Broken off before its end: pasha began to speak.") || !strings.Contains(all, "Ann, are you there?") {
			t.Fatalf("asked with: %s", all)
		}
		if c := r.mind.Counts.Snapshot(); c["interrupted"] != 1 || c["act_errors"] != 0 {
			t.Fatalf("counts: %v", c)
		}
	}
}

// What is not marked goes on through a voice and through urgency, as does a
// marked one through its own voice, a channel that starts no thought, what is
// no speech, and a backchannel, with its start or without.
func TestWhatBreaksNothingOff(t *testing.T) {
	t.Parallel()
	bc, _ := BuildBackchannel(&BackchannelSpec{List: map[string][]string{"*": {"mhm"}}})
	for name, c := range map[string]struct {
		tool string
		tune func(*Config)
		what func(*rig)
	}{
		"not marked": {"web__search", nil, func(r *rig) {
			r.speaks("u1", pasha, "start-of-input", nil)
			r.speaks("u1", pasha, "recognition-complete", map[string]any{"text": "Ann?"})
			r.signal("s1", "a bell", "high")
		}},
		"her own voice": {"book__read", nil, func(r *rig) {
			r.speaks("u1", "urn:body:ann:", "start-of-input", nil)
			r.speaks("u1", "urn:body:ann:", "recognition-complete", map[string]any{"text": "well"})
		}},
		"a quiet channel": {"book__read", func(c *Config) { c.Quiet = map[string]bool{"radio": true} }, func(r *rig) {
			r.send("/senses/radio", "speechrecog"+tail, map[string]any{"request_id": "x", "input_type": "speech", "text": "news", "started_at": stamp(time.Now())})
		}},
		"no speech": {"book__read", nil, func(r *rig) { r.signal("s1", "a violin", ""); r.room(1, "a lamp") }},
		"what is there in words": {"book__read", nil, func(r *rig) {
			r.speaks("u1", pasha, "recognition-complete", map[string]any{"text": "a sign", "is_state": true})
		}},
		"a backchannel": {"book__read", func(c *Config) { c.Backchannel = bc }, func(r *rig) {
			r.speaks("u1", pasha, "start-of-input", nil)
			time.Sleep(400 * time.Millisecond)
			r.speaks("u1", pasha, "recognition-complete", map[string]any{"text": "Mhm."})
			r.speaks("u2", pasha, "recognition-complete", map[string]any{"text": "mhm"})
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			body := lastingBody(1200 * time.Millisecond)
			r := rowRig(t, 1, body, callsInTurn(c.tool, "skip_turn"), c.tune)
			r.hearNow("u0", "here is a book")
			eventually(t, "the act begins", func() bool { return body.did() == c.tool })
			c.what(r)
			eventually(t, "the act is done", func() bool { return r.answers() != "" })
			if got := r.answers(); !strings.HasPrefix(got, `{"done":"`+c.tool) || r.mind.Counts.Interrupted.Load() != 0 {
				t.Fatalf("answered %q", got)
			}
		})
	}
}

// Where there are backchannels: by its words, or when it has gone on for longer
// than a start is believed.
func TestALastingActWhereThereAreBackchannels(t *testing.T) {
	t.Parallel()
	bc, _ := BuildBackchannel(&BackchannelSpec{List: map[string][]string{"*": {"mhm"}}})
	tune := func(c *Config) { c.Backchannel, c.MaxWait = bc, 600*time.Millisecond }
	r := reading(t, lastingBody(10*time.Second), 1, tune, "book__read", "skip_turn")
	r.speaks("u1", pasha, "start-of-input", nil)
	time.Sleep(250 * time.Millisecond)
	if r.answers() != "" {
		t.Fatal("broken off before it was known for no backchannel")
	}
	eventually(t, "broken off", func() bool { return r.answers() == "Broken off before its end: pasha began to speak." })

	r = reading(t, lastingBody(10*time.Second), 1, tune, "book__read", "skip_turn")
	r.speaks("u1", pasha, "start-of-input", nil)
	r.speaks("u1", pasha, "recognition-complete", map[string]any{"text": "Ann?"})
	eventually(t, "broken off", func() bool { return strings.HasPrefix(r.answers(), "Broken off before its end: pasha spoke.") })
}

// A percept at high, and one that cancels any act, told in words; an act that is
// not marked is cancelled as ever.
func TestALastingActAndUrgency(t *testing.T) {
	t.Parallel()
	r := reading(t, lastingBody(10*time.Second), 1, nil, "book__read", "skip_turn")
	r.signal("s1", "a bell", "high")
	eventually(t, "broken off", func() bool {
		return strings.HasPrefix(r.answers(), "Broken off before its end: something urgent came from orchestra.")
	})
	r = reading(t, lastingBody(10*time.Second), 1, nil, "book__read", "skip_turn")
	r.signal("s1", "a bell", "critical")
	eventually(t, "broken off", func() bool {
		return strings.HasPrefix(r.answers(), "Broken off before its end: something urgent came from orchestra.")
	})
	r = reading(t, lastingBody(10*time.Second), 1, nil, "web__search", "skip_turn")
	r.signal("s1", "a bell", "critical")
	eventually(t, "cancelled", func() bool { return strings.HasPrefix(r.answers(), "cancelled") })
}

// Spoken to while the model still thinks: the page is not begun.
func TestALastingActIsNotBegunWhenSomebodySpoke(t *testing.T) {
	t.Parallel()
	body := lastingBody(10 * time.Second)
	r := newRigWith(t, func(c *Config) { c.ActsInRow, c.Recall = 4, 20 }, func(r *rig) {
		r.model.answer = callsInTurn("book__read", "speak_aloud", "skip_turn")
		r.model.hold = make(chan struct{})
		r.mind.Body = &Body{URL: body.url(t)}
	})
	r.see("u0", "a book lies here", time.Now().UTC(), "")
	eventually(t, "the model asked", func() bool { return r.model.held.Load() == 1 })
	r.speaks("u1", pasha, "recognition-complete", map[string]any{"text": "Ann?"})
	time.Sleep(100 * time.Millisecond)
	close(r.model.hold)
	eventually(t, "she answers", func() bool { return strings.HasPrefix(body.did(), "speak_aloud") })
	if got := r.answers(); !strings.HasPrefix(got, "Not begun: pasha spoke.") {
		t.Fatalf("answered %q", got)
	}
}

// Broken off by a noise, with no words: the row goes on from it, and not before
// the voice has ended, however long it lasts.
func TestALastingActBrokenOffByNothing(t *testing.T) {
	t.Parallel()
	body := lastingBody(10 * time.Second)
	r := reading(t, body, 4, func(c *Config) { c.MaxWait = 200 * time.Millisecond }, "book__read", "skip_turn")
	r.speaks("u1", pasha, "start-of-input", nil)
	eventually(t, "broken off", func() bool { return r.answers() != "" })
	time.Sleep(600 * time.Millisecond)
	if n := len(r.model.got()); n != 1 {
		t.Fatalf("asked %d times while they speak", n)
	}
	r.speaks("u1", pasha, "recognition-complete", map[string]any{"completion_cause": "no-match"})
	eventually(t, "she goes on", func() bool { return body.did() == "book__read skip_turn" })
}

// Asleep, nobody reads.
func TestALastingActAndSleep(t *testing.T) {
	t.Parallel()
	r := reading(t, lastingBody(10*time.Second), 4, nil, "book__read", "skip_turn")
	r.fellAsleep()
	eventually(t, "broken off", func() bool { return r.answers() == "Broken off before its end: you fell asleep." })
	r.quiet(1)
}

func TestALastingActOverItsTime(t *testing.T) {
	t.Parallel()
	r := reading(t, lastingBody(10*time.Second), 1, func(c *Config) { c.ActTimeout = 300 * time.Millisecond }, "book__read", "skip_turn")
	eventually(t, "over", func() bool { return r.answers() == "Broken off before its end: it took too long." })
}

// In a row, what lasts does not begin while who spoke waits for an answer: it is
// refused, the same tools still offered, and may be taken up again after she
// has answered, or has let it pass.
func TestWhoSpokeIsAnsweredBeforeALastingAct(t *testing.T) {
	t.Parallel()
	for _, instead := range []string{"speak_aloud", "skip_turn"} {
		for _, stream := range []bool{false, true} {
			body := lastingBody(300 * time.Millisecond)
			calls := []string{"web__search", "book__read", instead, "book__read", "skip_turn"}
			model := &fakeStream{script: func(k int) []step {
				return []step{callStart(0, "call_"+strconv.Itoa(k), calls[min(k, len(calls))-1], `{"text":"words"}`, 0), done()}
			}}
			r := rowRig(t, 6, body, callsInTurn(calls...), nil)
			got := r.model.got
			if stream {
				ms := httptest.NewServer(model)
				t.Cleanup(ms.Close)
				r.mind.SetPolicy(&Policy{Model: Model{URL: ms.URL + "/v1", Name: "brain"}, Stream: true})
				got = model.got
			}
			r.hearNow("u1", "forgive me, what is the goose's name?")
			want := "web__search " + instead + " book__read skip_turn"
			eventually(t, "the page read after", func() bool { return body.did() == want })
			time.Sleep(300 * time.Millisecond)
			reqs := got()
			if len(reqs) != 5 {
				t.Fatalf("%s, stream %v: asked %d times", instead, stream, len(reqs))
			}
			if !within(messagesOf(reqs[1]), messagesOf(reqs[2])) || !reflect.DeepEqual(reqs[1]["tools"], reqs[2]["tools"]) {
				t.Fatalf("%s, stream %v: asked once more it does not begin as before", instead, stream)
			}
			if said := textOf(lastMessage(reqs[2])); !strings.HasPrefix(said, "error: book__read was not done: it takes long.") ||
				!strings.HasSuffix(said, "After that you can call book__read.") {
				t.Fatalf("refused with %q", said)
			}
			if kept := strings.Join(r.kept(), "\n"); strings.Count(kept, "call book__read") != 1 || strings.Contains(kept, "was not done") {
				t.Fatalf("remembered: %s", kept)
			}
		}
	}
}

// She insists: the row ends, and the next percept finds nobody waiting.
func TestALastingActInsistedOn(t *testing.T) {
	t.Parallel()
	body := lastingBody(50 * time.Millisecond)
	r := rowRig(t, 4, body, callsInTurn("book__read", "book__read", "book__read", "skip_turn"), nil)
	r.hearNow("u1", "what is the goose's name?")
	r.quiet(2)
	if body.did() != "" {
		t.Fatalf("did %s", body.did())
	}
	r.see("v1", "a lamp", time.Now().UTC(), "")
	eventually(t, "she reads", func() bool { return body.did() == "book__read skip_turn" })
}

// It is not refused where no row could come back to it, to a person at a seat,
// with no mouth to answer, and when nobody spoke.
func TestALastingActIsNotPutOff(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		acts int
		tune func(*rig, *handyBody)
		sees bool
	}{
		"one act a thought": {acts: 1},
		"a seat": {acts: 4, tune: func(r *rig, _ *handyBody) {
			p := *r.mind.Policy()
			p.Seat = true
			r.mind.SetPolicy(&p)
		}},
		"no mouth":     {acts: 4, tune: func(_ *rig, b *handyBody) { b.srv.RemoveTools(Mouth) }},
		"nobody spoke": {acts: 4, sees: true},
	} {
		t.Run(name, func(t *testing.T) {
			body := lastingBody(50 * time.Millisecond)
			r := rowRig(t, c.acts, body, callsInTurn("book__read", "skip_turn"), nil)
			if c.tune != nil {
				c.tune(r, body)
			}
			if c.sees {
				r.see("u1", "a lamp", time.Now().UTC(), "")
			} else {
				r.hearNow("u1", "what is the goose's name?")
			}
			eventually(t, "she reads", func() bool { return strings.HasPrefix(body.did(), "book__read") })
			if n := r.mind.Counts.IgnoredCalls.Load(); n != 0 {
				t.Fatalf("%d calls refused", n)
			}
		})
	}
}

// At a realtime seat the same, and the turn goes on.
func TestALastingActAtARealtimeSeat(t *testing.T) {
	t.Parallel()
	r, door := liveRig(t, lastingBody(10*time.Second), nil)
	r.turn(door, "a turn", func(s *seatTurn) bool { return strings.Contains(toolNames(s.req), "book__read") })
	eventually(t, "answered", func() bool { return door.says("book__read", "") })
	r.turn(door, "a turn with the act in it", func(s *seatTurn) bool {
		return strings.Contains(strings.Join(r.kept(), " "), "call book__read")
	})
	time.Sleep(200 * time.Millisecond)
	r.speaks("u1", pasha, "start-of-input", nil)
	eventually(t, "broken off", func() bool { return r.answers() == "Broken off before its end: pasha began to speak." })
}
