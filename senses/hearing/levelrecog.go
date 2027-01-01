package hearing

import (
	"context"
	"fmt"
	"time"

	"github.com/jurasikasan/units/senses/hearing/internal/level"
)

// RecognizerLevel measures the line's level and finds silence: levelrecog.*.
const RecognizerLevel = "level"

// Event types of the level recognizer (C5 §3). MRCP has no such resource;
// it is named as §8 names one.
const (
	TypeLevelStartOfInput        = "levelrecog.start-of-input"
	TypeLevelRecognitionComplete = "levelrecog.recognition-complete"
)

// What a levelrecog event found, its "finding".
const (
	FindingSilence = "silence"
	FindingLevel   = "level"
)

// Defaults of the level recognizer (C5 §2.1): HEARING_LEVEL_SILENCE_DBFS,
// HEARING_LEVEL_SILENCE, HEARING_LEVEL_INTERVAL.
const (
	DefaultLevelSilenceDBFS = level.DefaultSilenceDBFS
	DefaultLevelSilence     = level.DefaultMinSilence
	DefaultLevelInterval    = level.DefaultInterval
)

// levelOptions applies the level recognizer's own open arguments to cfg
// (C5 §2.1): given without "level" they are bad_argument.
func levelOptions(o Options, want bool, cfg *Config) error {
	if !want && (o.LevelSilenceDBFS != 0 || o.LevelSilence != 0 || o.LevelInterval != 0) {
		return fmt.Errorf("bad_argument: level_* given, but recognize does not ask for level")
	}
	if o.LevelSilence < 0 || o.LevelInterval < 0 {
		return fmt.Errorf("bad_argument: a timing below zero")
	}
	if o.LevelSilenceDBFS > 0 {
		return fmt.Errorf("bad_argument: level_silence_dbfs %v is above full scale", o.LevelSilenceDBFS)
	}
	if o.LevelSilenceDBFS != 0 {
		cfg.LevelSilenceDBFS = o.LevelSilenceDBFS
	}
	if o.LevelSilence > 0 {
		cfg.LevelSilence = o.LevelSilence
	}
	if o.LevelInterval > 0 {
		cfg.LevelInterval = o.LevelInterval
	}
	return nil
}

// levelRecog is the level recognizer of one source (resource levelrecog, C5
// §3): it reports silence on the source's sound — levelrecog.start-of-input
// once a silence has lasted the session's minimum, its recognition-complete
// when sound comes back — and the sound's level over every interval, as a
// recognition-complete of its own. Facts only: what a silence means is the
// consumer's.
//
// What measures is internal/level, which knows samples and times only; this
// is what makes its findings events.
type levelRecog struct {
	se      *session
	name    string
	det     *level.Detector
	out     chan func()
	silence string // the request_id of the silence reported started; "" none
}

func newLevelRecog(se *session, name string) *levelRecog {
	return &levelRecog{se: se, name: name, out: se.emitter(), det: level.New(level.Params{
		SilenceDBFS: se.cfg.LevelSilenceDBFS,
		MinSilence:  se.cfg.LevelSilence,
		Interval:    se.cfg.LevelInterval,
	})}
}

func (r *levelRecog) hear(ctx context.Context, pcm []int16, first time.Time) {
	r.take(ctx, r.det.Push(pcm, first))
}

// quiet: a sender that sent nothing is silent by the clock. A source gone
// from rtpin is silent "for good"; it leaves the session at the idle
// timeout, so its silence is not counted past that.
func (r *levelRecog) quiet(ctx context.Context, silent time.Duration) {
	silent = min(silent, r.se.svc.cfg.IdleTimeout)
	r.take(ctx, r.det.Quiet(silent))
}

func (r *levelRecog) end(ctx context.Context) {
	r.take(ctx, r.det.End())
	close(r.out)
}

func (r *levelRecog) release() {}

func (r *levelRecog) take(ctx context.Context, fs []level.Finding) {
	for _, f := range fs {
		switch f.Kind {
		case level.SilenceStarted:
			r.silence = newID("level")
			r.queue(ctx, TypeLevelStartOfInput, map[string]any{
				"request_id": r.silence,
				"finding":    FindingSilence,
				"started_at": stamp(f.Start),
			})
		case level.SilenceEnded:
			r.complete(ctx, r.silence, FindingSilence, f)
			r.silence = ""
		case level.Level:
			r.complete(ctx, newID("level"), FindingLevel, f)
		}
	}
}

func (r *levelRecog) complete(ctx context.Context, id, finding string, f level.Finding) {
	r.queue(ctx, TypeLevelRecognitionComplete, map[string]any{
		"request_id":       id,
		"completion_cause": CauseSuccess,
		"finding":          finding,
		"level_dbfs":       f.LevelDBFS,
		"peak_dbfs":        f.PeakDBFS,
		"started_at":       stamp(f.Start),
		"ended_at":         stamp(f.End),
	})
}

func (r *levelRecog) queue(ctx context.Context, typ string, data map[string]any) {
	se := r.se
	data["session_id"] = se.id
	data["source"] = r.name
	data["input_type"] = RecognizerLevel
	r.out <- func() {
		se.cfg.Sink.Emit(ctx, Event{Type: typ, Subject: se.id, Data: data, Traceparent: se.traceparent})
	}
}
