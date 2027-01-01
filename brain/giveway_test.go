package brain

import (
	"context"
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
	r.hearNow("u0", "here is a book")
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
	body := lastingBody(10 * time.Second)
	r := newRigWith(t, func(c *Config) { c.ActsInRow, c.Recall = 4, 20 }, func(r *rig) {
		r.model.answer = callsInTurn("book__read", "speak_aloud", "skip_turn")
		r.model.hold = make(chan struct{})
		r.mind.Body = &Body{URL: body.url(t)}
	})
	r.hearNow("u0", "here is a book")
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
	r := reading(t, lastingBody(10*time.Second), 4, nil, "book__read", "skip_turn")
	r.fellAsleep()
	eventually(t, "broken off", func() bool { return r.answers() == "Broken off before its end: you fell asleep." })
	r.quiet(1)
}

func TestALastingActOverItsTime(t *testing.T) {
	r := reading(t, lastingBody(10*time.Second), 1, func(c *Config) { c.ActTimeout = 300 * time.Millisecond }, "book__read", "skip_turn")
	eventually(t, "over", func() bool { return r.answers() == "Broken off before its end: it took too long." })
}

// At a realtime seat the same, and the turn goes on.
func TestALastingActAtARealtimeSeat(t *testing.T) {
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
