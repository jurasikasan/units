package hearing

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// voiceFake is a voice engine whose "voice" is the clip's spectrum: the
// energy at a few frequencies, of length 1. Two tones of other pitches are
// two voices, far apart; one pitch twice is one voice, close — so what it
// answers depends on the audio hearing sent, and on nothing else.
type voiceFake struct {
	*httptest.Server
	mu    sync.Mutex
	asked int
	fail  bool

	samples []int // the length of each clip it answered
}

var voiceFakeHz = []float64{300, 400, 600, 800, 1000, 1500, 2000}

func newVoiceFake(t *testing.T) *voiceFake {
	f := &voiceFake{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio/embeddings" {
			http.NotFound(w, r)
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "no file", http.StatusBadRequest)
			return
		}
		raw, _ := io.ReadAll(file)
		f.mu.Lock()
		f.asked++
		fail := f.fail
		f.mu.Unlock()
		if fail {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		pcm := make([]float64, (len(raw)-44)/2)
		f.mu.Lock()
		f.samples = append(f.samples, len(pcm))
		f.mu.Unlock()
		for i := range pcm {
			pcm[i] = float64(int16(binary.LittleEndian.Uint16(raw[44+2*i:])))
		}
		vec := make([]string, len(voiceFakeHz))
		e := make([]float64, len(voiceFakeHz))
		var norm float64
		for k, hz := range voiceFakeHz {
			var re, im float64
			for i, v := range pcm {
				re += v * math.Cos(2*math.Pi*hz*float64(i)/16000)
				im += v * math.Sin(2*math.Pi*hz*float64(i)/16000)
			}
			e[k] = math.Hypot(re, im)
			norm += e[k] * e[k]
		}
		for k := range e {
			vec[k] = fmt.Sprintf("%.6f", e[k]/math.Sqrt(norm))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[%s]}],"model":"fake-voice"}`,
			strings.Join(vec, ","))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *voiceFake) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked
}

// toneHz sends a tone of hz as PCMU in 20 ms packets.
func (s *sender) toneHz(hz float64, amp int16, durSec float64) {
	s.t.Helper()
	n := int(durSec * 8000)
	for i := 0; i < n; i += 160 {
		m := min(160, n-i)
		payload := make([]byte, m)
		for j := range payload {
			payload[j] = ulawNearest(int16(float64(amp) * math.Sin(2*math.Pi*hz*float64(i+j)/8000)))
		}
		s.send(0, payload, m)
	}
}

func voiceHarness(t *testing.T, mutate func(*Config)) (*harness, *voiceFake) {
	vf := newVoiceFake(t)
	h := newHarness(t, func(c *Config) {
		c.VoiceURL = vf.URL
		if mutate != nil {
			mutate(c)
		}
	})
	return h, vf
}

func cosine(a, b []float64) float64 {
	var d, na, nb float64
	for i := range a {
		d += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	return d / math.Sqrt(na*nb)
}

func vectorOf(t *testing.T, ev Event) []float64 {
	t.Helper()
	v, ok := ev.Data["embedding"].([]float64)
	if !ok {
		t.Fatalf("no embedding in %+v", ev.Data)
	}
	return v
}

// Every utterance speech reports is measured under its own request_id and
// times; one voice twice is close, two voices are far apart.
func TestVoiceIsMeasuredPerUtterance(t *testing.T) {
	h, vf := voiceHarness(t, nil)
	id, addr := h.openWith(t, Options{Recognize: []string{"speech", "voice"}})
	s := newSender(t, addr, 0x7A1CE)
	s.toneHz(1000, 8000, 1.2)
	s.silence(0, 0, 0.8)
	s.toneHz(1000, 5000, 1.5) // the same voice, quieter and longer
	s.silence(0, 0, 0.8)
	s.toneHz(400, 8000, 1.2) // another voice
	s.silence(0, 0, 0.8)
	heard := h.waitType(t, TypeRecognitionComplete, 3, 10*time.Second)
	voices := h.waitType(t, TypeVoiceRecognitionComplete, 3, 10*time.Second)
	h.closeAndWait(t, id)

	byID := map[string]Event{}
	for _, v := range voices {
		byID[v.Data["request_id"].(string)] = v
	}
	var vecs [][]float64
	for _, u := range heard {
		v, ok := byID[u.Data["request_id"].(string)]
		if !ok {
			t.Fatalf("utterance %v has no voice event; voices %+v", u.Data["request_id"], voices)
		}
		for _, k := range []string{"started_at", "ended_at", "source", "session_id"} {
			if v.Data[k] != u.Data[k] {
				t.Fatalf("%s: voice %v, speech %v", k, v.Data[k], u.Data[k])
			}
		}
		if v.Data["completion_cause"] != CauseSuccess || v.Data["input_type"] != "voice" ||
			v.Data["model"] != "fake-voice" || v.Data["dim"] != len(voiceFakeHz) {
			t.Fatalf("voice event %+v", v.Data)
		}
		vecs = append(vecs, vectorOf(t, v))
	}
	if c := cosine(vecs[0], vecs[1]); c < 0.95 {
		t.Fatalf("one voice twice: cosine %.3f, want close", c)
	}
	if c := cosine(vecs[0], vecs[2]); c > 0.5 {
		t.Fatalf("two voices: cosine %.3f, want far apart", c)
	}
	if n := vf.count(); n != 3 {
		t.Fatalf("engine asked %d times, want 3", n)
	}
	if n := len(h.events("voicerecog.start-of-input")); n != 0 {
		t.Fatalf("%d voice starts; a measurement has none", n)
	}
}

// An utterance under HEARING_VOICE_MIN is reported unmeasured, no-match, and
// the engine is not asked.
func TestShortUtteranceIsNotMeasured(t *testing.T) {
	h, vf := voiceHarness(t, nil)
	id, addr := h.openWith(t, Options{Recognize: []string{"speech", "voice"}})
	s := newSender(t, addr, 0x7A1CE)
	s.toneHz(1000, 8000, 0.5)
	s.silence(0, 0, 0.8)
	h.waitType(t, TypeRecognitionComplete, 1, 5*time.Second)
	v := h.waitType(t, TypeVoiceRecognitionComplete, 1, 5*time.Second)[0]
	h.closeAndWait(t, id)
	if v.Data["completion_cause"] != CauseNoMatch {
		t.Fatalf("cause %v, want no-match", v.Data["completion_cause"])
	}
	if _, ok := v.Data["embedding"]; ok {
		t.Fatalf("a short utterance came with an embedding: %+v", v.Data)
	}
	if n := vf.count(); n != 0 {
		t.Fatalf("engine asked %d times for a short utterance", n)
	}
}

// A speech-only session asks no embedding and reports no voice.
func TestSpeechOnlyRunsNoEmbedding(t *testing.T) {
	h, vf := voiceHarness(t, nil)
	id, addr := h.openWith(t, Options{Recognize: []string{"speech"}})
	s := newSender(t, addr, 0x7A1CE)
	s.toneHz(1000, 8000, 1.2)
	s.silence(0, 0, 0.8)
	h.waitType(t, TypeRecognitionComplete, 1, 5*time.Second)
	h.closeAndWait(t, id)
	if n := vf.count(); n != 0 {
		t.Fatalf("engine asked %d times", n)
	}
	if n := len(h.events(TypeVoiceRecognitionComplete)); n != 0 {
		t.Fatalf("%d voice events in a speech-only session", n)
	}
}

// A failing engine is recognizer-error on the voice; speech goes on.
func TestVoiceEngineFailure(t *testing.T) {
	h, vf := voiceHarness(t, func(c *Config) { c.VoiceKey = "sk-voice-secret" })
	vf.fail = true
	id, addr := h.openWith(t, Options{Recognize: []string{"speech", "voice"}})
	s := newSender(t, addr, 0x7A1CE)
	s.toneHz(1000, 8000, 1.2)
	s.silence(0, 0, 0.8)
	u := h.waitType(t, TypeRecognitionComplete, 1, 5*time.Second)[0]
	v := h.waitType(t, TypeVoiceRecognitionComplete, 1, 5*time.Second)[0]
	h.closeAndWait(t, id)
	if u.Data["completion_cause"] != CauseSuccess {
		t.Fatalf("speech %v", u.Data["completion_cause"])
	}
	if v.Data["completion_cause"] != CauseRecognizerError {
		t.Fatalf("voice %v, want recognizer-error", v.Data["completion_cause"])
	}
	if _, ok := v.Data["embedding"]; ok {
		t.Fatal("a failed measurement came with an embedding")
	}
	// what failed and which model was asked (UNIT-199)
	e, _ := v.Data["error"].(string)
	if !strings.Contains(e, "status 500") || !strings.Contains(e, "boom") || strings.Contains(e, "sk-voice-secret") {
		t.Fatalf("error = %q", e)
	}
	if v.Data["model"] != DefaultVoiceModel {
		t.Fatalf("model = %v, want %s", v.Data["model"], DefaultVoiceModel)
	}
}

// A short burst is measured only when speech reports it: words came back.
func TestShortWordVoiceFollowsSpeech(t *testing.T) {
	for _, words := range []string{"да", ""} {
		t.Run(fmt.Sprintf("words=%q", words), func(t *testing.T) {
			h, _ := voiceHarness(t, func(c *Config) {
				c.Onset = 2 * time.Second // a 1.2 s burst is under it
				c.VoiceMin = time.Second
			})
			h.stt.text = words
			id, addr := h.openWith(t, Options{Recognize: []string{"speech", "voice"}})
			s := newSender(t, addr, 0x7A1CE)
			s.toneHz(1000, 8000, 1.2)
			s.silence(0, 0, 0.8)
			evs := h.closeAndWait(t, id)
			var speech, voice int
			for _, ev := range evs {
				switch ev.Type {
				case TypeRecognitionComplete:
					speech++
				case TypeVoiceRecognitionComplete:
					voice++
					if ev.Data["completion_cause"] != CauseSuccess {
						t.Fatalf("voice %+v", ev.Data)
					}
				}
			}
			want := 0
			if words != "" {
				want = 1
			}
			if speech != want || voice != want {
				t.Fatalf("speech %d, voice %d; want %d each", speech, voice, want)
			}
		})
	}
}

func TestVoiceNeedsSpeech(t *testing.T) {
	h, _ := voiceHarness(t, nil)
	_, _, err := h.svc.OpenWith(context.Background(), Options{Recognize: []string{"voice"}}, "")
	if err == nil || !strings.HasPrefix(err.Error(), "bad_argument") {
		t.Fatalf("voice alone: %v, want bad_argument", err)
	}
	_, _, err = h.svc.OpenWith(context.Background(), Options{Recognize: []string{"dtmf", "voice"}}, "")
	if err == nil || !strings.HasPrefix(err.Error(), "bad_argument") {
		t.Fatalf("dtmf and voice: %v, want bad_argument", err)
	}
}

// joinedOf splits a session's voice events into the per-utterance ones and
// the joined ones.
func joinedOf(evs []Event) (single, joined []Event) {
	for _, ev := range evs {
		if ev.Type != TypeVoiceRecognitionComplete {
			continue
		}
		if _, ok := ev.Data["joined"]; ok {
			joined = append(joined, ev)
		} else {
			single = append(single, ev)
		}
	}
	return single, joined
}

// Utterances each too short to measure are measured once together, as soon as
// they make the joined minimum, per source.
func TestShortUtterancesTogetherGiveOneVoice(t *testing.T) {
	h, vf := voiceHarness(t, func(c *Config) { c.VoiceJoinedMin = 1500 * time.Millisecond })
	id, addr := h.openWith(t, Options{Recognize: []string{"speech", "voice"}})
	s, other := newSender(t, addr, 0x7A1CE), newSender(t, addr, 0xB0B)
	other.toneHz(400, 8000, 0.6) // another source: not in the first one's voice, nor enough for its own
	other.silence(0, 0, 0.6)
	for range 5 {
		s.toneHz(1000, 8000, 0.6)
		s.silence(0, 0, 0.6)
	}
	h.waitType(t, TypeRecognitionComplete, 6, 10*time.Second)
	single, joined := joinedOf(h.closeAndWait(t, id))
	if len(single) != 6 || len(joined) != 1 {
		t.Fatalf("%d voices of utterances and %d joined, want 6 and 1", len(single), len(joined))
	}
	var of []Event
	for _, ev := range single {
		if ev.Data["completion_cause"] != CauseNoMatch {
			t.Fatalf("a short utterance alone: %+v", ev.Data)
		}
		if ev.Data["source"] == "0007a1ce" {
			of = append(of, ev)
		}
	}
	j := joined[0].Data
	ids := j["joined"].([]string)
	if len(ids) != 3 || ids[0] != of[0].Data["request_id"] || ids[2] != of[2].Data["request_id"] {
		t.Fatalf("joined %v, want the first three of %+v", ids, of)
	}
	if j["source"] != "0007a1ce" || j["completion_cause"] != CauseSuccess || j["dim"] != len(voiceFakeHz) ||
		j["started_at"] != of[0].Data["started_at"] || j["ended_at"] != of[2].Data["ended_at"] {
		t.Fatalf("joined voice %+v", j)
	}
	for _, ev := range single {
		if ev.Data["request_id"] == j["request_id"] {
			t.Fatal("a joined voice under an utterance's request_id")
		}
	}
	if ms := j["speech_ms"].(int64); ms < 1500 || ms > 2200 {
		t.Fatalf("speech_ms %d, want about 1800", ms)
	}
	// The engine heard the speech alone: a pause or a pre-roll in it would
	// make it longer than speech_ms says.
	vf.mu.Lock()
	samples := vf.samples
	vf.mu.Unlock()
	if len(samples) != 1 || int64(samples[0]/16) > j["speech_ms"].(int64)+1 {
		t.Fatalf("engine heard %v samples for %v ms of speech", samples, j["speech_ms"])
	}
	want := make([]float64, len(voiceFakeHz))
	want[4] = 1 // 1000 Hz
	if c := cosine(vectorOf(t, joined[0]), want); c < 0.95 {
		t.Fatalf("joined voice is not the source's: cosine %.3f", c)
	}
}

// A source measured on one utterance gets no joined voice.
func TestAMeasuredVoiceIsNotJoined(t *testing.T) {
	h, vf := voiceHarness(t, func(c *Config) { c.VoiceJoinedMin = time.Second })
	id, addr := h.openWith(t, Options{Recognize: []string{"speech", "voice"}})
	s := newSender(t, addr, 0x7A1CE)
	for _, sec := range []float64{0.6, 1.2, 0.6, 0.6} {
		s.toneHz(1000, 8000, sec)
		s.silence(0, 0, 0.6)
	}
	h.waitType(t, TypeRecognitionComplete, 4, 10*time.Second)
	single, joined := joinedOf(h.closeAndWait(t, id))
	if len(single) != 4 || len(joined) != 0 || vf.count() != 1 {
		t.Fatalf("%d voices, %d joined, engine asked %d times; want 4, 0, 1", len(single), len(joined), vf.count())
	}
}

// A failed engine is reported on the joined voice and asked again with the
// next short utterance, with no more than is needed.
func TestJoinedVoiceIsAskedAgainAfterAFailure(t *testing.T) {
	h, vf := voiceHarness(t, func(c *Config) { c.VoiceJoinedMin = time.Second })
	vf.fail = true
	id, addr := h.openWith(t, Options{Recognize: []string{"speech", "voice"}})
	s := newSender(t, addr, 0x7A1CE)
	say := func() {
		s.toneHz(1000, 8000, 0.6)
		s.silence(0, 0, 0.6)
	}
	say()
	say()
	h.waitType(t, TypeVoiceRecognitionComplete, 3, 10*time.Second)
	vf.mu.Lock()
	vf.fail = false
	vf.mu.Unlock()
	say()
	h.waitType(t, TypeVoiceRecognitionComplete, 5, 10*time.Second)
	_, joined := joinedOf(h.closeAndWait(t, id))
	if len(joined) != 2 || joined[0].Data["completion_cause"] != CauseRecognizerError ||
		joined[1].Data["completion_cause"] != CauseSuccess {
		t.Fatalf("joined voices %+v, want a failure and then a voice", joined)
	}
	if ids := joined[1].Data["joined"].([]string); len(ids) != 2 {
		t.Fatalf("joined %v after a failure, want the last two", ids)
	}
}
