package hearing

import (
	"context"
	"fmt"
	"slices"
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
	// DefaultVoiceJoinedMin is HEARING_VOICE_JOINED_MIN: how much speech
	// short utterances must make together to be measured as one. More than
	// VoiceMin: it is measured once, and at 2 s one voice is told from two
	// better than at 1 s (C5 §3, Voice, Joined).
	DefaultVoiceJoinedMin = 2 * time.Second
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

	// The emitter's own: whether the source's voice has been measured, and
	// its utterances too short for that, waiting to be measured together.
	known bool
	short []clip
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
	data := r.event(u.id, u.start, u.lastSpeechEnd)
	var (
		emb  voice.Embedding
		err  error
		done chan struct{}
		said clip
	)
	if u.lastSpeechEnd.Sub(u.start) >= se.cfg.VoiceMin {
		done = make(chan struct{})
		audio := u.audio
		go func() {
			defer close(done)
			emb, err = r.embed(ctx, audio)
		}()
	} else {
		said = clip{id: u.id, start: u.start, end: u.lastSpeechEnd, audio: slices.Clone(u.speech())}
	}
	r.out <- func() {
		if done != nil {
			<-done
		}
		if reported != nil && !reported() {
			return
		}
		if done != nil {
			r.fill(data, emb, err)
			r.known = r.known || err == nil
		} // else too short to measure: no-match, no engine asked
		r.send(ctx, data)
		if done == nil {
			r.join(ctx, said)
		}
	}
}

// clip is what was said in an utterance too short to measure: its speech
// alone, without the pre-roll before and the pause after.
type clip struct {
	id         string
	start, end time.Time
	audio      []int16
}

func (c clip) length() time.Duration { return c.end.Sub(c.start) }

// join adds a short utterance to those waiting and, once they are
// VoiceJoinedMin of speech together, measures them as one (C5 §3, Voice,
// Joined): once per source, and never when an utterance of it was measured on
// its own. A failed engine is reported and asked again with the next short
// utterance. It runs on the emitter, as known and short are its own.
func (r *voiceRecog) join(ctx context.Context, c clip) {
	if r.known {
		r.short = nil
		return
	}
	r.short = append(r.short, c)
	var all time.Duration
	for _, c := range r.short {
		all += c.length()
	}
	// After a failure more may wait than is needed; the oldest go.
	for all-r.short[0].length() >= r.se.cfg.VoiceJoinedMin {
		all -= r.short[0].length()
		r.short = r.short[1:]
	}
	if all < r.se.cfg.VoiceJoinedMin {
		return
	}
	var audio []int16
	ids := make([]string, 0, len(r.short))
	for _, c := range r.short {
		audio = append(audio, c.audio...)
		ids = append(ids, c.id)
	}
	data := r.event(newID("voice"), r.short[0].start, c.end)
	data["joined"] = ids
	data["speech_ms"] = all.Milliseconds()
	emb, err := r.embed(ctx, audio)
	r.fill(data, emb, err)
	if err == nil {
		r.known, r.short = true, nil
	}
	r.send(ctx, data)
}

func (r *voiceRecog) embed(ctx context.Context, audio []int16) (voice.Embedding, error) {
	cfg := r.se.cfg
	return voice.Embed(ctx, voice.Door{URL: cfg.VoiceURL, Key: cfg.VoiceKey, Model: cfg.VoiceModel}, cfg.HTTPClient, audio)
}

// event is a measurement not made: no-match until fill says otherwise.
func (r *voiceRecog) event(id string, start, end time.Time) map[string]any {
	return map[string]any{
		"session_id":       r.se.id,
		"request_id":       id,
		"source":           r.name,
		"input_type":       RecognizerVoice,
		"completion_cause": CauseNoMatch,
		"started_at":       stamp(start),
		"ended_at":         stamp(end),
	}
}

// fill puts the engine's answer, or its failure, into the event.
func (r *voiceRecog) fill(data map[string]any, emb voice.Embedding, err error) {
	if err != nil {
		data["completion_cause"] = CauseRecognizerError
		data["error"] = errorLine(err, r.se.cfg.VoiceKey)
		data["model"] = r.se.cfg.VoiceModel
		return
	}
	data["completion_cause"] = CauseSuccess
	data["model"] = emb.Model
	data["dim"] = len(emb.Vector)
	data["embedding"] = emb.Vector
}

func (r *voiceRecog) send(ctx context.Context, data map[string]any) {
	r.se.cfg.Sink.Emit(ctx, Event{Type: TypeVoiceRecognitionComplete, Subject: r.se.id, Data: data, Traceparent: r.se.traceparent})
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
