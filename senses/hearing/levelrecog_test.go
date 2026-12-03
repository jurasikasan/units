package hearing

import (
	"context"
	"strings"
	"testing"
	"time"
)

func levelEvents(evs []Event, finding string) []Event {
	var out []Event
	for _, ev := range evs {
		if ev.Type == TypeLevelRecognitionComplete && ev.Data["finding"] == finding {
			out = append(out, ev)
		}
	}
	return out
}

func atOffset(t *testing.T, ev Event, key string, from time.Time) time.Duration {
	t.Helper()
	ts, err := time.Parse(time.RFC3339Nano, ev.Data[key].(string))
	if err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	return ts.Sub(from)
}

// A level-only session: sound, a silence past the session's minimum, sound.
// The silence is a start-of-input and its recognition-complete, placed on the
// RTP timeline; the level comes every interval; nothing of speech is made.
func TestLevelSilenceAndLevel(t *testing.T) {
	vf := newVADFake()
	h := newHarness(t, func(c *Config) {
		c.VADKind = "silero"
		c.VADURL = vf.URL
	})
	id, addr := h.openWith(t, Options{Recognize: []string{"level"},
		LevelSilence: time.Second, LevelInterval: 500 * time.Millisecond})
	s := newSender(t, addr, 0x1E7E1)
	s.tone(0, 8000, 0, 0.5)
	s.silence(0, 0.5, 1.5) // μ-law 0xFF: digital silence
	s.tone(0, 8000, 2.0, 0.5)
	h.waitType(t, TypeLevelRecognitionComplete, 4, 5*time.Second)
	evs := h.closeAndWait(t, id)

	var starts []Event
	for _, ev := range evs {
		switch {
		case ev.Type == TypeLevelStartOfInput:
			starts = append(starts, ev)
		case strings.HasPrefix(ev.Type, "speechrecog.") && ev.Type != TypeSessionClosed:
			t.Fatalf("a level-only session reported %+v", ev)
		}
	}
	silences := levelEvents(evs, FindingSilence)
	if len(starts) != 1 || len(silences) != 1 {
		t.Fatalf("starts %+v, silences %+v; want one silence", starts, silences)
	}
	st, done := starts[0].Data, silences[0].Data
	if st["request_id"] != done["request_id"] || !strings.HasPrefix(done["request_id"].(string), "level-") {
		t.Fatalf("request ids %v and %v", st["request_id"], done["request_id"])
	}
	wantStart := map[string]any{"session_id": id, "source": "0001e7e1", "input_type": "level", "finding": "silence"}
	for k, v := range wantStart {
		if st[k] != v || done[k] != v {
			t.Fatalf("%s: start %v, complete %v, want %v", k, st[k], done[k], v)
		}
	}
	if len(st) != 6 || len(done) != 10 || done["completion_cause"] != CauseSuccess {
		t.Fatalf("fields: start-of-input %v, recognition-complete %v", st, done)
	}
	if d := atOffset(t, silences[0], "started_at", s.firstAt) - 500*time.Millisecond; absDur(d) > 25*time.Millisecond {
		t.Fatalf("silence started %v off", d)
	}
	if d := atOffset(t, silences[0], "ended_at", s.firstAt) - 2000*time.Millisecond; absDur(d) > 25*time.Millisecond {
		t.Fatalf("silence ended %v off", d)
	}
	if done["level_dbfs"] != -96.0 || done["peak_dbfs"] != -96.0 {
		t.Fatalf("digital silence at %v / %v dBFS", done["level_dbfs"], done["peak_dbfs"])
	}
	// The level every 500 ms: the tone's windows loud, the silence's at the
	// floor, in order on the timeline.
	levels := levelEvents(evs, FindingLevel)
	if len(levels) < 5 {
		t.Fatalf("%d level windows, want 5 over 2.5 s", len(levels))
	}
	for i, ev := range levels {
		lv := ev.Data["level_dbfs"].(float64)
		from := atOffset(t, ev, "started_at", s.firstAt)
		loud := from < 400*time.Millisecond || from >= 1900*time.Millisecond // windows start every 500 ms, give or take the wall clock
		if loud != (lv > -20) {
			t.Fatalf("window %d from %v at %v dBFS", i, from, lv)
		}
		if i > 0 && atOffset(t, levels[i-1], "ended_at", s.firstAt) > from {
			t.Fatalf("window %d overlaps the one before", i)
		}
	}
	h.stt.mu.Lock()
	sttCalls := len(h.stt.wavLens)
	h.stt.mu.Unlock()
	vf.mu.Lock()
	vadCalls := len(vf.bodyLens) + vf.deletes
	vf.mu.Unlock()
	if sttCalls != 0 || vadCalls != 0 {
		t.Fatalf("a level-only session reached STT %d times, the VAD engine %d times", sttCalls, vadCalls)
	}
}

