package hearing

import (
	"testing"
	"time"
)

// UNIT-174: a line that sends early media in PCMA and the answer in PCMU,
// one SSRC whose sequence and timestamps go on across the change, is heard
// across it: one utterance that spans the change is one utterance, and what
// goes to STT is all of it — as long as the same sound sent in one flavour.
func TestAnUtteranceAcrossAG711SwitchIsHeardWhole(t *testing.T) {
	wavOf := func(switched bool) (int, []Event) {
		h := newHarness(t, nil)
		id, addr := h.open(t)
		s := newSender(t, addr, 0x5B5C)
		if switched {
			s.tone(8, 8000, 0, 0.5)
			s.tone(0, 8000, 0.5, 0.5)
		} else {
			s.tone(0, 8000, 0, 1.0)
		}
		s.silence(0, 1.0, 1.0)
		h.waitType(t, TypeRecognitionComplete, 1, 5*time.Second)
		evs := h.closeAndWait(t, id)
		h.stt.mu.Lock()
		defer h.stt.mu.Unlock()
		if len(h.stt.wavLens) != 1 {
			t.Fatalf("switched=%v: %d transcriptions, want one", switched, len(h.stt.wavLens))
		}
		return h.stt.wavLens[0], evs
	}
	want, _ := wavOf(false)
	got, evs := wavOf(true)
	if got != want {
		t.Fatalf("across the switch %d bytes went to STT, want %d: the same second of sound", got, want)
	}
	var done []Event
	for _, ev := range evs {
		if ev.Type == TypeRecognitionComplete {
			done = append(done, ev)
		}
	}
	if len(done) != 1 || done[0].Data["text"] != "hello" || done[0].Data["completion_cause"] != CauseSuccess {
		t.Fatalf("recognitions %+v, want one, whole", done)
	}
	started, _ := time.Parse(time.RFC3339Nano, done[0].Data["started_at"].(string))
	ended, _ := time.Parse(time.RFC3339Nano, done[0].Data["ended_at"].(string))
	if d := ended.Sub(started); d < 900*time.Millisecond || d > 1100*time.Millisecond {
		t.Fatalf("the utterance lasted %v, want about the second sent in both flavours", d)
	}
}
