package brain

import (
	"strings"
	"testing"
	"time"
)

// signal is one sound of one named source, at an urgency ("" says none):
// every case below is one channel and one source, only the urgency differs.
func (r *rig) signal(id, text, urgency string) {
	at := time.Now().UTC().Truncate(time.Millisecond)
	data := map[string]any{"request_id": id, "completion_cause": "success", "text": text, "input_type": "sound",
		"source": "urn:hall:orchestra:", "started_at": stamp(at), "ended_at": stamp(at)}
	if urgency != "" {
		data["urgency"] = urgency
	}
	r.send("/senses/hearing", "soundrecog.recognition-complete", data)
}

// thinkingRig is a brain with its first thought asked and not answered.
func thinkingRig(t *testing.T, body *fakeBody) *rig {
	t.Helper()
	r := attentionRig(t, body)
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.said("utt-1", "Алло?", "ru", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	eventually(t, "the model asked", func() bool { return r.model.held.Load() == 1 })
	return r
}

func TestParseUrgency(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]struct {
		u    Urgency
		said bool
	}{
		`"low"`: {Low, true}, `"normal"`: {Normal, true}, `"high"`: {High, true}, `"critical"`: {Critical, true},
		``: {Normal, false}, `null`: {Normal, false}, `"HIGH"`: {Normal, false}, `"soon"`: {Normal, false}, `7`: {Normal, false},
	} {
		if u, said := parseUrgency([]byte(raw)); u != want.u || said != want.said {
			t.Errorf("%s: %v %v", raw, u, said)
		}
	}
	// It is never told to the model, nor makes an empty recognition tell something.
	ev, err := ParseEvent(fields(t, "/senses/hearing", "keyrecog.recognition-complete", map[string]any{
		"request_id": "k", "input_type": "keys", "urgency": "high", "started_at": stamp(t0)}), t0)
	if err != nil || ev.Urgency != High || !ev.Percept.Empty() {
		t.Fatalf("%+v %v", ev, err)
	}
}

func TestTheRecognitionRaisesAndDoesNotLower(t *testing.T) {
	t.Parallel()
	said := func(u Urgency) Event { return Event{Urgency: u, UrgencySaid: true} }
	for _, c := range []struct {
		start *begun
		rec   Event
		want  Urgency
	}{
		{nil, Event{}, Normal},
		{nil, said(Low), Low},
		{&begun{}, said(Low), Normal},
		{&begun{}, said(High), High},
		{&begun{urgency: High, said: true}, Event{}, High},
		{&begun{urgency: High, said: true}, said(Low), High},
		{&begun{urgency: Low, said: true}, Event{}, Low},
		{&begun{urgency: Low, said: true}, said(Low), Low},
		{&begun{urgency: Low, said: true}, said(Critical), Critical},
	} {
		if got := urgencyOf(c.rec, c.start); got != c.want {
			t.Errorf("%+v then %+v: %v, want %v", c.start, c.rec, got, c.want)
		}
	}
}

// What an urgency does to a channel's own level, and at a seat.
func TestAttentionOfAnUrgency(t *testing.T) {
	t.Parallel()
	m := &Mind{Cfg: Config{Attention: map[string]Level{"door": Interrupt, "hearing.speech": Reframe}}}
	plain, seat := &Policy{}, &Policy{Seat: true}
	for _, c := range []struct {
		channel, kind string
		u             Urgency
		pol           *Policy
		want          Level
	}{
		{"sight", "video", Normal, plain, Next},
		{"sight", "video", High, plain, Reframe},
		{"sight", "video", Critical, plain, Interrupt},
		{"hearing", "speech", Low, plain, Next},
		{"hearing", "level", High, plain, Reframe}, // a line that says it is urgent is
		{"door", "", Low, plain, Next},
		{"door", "", High, plain, Interrupt}, // the channel's own is higher
		{"sight", "video", High, seat, Next},
		{"door", "", High, seat, Interrupt},
		{"sight", "video", Critical, seat, Interrupt},
	} {
		if got := m.attentionOf(c.channel, c.kind, c.u, c.pol); got != c.want {
			t.Errorf("%s.%s %v seat=%v: %v, want %v", c.channel, c.kind, c.u, c.pol.Seat, got, c.want)
		}
	}
}

