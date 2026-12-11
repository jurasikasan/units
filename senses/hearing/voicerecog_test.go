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