// The threshold is the session's: a quiet line (about -44 dBFS) is silence
// under -40 and sound under -50.
func TestLevelThresholdIsTheSessions(t *testing.T) {
	for _, tc := range []struct {
		dbfs    float64
		silence bool
	}{{-40, true}, {-50, false}} {
		h := newHarness(t, nil)
		id, addr := h.openWith(t, Options{Recognize: []string{"level"},
			LevelSilenceDBFS: tc.dbfs, LevelSilence: 500 * time.Millisecond, LevelInterval: time.Hour})
		s := newSender(t, addr, 0x7)
		s.tone(0, 300, 0, 1.0)
		s.tone(0, 8000, 1.0, 0.2)
		evs := h.closeAndWait(t, id)
		if got := len(levelEvents(evs, FindingSilence)) == 1; got != tc.silence {
			t.Fatalf("threshold %v: silence %v, want %v (%+v)", tc.dbfs, got, tc.silence, evs)
		}
	}
}

// A session that did not ask for level makes no level recognizer.
func TestNoLevelWithoutLevel(t *testing.T) {
	h := newHarness(t, nil)
	id, addr := h.openWith(t, Options{Recognize: []string{"dtmf"}})
	s := newSender(t, addr, 0x8)
	s.silence(0, 0, 3)
	time.Sleep(100 * time.Millisecond)
	h.svc.mu.Lock()
	se := h.svc.sessions[id]
	h.svc.mu.Unlock()
	se.srcMu.Lock()
	for _, src := range se.sources {
		for _, r := range src.recs {
			if _, ok := r.(*levelRecog); ok {
				t.Error("a session without level has a level recognizer")
			}
		}
	}
	se.srcMu.Unlock()
	for _, ev := range h.closeAndWait(t, id) {
		if strings.HasPrefix(ev.Type, "levelrecog.") {
			t.Fatalf("a session without level reported %+v", ev)
		}
	}
}

func TestLevelOpenArguments(t *testing.T) {
	h := newHarness(t, nil)
	for _, tc := range []struct {
		name string
		o    Options
	}{
		{"level_* without level", Options{Recognize: []string{"speech"}, LevelSilence: time.Second}},
		{"threshold without level", Options{LevelSilenceDBFS: -30}},
		{"threshold above full scale", Options{Recognize: []string{"level"}, LevelSilenceDBFS: 3}},
		{"silence below zero", Options{Recognize: []string{"level"}, LevelSilence: -1}},
		{"interval below zero", Options{Recognize: []string{"level"}, LevelInterval: -1}},
	} {
		_, _, err := h.svc.OpenWith(context.Background(), tc.o, "")
		if err == nil || !strings.HasPrefix(err.Error(), "bad_argument") {
			t.Fatalf("%s: err = %v, want bad_argument", tc.name, err)
		}
	}
	cs := connectMCP(t, h.svc)
	res := callTool(t, cs, "open", map[string]any{"recognize": []string{"level", "speech"},
		"level_silence_dbfs": -55.5, "level_silence_ms": 3000, "level_interval_ms": 250})
	if res.IsError {
		t.Fatalf("open is an error: %q", toolText(t, res))
	}
	sid := res.StructuredContent.(map[string]any)["session_id"].(string)
	h.svc.mu.Lock()
	se := h.svc.sessions[sid]
	h.svc.mu.Unlock()
	if !se.want.level || !se.want.speech || se.cfg.LevelSilenceDBFS != -55.5 || se.cfg.LevelSilence != 3*time.Second ||
		se.cfg.LevelInterval != 250*time.Millisecond {
		t.Fatalf("opened with %+v, level %v %v %v", se.want, se.cfg.LevelSilenceDBFS, se.cfg.LevelSilence, se.cfg.LevelInterval)
	}
	res = callTool(t, cs, "open", map[string]any{"level_interval_ms": 250})
	if !res.IsError || !strings.HasPrefix(toolText(t, res), "bad_argument") {
		t.Fatalf("level_interval_ms without level: isError=%v %q", res.IsError, toolText(t, res))
	}
	if d := NewService(Config{}).cfg; d.LevelSilenceDBFS != -40 || d.LevelSilence != 2*time.Second || d.LevelInterval != time.Second {
		t.Fatalf("defaults %v %v %v", d.LevelSilenceDBFS, d.LevelSilence, d.LevelInterval)
	}
}
