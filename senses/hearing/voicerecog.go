package hearing

import (
	"context"
	"fmt"
	"time"

	"github.com/jurasikasan/units/senses/hearing/internal/voice"
)

// RecognizerVoice measures the voice of each utterance speech reports:
// voicerecog.*. It rides on speech and is asked for beside it.
const RecognizerVoice = "voice"

// TypeVoiceRecognitionComplete is the voice recognizer's one event (C5 §3,
// Voice): a measurement of an utterance, with no start-of-input.
const TypeVoiceRecognitionComplete = "voicerecog.recognition-complete"

// Defaults of the voice recognizer (C5 §5).
const (
	// DefaultVoiceURL is the voice engine's base (engines/voice/sherpa).
	DefaultVoiceURL = "http://voice:8097/v1"
	// DefaultVoiceModel is the model named to it; the engine is one model
	// and answers with its own name.
	DefaultVoiceModel = "voice"
	// DefaultVoiceMin is HEARING_VOICE_MIN: an utterance shorter than this
	// is not measured. A second is what a speaker embedding needs to say
	// something of a voice (voip_tester's voiceprint asked the same).
	DefaultVoiceMin = time.Second
)

// voiceRecog is the voice recognizer of one source (resource voicerecog, C5
// §3): for every utterance its speech recognizer reports, a speaker
// embedding of the utterance's audio from the voice engine, under the
// utterance's own request_id and times. It hears no samples of its own: it
// is speech's, made with it and ended by it, and its events go out on an
// emitter of their own, so an embedding never holds back a transcription,
// nor one a key.
type voiceRecog struct {
	se   *session
	name string
	out  chan func()
}

func newVoiceRecog(se *session, name string) *voiceRecog {
	return &voiceRecog{se: se, name: name, out: se.emitter()}
}

// measure queues the utterance's measurement: started now, beside the
// transcription, and reported once back. reported, if set, runs on the
// emitter first and says whether speech reported the utterance at all (a
// short burst whose words did not come back is none): if not, neither is
// its voice.
func (r *voiceRecog) measure(ctx context.Context, u *utterance, reported func() bool) {
	se := r.se
	data := map[string]any{
		"session_id":       se.id,
		"request_id":       u.id,
		"source":           r.name,
		"input_type":       RecognizerVoice,
		"completion_cause": CauseNoMatch,
		"started_at":       stamp(u.start),
		"ended_at":         stamp(u.lastSpeechEnd),
	}
	var (
		emb  voice.Embedding
		err  error
		done chan struct{}
	)
	if u.lastSpeechEnd.Sub(u.start) >= se.cfg.VoiceMin {
		done = make(chan struct{})
		audio := u.audio
		go func() {
			defer close(done)
			emb, err = voice.Embed(ctx, voice.Door{URL: se.cfg.VoiceURL, Key: se.cfg.VoiceKey, Model: se.cfg.VoiceModel},
				se.cfg.HTTPClient, audio)
		}()
	}
	r.out <- func() {
		if done != nil {
			<-done
		}
		if reported != nil && !reported() {
			return
		}
		switch {
		case done == nil: // too short to measure: no-match, no engine asked
		case err != nil:
			data["completion_cause"] = CauseRecognizerError
			data["error"] = errorLine(err, se.cfg.VoiceKey)
			data["model"] = se.cfg.VoiceModel
		default:
			data["completion_cause"] = CauseSuccess
			data["model"] = emb.Model
			data["dim"] = len(emb.Vector)
			data["embedding"] = emb.Vector
		}
		se.cfg.Sink.Emit(ctx, Event{Type: TypeVoiceRecognitionComplete, Subject: se.id, Data: data, Traceparent: se.traceparent})
	}
}

// end stops the emitter once what is queued is out; speech calls it after
// its last utterance.
func (r *voiceRecog) end() { close(r.out) }

// voiceOptions checks the voice recognizer's place (C5 §2.1): it measures
// speech's utterances, so without speech it would measure nothing.
func voiceOptions(want recognizers) error {
	if want.voice && !want.speech {
		return fmt.Errorf("bad_argument: voice measures speech's utterances; recognize must ask for speech too")
	}
	return nil
}
