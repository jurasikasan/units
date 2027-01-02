package body

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// UNIT-285: a sense restarted keeps no session and tells nobody. Its bodies
// find it out by asking, with nothing said or shown meanwhile, and open their
// sessions again; the organs, their taps and whoever is paired with them stay.
func TestASenseRestartedWithoutAWord(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing, sight := &fakeSense{kind: "hearing"}, &fakeSense{kind: "sight"}
	hs, ss := hearing.server(), sight.server()
	defer hs.Close()
	defer ss.Close()
	a := startBody(t, rdb, Config{Name: "a", HearingURL: hs.URL, SightURL: ss.URL})
	eventually(t, "an ear and an eye", func() bool { return senseOn(a.body, "ear") && senseOn(a.body, "eye") })
	was := a.body.Self()
	tap := newSink(t, 1)
	putTap(t, a, "ear/taps/l", map[string]any{"to": tap.addr()}, http.StatusCreated)

	// While it is there it is asked, and nothing comes of that.
	eventually(t, "both asked", func() bool { return hearing.checked() > 1 && sight.checked() > 1 })
	if hearing.openCount() != 1 || len(hearing.posted()) != 0 || a.body.Organs()["ear"].Counts["in"] != 0 {
		t.Fatalf("a check left something: opens %d, posted %v, %v", hearing.openCount(), hearing.posted(), a.body.Organs()["ear"].Counts)
	}

	// Down: told in the organ's view, the session kept, since it may be there yet.
	hearing.fall()
	eventually(t, "the ear's sense silent", func() bool { v := a.body.Organs()["ear"]; return v.Answers != nil && !*v.Answers })
	if v := a.body.Organs(); v["eye"].Answers != nil || v["ear"].Session != "hs-1" || a.body.Counts.Lost.Load() != 0 {
		t.Fatalf("while hearing is down: %+v, lost %d", v, a.body.Counts.Lost.Load())
	}
	hearing.restart()
	eventually(t, "hearing opened again", func() bool { return a.body.Organs()["ear"].Session == "hs-2" })
	sight.restart()
	eventually(t, "sight opened again", func() bool { return a.body.Organs()["eye"].Session == "sg-2" })

	v, now := a.body.Organs(), a.body.Self()
	if v["ear"].Answers != nil || a.body.Counts.Lost.Load() != 2 || hearing.openCount() != 2 || sight.openCount() != 2 {
		t.Fatalf("after: %+v, lost %d", v, a.body.Counts.Lost.Load())
	}
	if now.Ears[0].AudioIn != was.Ears[0].AudioIn || now.Ears[0].HearingIn != was.Ears[0].HearingIn || now.Eyes[0].VideoIn != was.Eyes[0].VideoIn {
		t.Fatalf("an organ moved: %+v, was %+v", now, was)
	}
	pkt := rtp(1, 1, 1, "x")
	sendUDP(t, now.Ears[0].AudioIn, pkt)
	if hearing.sinkOf(1).next(2*time.Second) == nil || tap.next(2*time.Second) == nil {
		t.Fatal("the sound does not reach the new session and the tap")
	}
	publish(t, rdb, HearingStream, "/senses/hearing", "speechrecog.recognition-complete", "hs-2", map[string]any{"text": "hi"})
	eventually(t, "perceived again, under the same label", func() bool {
		all := entries(t, rdb, "body_a_events")
		e := all[len(all)-1]
		return e["ce_type"] == endOfSpeech && e["ce_source"] == "/bodies/a/hearing"
	})
	life := map[string]int{}
	for _, e := range allEntries(t, rdb, "body_a_events") {
		life[e["ce_type"].(string)]++
	}
	if life[senseDetached] != 2 || life[senseAttached] != 4 {
		t.Fatalf("told on the stream: %v", life)
	}
}

// A pack refused for want of its session is noticed at once, whatever the
// interval of the checks; its sender is told no sense is there, not that the
// body is not. A 404 of somebody else's says nothing of the session.
func TestALostSessionIsNoticedByAPack(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing"}
	hs := hearing.server()
	defer hs.Close()
	h := startHost(t, rdb, "bodies", HostConfig{HearingURL: hs.URL, SenseCheck: time.Hour})
	if _, _, err := h.host.Put("a", Spec{Senses: []string{"hearing"}}); err != nil {
		t.Fatal(err)
	}
	b := h.host.Body("a")
	eventually(t, "an ear", func() bool { return senseOn(b, "ear") })
	post := func() int {
		code, _, err := b.ReadyIn(context.Background(), "ear", "application/senml+json", []byte(`[{"bn":"urn:body:b:","n":"speech","vs":"hi"}]`))
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	hearing.restart()
	if code := post(); code != http.StatusServiceUnavailable {
		t.Fatalf("to a sense that lost the session: %d", code)
	}
	eventually(t, "opened again", func() bool { return b.Organs()["ear"].Session == "hs-2" })
	if code := post(); code != http.StatusAccepted {
		t.Fatalf("after: %d", code)
	}
	if sessionGone(http.StatusNotFound, []byte("404 page not found")) {
		t.Fatal("a stranger's 404 taken for the sense's")
	}
}

// Whoever was speaking when hearing went is reported no more: a body with
// barge_in is not kept silent for it.
func TestALostSessionEndsWhoWasSpeaking(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing, speaking := &fakeSense{kind: "hearing"}, &fakeSpeaking{rdb: rdb}
	hs, sp := hearing.server(), speaking.server()
	defer hs.Close()
	defer sp.Close()
	h := startHost(t, rdb, "bodies", HostConfig{HearingURL: hs.URL, SpeakingURL: sp.URL})
	if _, _, err := h.host.Put("a", Spec{Senses: []string{"hearing"}, Voice: "v", BargeIn: true}); err != nil {
		t.Fatal(err)
	}
	b := h.host.Body("a")
	eventually(t, "an ear", func() bool { return senseOn(b, "ear") })
	publish(t, rdb, HearingStream, "/senses/hearing", startOfSpeech, "hs-1", map[string]any{"source": "urn:body:b:", "request_id": "utt-1"})
	eventually(t, "another speaking", b.othersTalking)
	hearing.restart()
	eventually(t, "nobody speaking", func() bool { return !b.othersTalking() })
}