// Nothing in flight: low starts no thought and goes with the next; high and
// critical start one, on a channel that starts none itself.
func TestUrgencyWithNothingInFlight(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(c *Config) { c.MaxWait = 200 * time.Millisecond })
	r.signal("s-1", "foil rustles", "low")
	time.Sleep(500 * time.Millisecond)
	if n := len(r.model.got()); n != 0 {
		t.Fatalf("low started %d thoughts", n)
	}
	r.signal("s-2", "a violin", "")
	eventually(t, "a thought", func() bool { return len(r.model.got()) == 1 })
	if texts := strings.Join(userTexts(r.model.got()[0]), "\n"); !strings.Contains(texts, "foil") || !strings.Contains(texts, "violin") {
		t.Fatalf("the thought: %s", texts)
	}
	for _, u := range []string{"high", "critical"} {
		t.Run(u, func(t *testing.T) {
			r := newRig(t, func(c *Config) { c.Quiet = map[string]bool{"hearing": true} })
			r.signal("s-1", "a violin", "")
			time.Sleep(200 * time.Millisecond)
			if len(r.model.got()) != 0 {
				t.Fatal("a quiet channel started a thought")
			}
			r.signal("s-2", "a drum", u)
			eventually(t, "a thought", func() bool { return len(r.model.got()) == 1 })
		})
	}
}

// A thought in flight: low and an event that says nothing wait for the next;
// high and critical start it over, and nothing of its answer is acted.
func TestUrgencyWithAThoughtInFlight(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		urgency  string
		reframed bool
	}{{"low", false}, {"", false}, {"normal", false}, {"high", true}, {"critical", true}} {
		t.Run("urgency "+c.urgency, func(t *testing.T) {
			body := &fakeBody{}
			r := thinkingRig(t, body)
			r.signal("s-1", "угу", c.urgency) // a listed backchannel: urgent, it is a turn all the same
			if c.reframed {
				eventually(t, "the thought asked anew", func() bool { return r.model.held.Load() == 2 })
				close(r.model.hold)
				eventually(t, "an answer", func() bool { return len(r.model.got()) >= 1 && len(body.got()) == 1 })
				if n := r.mind.Counts.Reframed.Load(); n != 1 {
					t.Fatalf("reframed %d", n)
				}
				reqs := r.model.got()
				if texts := strings.Join(userTexts(reqs[len(reqs)-1]), "\n"); !strings.Contains(texts, "Алло") || !strings.Contains(texts, "угу") {
					t.Fatalf("framed anew: %s", texts)
				}
				return
			}
			time.Sleep(150 * time.Millisecond)
			close(r.model.hold)
			eventually(t, "the first answer acted", func() bool { return len(body.got()) >= 1 })
			if c := r.mind.Counts.Snapshot(); c["reframed"] != 0 || c["held"] != 0 {
				t.Fatalf("counts: %v", c)
			}
		})
	}
}

// An act in flight: only critical cancels it.
func TestUrgencyWithAnActInFlight(t *testing.T) {
	t.Parallel()
	body := &slowBody{}
	r := newRigWith(t, nil, func(r *rig) {
		r.model.answer = func(k int) map[string]any {
			if k == 1 {
				return map[string]any{"role": "assistant", "content": "", "tool_calls": []any{toolCall("call_1", "walk", `{}`)}}
			}
			return map[string]any{"role": "assistant", "content": "shots!"}
		}
		r.mind.Body = &Body{URL: body.server(t).URL}
	})
	r.signal("s-1", "a waltz", "")
	eventually(t, "walking", func() bool { return body.walking.Load() == 1 })
	for i, u := range []string{"low", "", "high"} {
		r.signal("w-"+string(rune('0'+i)), "a sound "+u, u)
	}
	time.Sleep(200 * time.Millisecond)
	if n := r.mind.Counts.Interrupted.Load(); n != 0 || len(r.log.lines("act")) != 0 {
		t.Fatalf("the act did not go on: %d", n)
	}
	r.signal("s-2", "a shot", "critical")
	eventually(t, "the act cancelled", func() bool { return len(r.log.lines("act")) == 1 })
	if act := r.log.lines("act")[0]; act["interrupted"] != true {
		t.Fatalf("act: %v", act)
	}
	eventually(t, "the next thought", func() bool { return len(r.model.got()) == 2 })
	if texts := strings.Join(userTexts(r.model.got()[1]), "\n"); !strings.Contains(texts, "a shot") || !strings.Contains(texts, "a sound high") {
		t.Fatalf("the next thought: %s", texts)
	}
}

// A phrase open, nothing in flight: high waits for its end, or for max wait.
func TestHighWaitsForTheOpenPhrase(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil) // max wait 2s
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.speechStart("utt-1", now)
	r.signal("s-1", "a mailbox", "high")
	time.Sleep(300 * time.Millisecond)
	if len(r.model.got()) != 0 {
		t.Fatal("thought in the middle of the phrase")
	}
	r.said("utt-1", "Leave a message", "en", now, now.Add(300*time.Millisecond))
	eventually(t, "a thought at its end", func() bool { return len(r.model.got()) == 1 })

	r = newRig(t, func(c *Config) { c.MaxWait = 300 * time.Millisecond })
	r.speechStart("utt-1", now)
	r.signal("s-1", "a mailbox", "high")
	eventually(t, "a thought at max wait", func() bool { return len(r.model.got()) == 1 })
}

