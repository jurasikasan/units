package hearing

import (
	"context"
	"time"

	"github.com/jurasikasan/units/senses/hearing/internal/dtmf"
)

// dtmfRecog is the dtmf recognizer of one source (resource dtmfrecog, C5 §3):
// it finds in-band DTMF digits in the source's 16 kHz sound and reports them
// in runs. A run begins with its first digit (dtmfrecog.start-of-input) and
// is complete (dtmfrecog.recognition-complete, the digits in order) when no
// next digit began within the session's inter-digit timeout after the last
// one ended, or when the session's term char ended, or when the source
// leaves or the session ends.
//
// What finds the digits is internal/dtmf, which knows samples and times only;
// this is what makes them events.
type dtmfRecog struct {
	se   *session
	name string
	det  *dtmf.Detector
	out  chan func()
	run  *dtmfRun // the run open now; nil for none
}

type dtmfRun struct {
	id     string
	digits []byte
	start  time.Time // the first digit's tone began
	end    time.Time // the last digit's tone ended, or was last heard
}

func newDTMFRecog(se *session, name string) *dtmfRecog {
	return &dtmfRecog{se: se, name: name, det: dtmf.New(dtmf.Params{}), out: se.emitter()}
}

func (r *dtmfRecog) hear(ctx context.Context, pcm []int16, first time.Time) {
	r.take(ctx, r.det.Push(pcm, first))
	// Times are the RTP timeline's: the timeout runs on the audio heard.
	if r.run != nil && !r.det.Sounding() && !r.det.Now().Before(r.run.end.Add(r.se.cfg.DTMFInterDigit)) {
		r.complete(ctx)
	}
}

// quiet: a sender that stopped sending gives no audio to time the pause by;
// no packet at all for the inter-digit timeout completes the run the same way.
func (r *dtmfRecog) quiet(ctx context.Context, silent time.Duration) {
	if r.run == nil || silent < r.se.cfg.DTMFInterDigit {
		return
	}
	r.take(ctx, r.det.End())
	r.complete(ctx)
}

func (r *dtmfRecog) end(ctx context.Context) {
	r.take(ctx, r.det.End())
	if r.run != nil {
		r.complete(ctx)
	}
	close(r.out)
}

func (r *dtmfRecog) release() {}

// take turns the detector's beginnings and endings into the run.
func (r *dtmfRecog) take(ctx context.Context, changes []dtmf.Change) {
	for _, c := range changes {
		if c.Ended {
			if r.run == nil {
				continue
			}
			r.run.end = c.End
			if r.se.want.dtmfTerm != 0 && c.Digit == r.se.want.dtmfTerm {
				r.complete(ctx)
			}
			continue
		}
		// A digit that began past the timeout starts a run of its own, even
		// when both came in one push.
		if r.run != nil && !c.Start.Before(r.run.end.Add(r.se.cfg.DTMFInterDigit)) {
			r.complete(ctx)
		}
		if r.run == nil {
			r.run = &dtmfRun{id: newID("dtmf"), start: c.Start}
			r.queue(ctx, TypeDTMFStartOfInput, map[string]any{
				"request_id": r.run.id,
				"input_type": RecognizerDTMF,
				"started_at": stamp(c.Start),
			})
		}
		r.run.digits = append(r.run.digits, c.Digit)
		r.run.end = c.End
	}
}

// complete reports the open run. Every digit heard is a success: a run is
// only ever made of digits.
func (r *dtmfRecog) complete(ctx context.Context) {
	run := r.run
	r.run = nil
	r.queue(ctx, TypeDTMFRecognitionComplete, map[string]any{
		"request_id":       run.id,
		"input_type":       RecognizerDTMF,
		"completion_cause": CauseSuccess,
		"digits":           string(run.digits),
		"started_at":       stamp(run.start),
		"ended_at":         stamp(run.end),
	})
}

func (r *dtmfRecog) queue(ctx context.Context, typ string, data map[string]any) {
	se := r.se
	data["session_id"] = se.id
	data["source"] = r.name
	r.out <- func() {
		se.cfg.Sink.Emit(ctx, Event{Type: typ, Subject: se.id, Data: data, Traceparent: se.traceparent})
	}
}
