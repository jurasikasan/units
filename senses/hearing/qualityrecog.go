package hearing

import (
	"context"
	"fmt"
	"time"

	"github.com/jurasikasan/units/senses/hearing/internal/quality"
	"github.com/jurasikasan/units/senses/hearing/internal/rtpin"
)

// RecognizerQuality measures how each source's RTP came: qualityrecog.*.
const RecognizerQuality = "quality"

// TypeQualityRecognitionComplete is the quality recognizer's one event (C5
// §3): a measurement, with no start-of-input.
const TypeQualityRecognitionComplete = "qualityrecog.recognition-complete"

// DefaultQualityInterval is HEARING_QUALITY_INTERVAL: how often a source's
// figures are reported while its packets come (C5 §2.1).
const DefaultQualityInterval = 5 * time.Second

// qualityOptions applies the quality recognizer's own open argument to cfg
// (C5 §2.1): given without "quality" it is bad_argument.
func qualityOptions(o Options, want bool, cfg *Config) error {
	if !want && o.QualityInterval != 0 {
		return fmt.Errorf("bad_argument: quality_* given, but recognize does not ask for quality")
	}
	if o.QualityInterval < 0 {
		return fmt.Errorf("bad_argument: a timing below zero")
	}
	if o.QualityInterval > 0 {
		cfg.QualityInterval = o.QualityInterval
	}
	return nil
}

// packetTap is a recognizer of the way, not the sound (C5 §3, Quality): it gets the
// source's packets as they came, from rtpin.
type packetTap interface {
	packets(ctx context.Context, ps []rtpin.Packet)
}

// qualityRecog is the quality recognizer of one source (resource
// qualityrecog, C5 §3): it taps rtpin, not the samples, and reports the
// source's packets received, expected, lost, late, reordered and duplicated
// and its interarrival jitter, from its first packet on — every interval of
// the arrival clock while packets come, and a final one when the source
// leaves or the session ends.
//
// What counts is internal/quality, which knows packets and times only; this
// is what makes its figures events.
type qualityRecog struct {
	se     *session
	name   string
	tr     *quality.Tracker
	out    chan func()
	any    bool
	lastAt time.Time // the arrival the last report was made at
}

func newQualityRecog(se *session, name string) *qualityRecog {
	return &qualityRecog{se: se, name: name, tr: quality.New(), out: se.emitter()}
}

func (r *qualityRecog) packets(ctx context.Context, ps []rtpin.Packet) {
	for _, p := range ps {
		r.tr.Packet(p.Seq, p.Timestamp, p.Rate, p.Arrival, p.Played)
		if !r.any {
			r.any, r.lastAt = true, p.Arrival
		}
	}
	// On the arrival clock: what is measured is the way the packets came.
	if last := r.tr.Stats().Last; last.Sub(r.lastAt) >= r.se.cfg.QualityInterval {
		r.lastAt = last
		r.report(ctx, false)
	}
}

func (r *qualityRecog) hear(context.Context, []int16, time.Time) {}

// quiet: nothing came, so nothing changed; the figures wait for packets or
// the end.
func (r *qualityRecog) quiet(context.Context, time.Duration) {}

func (r *qualityRecog) end(ctx context.Context) {
	if r.any {
		r.report(ctx, true)
	}
	close(r.out)
}

func (r *qualityRecog) release() {}

func (r *qualityRecog) report(ctx context.Context, final bool) {
	st := r.tr.Stats()
	se := r.se
	data := map[string]any{
		"session_id":       se.id,
		"request_id":       newID("quality"),
		"source":           r.name,
		"input_type":       RecognizerQuality,
		"completion_cause": CauseSuccess,
		"final":            final,
		"received":         st.Received,
		"expected":         st.Expected,
		"lost":             st.Lost,
		"late":             st.Late,
		"reordered":        st.Reordered,
		"duplicated":       st.Duplicated,
		"jitter_ms":        st.JitterMS,
		"started_at":       stamp(st.First),
		"ended_at":         stamp(st.Last),
	}
	r.out <- func() {
		se.cfg.Sink.Emit(ctx, Event{Type: TypeQualityRecognitionComplete, Subject: se.id, Data: data, Traceparent: se.traceparent})
	}
}
