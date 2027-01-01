package hearing

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jurasikasan/units/senses/hearing/internal/classify"
	"github.com/jurasikasan/units/senses/hearing/internal/sound"
)

// RecognizerSound names the kinds of sound heard — speech, music, a dog,
// traffic, a beep — in spans: soundrecog.*.
const RecognizerSound = "sound"

// Event types of the sound recognizer (C5 §3, Sound). MRCP has no such
// resource; it is named as §8 names one.
const (
	TypeSoundStartOfInput        = "soundrecog.start-of-input"
	TypeSoundRecognitionComplete = "soundrecog.recognition-complete"
)

// Defaults of the sound recognizer (C5 §2.1, §5).
const (
	// DefaultSoundURL is the sound engine's base (engines/sound/sherpa).
	DefaultSoundURL = "http://sound:8098/v1"
	// DefaultSoundModel is the model named to it; the engine is one model
	// and answers with its own name.
	DefaultSoundModel = "sound"
	// DefaultSoundWindow is HEARING_SOUND_WINDOW: the sound is classified
	// in windows this long. A tagger trained on 10 s clips wavers on 1 s
	// ones (a dog: music, turkey, fowl) and settles at 2.
	DefaultSoundWindow = 2 * time.Second
	// DefaultSoundMinScore is HEARING_SOUND_MIN_SCORE: a class scoring
	// less in a window is not in it.
	DefaultSoundMinScore = 0.3
)

// soundTopK is how many classes are asked of the engine per window: more
// than ever clear the threshold together.
const soundTopK = 10

// soundOptions applies the sound recognizer's own open arguments to cfg
// (C5 §2.1): given without "sound" they are bad_argument.
func soundOptions(o Options, want bool, cfg *Config) error {
	if !want && (o.SoundWindow != 0 || o.SoundMinScore != 0) {
		return fmt.Errorf("bad_argument: sound_* given, but recognize does not ask for sound")
	}
	if o.SoundWindow < 0 {
		return fmt.Errorf("bad_argument: a timing below zero")
	}
	if o.SoundWindow != 0 && o.SoundWindow < 500*time.Millisecond || o.SoundWindow > 30*time.Second {
		return fmt.Errorf("bad_argument: sound_window_ms %d: 500 to 30000", o.SoundWindow.Milliseconds())
	}
	if o.SoundMinScore < 0 || o.SoundMinScore > 1 {
		return fmt.Errorf("bad_argument: sound_min_score %v: 0 to 1", o.SoundMinScore)
	}
	if o.SoundWindow > 0 {
		cfg.SoundWindow = o.SoundWindow
	}
	if o.SoundMinScore > 0 {
		cfg.SoundMinScore = o.SoundMinScore
	}
	return nil
}

// soundRecog is the sound recognizer of one source (resource soundrecog, C5
// §3): it cuts the source's sound into windows on its timeline, has each
// classified by the sound engine, and reports a class over the threshold in
// consecutive windows as a span — soundrecog.start-of-input naming the class
// when its first window is back, recognition-complete when a window comes
// without it, the sender goes quiet, the source leaves or the session ends.
//
// The windows and the spans are internal/sound's, which knows samples,
// times and scores only; this is what makes them engine calls and events.
type soundRecog struct {
	se    *session
	name  string
	win   *sound.Windows
	still bool // the sender's quiet has ended the spans; reset by sound
	out   chan func()

	// emitter-owned: the spans, and the request_id of each open one
	spans *sound.Spans
	ids   map[string]string
	model string
}

func newSoundRecog(se *session, name string) *soundRecog {
	return &soundRecog{se: se, name: name, out: se.emitter(),
		win:   sound.NewWindows(se.cfg.SoundWindow),
		spans: sound.NewSpans(se.cfg.SoundMinScore, se.cfg.SoundWindow/2),
		ids:   map[string]string{}, model: se.cfg.SoundModel}
}

func (r *soundRecog) hear(ctx context.Context, pcm []int16, first time.Time) {
	r.still = false
	for _, w := range r.win.Push(pcm, first) {
		r.classify(ctx, w)
	}
}

// quiet: a sender that stopped sending for a window ends what it was
// sounding; the part of a window it sent is classified if it is half one.
func (r *soundRecog) quiet(ctx context.Context, silent time.Duration) {
	if r.still || silent < r.se.cfg.SoundWindow {
		return
	}
	r.still = true
	r.finish(ctx)
}

func (r *soundRecog) end(ctx context.Context) {
	r.finish(ctx)
	close(r.out)
}

func (r *soundRecog) release() {}

func (r *soundRecog) finish(ctx context.Context) {
	for _, w := range r.win.Flush() {
		r.classify(ctx, w)
	}
	r.out <- func() { r.take(ctx, r.spans.End()) }
}

// classify starts the engine on a window now and queues its spans: windows
// are taken in order, whatever order the engine answers in. A window the
// engine failed on is skipped, and the gap it leaves ends the spans.
func (r *soundRecog) classify(ctx context.Context, w sound.Window) {
	se := r.se
	var (
		res  classify.Result
		err  error
		done = make(chan struct{})
	)
	go func() {
		defer close(done)
		res, err = classify.Classify(ctx, classify.Door{URL: se.cfg.SoundURL, Key: se.cfg.SoundKey, Model: se.cfg.SoundModel},
			se.cfg.HTTPClient, w.Samples, soundTopK)
	}()
	r.out <- func() {
		<-done
		if err != nil {
			log.Printf("hearing: session %s source %s: sound window %s: %v", se.id, r.name, stamp(w.Start), err)
			return
		}
		r.model = res.Model
		r.take(ctx, r.spans.Window(w.Start, w.End, res.Scores))
	}
}

// take emits findings; it runs on the emitter.
func (r *soundRecog) take(ctx context.Context, fs []sound.Finding) {
	for _, f := range fs {
		switch f.Kind {
		case sound.Started:
			id := newID("sound")
			r.ids[f.Class] = id
			r.emit(ctx, TypeSoundStartOfInput, map[string]any{
				"request_id": id,
				"sound":      f.Class,
				"score":      round3(f.Score),
				"started_at": stamp(f.Start),
			})
		case sound.Ended:
			id := r.ids[f.Class]
			delete(r.ids, f.Class)
			r.emit(ctx, TypeSoundRecognitionComplete, map[string]any{
				"request_id":       id,
				"completion_cause": CauseSuccess,
				"sound":            f.Class,
				"score":            round3(f.Score),
				"peak_score":       round3(f.Peak),
				"windows":          f.Windows,
				"model":            r.model,
				"started_at":       stamp(f.Start),
				"ended_at":         stamp(f.End),
			})
		}
	}
}

func (r *soundRecog) emit(ctx context.Context, typ string, data map[string]any) {
	se := r.se
	data["session_id"] = se.id
	data["source"] = r.name
	data["input_type"] = RecognizerSound
	se.cfg.Sink.Emit(ctx, Event{Type: typ, Subject: se.id, Data: data, Traceparent: se.traceparent})
}

func round3(x float64) float64 { return float64(int64(x*1000+0.5)) / 1000 }