// A phrase open, a thought in flight: high withdraws it once the phrase is over.
func TestHighWithdrawsAtThePhrasesEnd(t *testing.T) {
	t.Parallel()
	r := thinkingRig(t, &fakeBody{})
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.speechStart("utt-2", now)
	r.signal("s-1", "a mailbox", "high")
	time.Sleep(200 * time.Millisecond)
	if n := r.mind.Counts.Reframed.Load(); n != 0 {
		t.Fatal("withdrawn in the middle of the phrase")
	}
	r.said("utt-2", "угу", "ru", now, now.Add(200*time.Millisecond))
	eventually(t, "asked anew", func() bool { return r.model.held.Load() == 2 })
	close(r.model.hold)
}

// A phrase open: critical starts a thought at once, and that phrase holds
// neither its answer while open nor by its end; with a thought in flight it
// is withdrawn at once. A later onset holds the thought as any.
func TestCriticalPassesTheOpenPhrase(t *testing.T) {
	t.Parallel()
	for _, inFlight := range []bool{false, true} {
		name := "idle"
		if inFlight {
			name = "thinking"
		}
		t.Run(name, func(t *testing.T) {
			body := &fakeBody{}
			r := attentionRig(t, body)
			now := time.Now().UTC().Truncate(time.Millisecond)
			asked := int32(1)
			if inFlight {
				r.said("utt-1", "Алло?", "ru", now.Add(-time.Second), now)
				eventually(t, "the model asked", func() bool { return r.model.held.Load() == 1 })
				asked = 2
			}
			r.speechStart("utt-2", now)
			sent := time.Now()
			r.signal("s-1", "a shot", "critical")
			eventually(t, "asked at once", func() bool { return r.model.held.Load() == asked })
			if took := time.Since(sent); took > time.Second {
				t.Fatalf("asked after %v", took)
			}
			// The phrase ends while the thought is made: it is not withdrawn.
			r.said("utt-2", "Leave a message", "en", now, now.Add(300*time.Millisecond))
			time.Sleep(150 * time.Millisecond)
			if n := r.model.held.Load(); n != asked {
				t.Fatalf("the phrase's end withdrew it: asked %d", n)
			}
			// Another phrase begins after it: that one holds.
			held := r.mind.Counts.Held.Load()
			r.speechStart("utt-3", now)
			eventually(t, "held by a later onset", func() bool { return r.mind.Counts.Held.Load() == held+1 })
			r.said("utt-3", "угу", "ru", now, now.Add(200*time.Millisecond))
			close(r.model.hold)
			eventually(t, "acted", func() bool { return len(body.got()) >= 1 })
		})
	}
}

// The answer of a thought critical started is acted with the phrase still open.
func TestCriticalActsOverTheOpenPhrase(t *testing.T) {
	t.Parallel()
	body := &fakeBody{}
	r := attentionRig(t, body)
	close(r.model.hold)
	r.speechStart("utt-1", time.Now().UTC())
	sent := time.Now()
	r.signal("s-1", "a shot", "critical")
	eventually(t, "acted", func() bool { return len(body.got()) == 1 })
	if took := time.Since(sent); took > time.Second {
		t.Fatalf("acted after %v", took)
	}
	if n := r.mind.Counts.Held.Load(); n != 0 {
		t.Fatalf("held %d", n)
	}
}

// At a seat: high waits, critical stops acts only; a turn stays under the
// person's fingers.
func TestUrgencyAtASeat(t *testing.T) {
	t.Parallel()
	for _, u := range []string{"high", "critical"} {
		t.Run(u, func(t *testing.T) {
			body := &fakeBody{}
			r := attentionRig(t, body)
			p := *r.mind.Policy()
			p.Seat = true
			r.mind.SetPolicy(&p)
			r.signal("s-0", "a violin", "")
			eventually(t, "the turn open", func() bool { return r.model.held.Load() == 1 })
			r.signal("s-1", "a shot", u)
			time.Sleep(200 * time.Millisecond)
			if c := r.mind.Counts.Snapshot(); c["held"] != 0 || c["reframed"] != 0 || r.model.held.Load() != 1 {
				t.Fatalf("the turn was touched: %v", c)
			}
			close(r.model.hold)
			eventually(t, "the answer acted", func() bool { return len(body.got()) >= 1 })
		})
	}
}
