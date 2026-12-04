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

// soundFake is a sound engine that tells what it hears by pitch: 400 Hz is
// music, 1 kHz a beep, nothing at all silence — the answer depends on the
// audio hearing sent and nothing else.
type soundFake struct {
	*httptest.Server
	mu    sync.Mutex
	asked int
	fail  bool
}

func newSoundFake(t *testing.T) *soundFake {
	f := &soundFake{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio/classifications" || r.FormValue("top_k") == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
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
		at := func(hz float64) float64 {
			var re, im float64
			for i := 44; i+1 < len(raw); i += 2 {
				v := float64(int16(binary.LittleEndian.Uint16(raw[i:])))
				re += v * math.Cos(2*math.Pi*hz*float64(i/2)/16000)
				im += v * math.Sin(2*math.Pi*hz*float64(i/2)/16000)
			}
			return math.Hypot(re, im)
		}
		music, beep := at(400), at(1000)
		data := `[{"label":"Silence","score":0.6}]`
		switch {
		case music > 1e6 && music > beep:
			data = `[{"label":"Music","score":0.7},{"label":"Speech","score":0.1}]`
		case beep > 1e6:
			data = `[{"label":"Beep, bleep","score":0.8},{"label":"Sine wave","score":0.25}]`
		}
		_, _ = fmt.Fprintf(w, `{"object":"list","data":%s,"model":"fake-tagger"}`, data)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *soundFake) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked
}

func soundHarness(t *testing.T) (*harness, *soundFake) {
	sf := newSoundFake(t)
	h := newHarness(t, func(c *Config) { c.SoundURL = sf.URL })
	return h, sf
}

func offBy(t *testing.T, stampStr string, want time.Time) time.Duration {
	t.Helper()
	got, err := time.Parse(time.RFC3339Nano, stampStr)
	if err != nil {
		t.Fatalf("bad time %q", stampStr)
	}
	return absDur(got.Sub(want))
}

// Music, then a beep, then silence: three spans, each named when its first
// window is classified and complete when a window comes without it.
func TestSoundSpans(t *testing.T) {
	h, _ := soundHarness(t)
	id, addr := h.openWith(t, Options{Recognize: []string{"sound"}})
	s := newSender(t, addr, 0x50D)
	s.toneHz(400, 8000, 4)
	s.toneHz(1000, 8000, 4)
	s.silence(0, 0, 2)
	t0 := s.firstAt
	h.waitType(t, TypeSoundStartOfInput, 3, 5*time.Second)
	evs := h.closeAndWait(t, id)

	type span struct {
		sound    string
		from, to time.Duration
		windows  int
	}
	want := []span{{"Music", 0, 4 * time.Second, 2}, {"Beep, bleep", 4 * time.Second, 8 * time.Second, 2},
		{"Silence", 8 * time.Second, 10 * time.Second, 1}}
	starts := map[string]Event{}
	var got []Event
	for _, ev := range evs {
		switch ev.Type {
		case TypeSoundStartOfInput:
			starts[ev.Data["request_id"].(string)] = ev
		case TypeSoundRecognitionComplete:
			got = append(got, ev)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("%d spans, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		d := got[i].Data
		st, ok := starts[d["request_id"].(string)]
		if !ok || st.Data["sound"] != w.sound {
			t.Fatalf("span %d: complete %+v has no start of its own", i, d)
		}
		if d["sound"] != w.sound || d["completion_cause"] != CauseSuccess || d["input_type"] != "sound" ||
			d["windows"] != w.windows || d["model"] != "fake-tagger" {
			t.Fatalf("span %d: %+v", i, d)
		}
		if off := offBy(t, d["started_at"].(string), t0.Add(w.from)); off > 60*time.Millisecond {
			t.Fatalf("span %d started off by %v", i, off)
		}
		if off := offBy(t, d["ended_at"].(string), t0.Add(w.to)); off > 60*time.Millisecond {
			t.Fatalf("span %d ended off by %v", i, off)
		}
	}
	// "Sine wave" scored under the threshold: never a span
	for _, ev := range evs {
		if ev.Data["sound"] == "Sine wave" || ev.Data["sound"] == "Speech" {
			t.Fatalf("a class under the threshold was reported: %+v", ev.Data)
		}
	}
}

// A sender that stops sending ends its spans once a window of quiet has
// passed, without waiting for the session to end.
func TestSoundQuietEndsSpans(t *testing.T) {
	h, _ := soundHarness(t)
	_, addr := h.openWith(t, Options{Recognize: []string{"sound"}, SoundWindow: time.Second})
	s := newSender(t, addr, 0x50D)
	s.toneHz(400, 8000, 3)
	done := h.waitType(t, TypeSoundRecognitionComplete, 1, 6*time.Second)[0]
	if done.Data["sound"] != "Music" || done.Data["windows"] != 3 {
		t.Fatalf("%+v", done.Data)
	}
}

// A session without sound asks the engine nothing.
func TestNoSoundNoEngine(t *testing.T) {
	h, sf := soundHarness(t)
	id, addr := h.openWith(t, Options{Recognize: []string{"level"}})
	s := newSender(t, addr, 0x50D)
	s.toneHz(400, 8000, 3)
	h.closeAndWait(t, id)
	if n := sf.count(); n != 0 {
		t.Fatalf("engine asked %d times", n)
	}
}

// A failing engine reports nothing and holds up nothing.
func TestSoundEngineFailure(t *testing.T) {
	h, sf := soundHarness(t)
	sf.fail = true
	id, addr := h.openWith(t, Options{Recognize: []string{"sound", "dtmf"}})
	s := newSender(t, addr, 0x50D)
	s.toneHz(400, 8000, 3)
	s.keys("5", 0.07, 0.3)
	evs := h.closeAndWait(t, id)
	for _, ev := range evs {
		if strings.HasPrefix(ev.Type, "soundrecog.") {
			t.Fatalf("a failed engine made %+v", ev)
		}
	}
	if len(runsOf(evs)) != 1 || sf.count() == 0 {
		t.Fatalf("keys %v, engine asked %d", runsOf(evs), sf.count())
	}
}

func TestSoundArguments(t *testing.T) {
	h, _ := soundHarness(t)
	for name, o := range map[string]Options{
		"window without sound": {Recognize: []string{"speech"}, SoundWindow: time.Second},
		"score without sound":  {Recognize: []string{"speech"}, SoundMinScore: 0.5},
		"score above one":      {Recognize: []string{"sound"}, SoundMinScore: 1.5},
		"window too short":     {Recognize: []string{"sound"}, SoundWindow: 100 * time.Millisecond},
		"window too long":      {Recognize: []string{"sound"}, SoundWindow: time.Minute},
	} {
		if _, _, err := h.svc.OpenWith(context.Background(), o, ""); err == nil || !strings.HasPrefix(err.Error(), "bad_argument") {
			t.Fatalf("%s: %v, want bad_argument", name, err)
		}
	}
}
