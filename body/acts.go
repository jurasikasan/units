package body

import (
	"context"
	"fmt"
	"time"

	"github.com/jurasikasan/units/shared/events"
)

// actComplete is what a body reports of each act on its own stream.
const actComplete = "body.act-complete"

// Spoken is speak_aloud's answer: what went out through the mouth.
type Spoken struct {
	// Spoken is the part of the text whose sound went out (speaking's
	// spoken).
	Spoken string `json:"spoken"`
	// CompletionCause is speaking's for that phrase: normal when all of it
	// went out; absent when the mouth was paired with nobody.
	CompletionCause string `json:"completion_cause,omitempty"`
	// Listeners is how many targets the mouth sent it to.
	Listeners int `json:"listeners"`
}

// Skipped is skip_turn's answer.
type Skipped struct {
	Skipped bool `json:"skipped"`
}

// voiceSession gives the speaking session aimed at the mouth: the one there
// is, or a new one.
func (b *Body) voiceSession(ctx context.Context, traceparent string) (string, error) {
	b.mu.Lock()
	v := b.voice
	b.mu.Unlock()
	if v != "" {
		return v, nil
	}
	var out struct {
		SessionID string `json:"session_id"`
	}
	if err := b.speaking.Call(ctx, "open", map[string]any{"to": b.organs.mouth.addr, "voice_name": b.Cfg.Voice}, traceparent, &out); err != nil {
		return "", err
	}
	b.mu.Lock()
	b.voice = out.SessionID
	b.mu.Unlock()
	b.Log.Info("mouth: speaking aimed at it", "at", b.organs.mouth.addr, "session", out.SessionID)
	return out.SessionID, nil
}

func (b *Body) closeVoice() {
	if b.speaking == nil {
		return
	}
	b.mu.Lock()
	v := b.voice
	b.voice = ""
	b.mu.Unlock()
	if v != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := b.speaking.Call(ctx, "close", map[string]any{"session_id": v}, "", nil); err != nil {
			b.Log.Warn("mouth: close failed", "session", v, "err", err.Error())
		}
		cancel()
	}
	b.speaking.Close()
}

// SpeakAloud says text through speaking into the mouth, which sends it to
// every target paired with it, and answers once the phrase is spoken (its
// speak-complete), or SpeakTimeout has passed. A mouth paired with nobody
// (or closed) says nothing: no listeners, not an error.
func (b *Body) SpeakAloud(ctx context.Context, text, traceparent string) (Spoken, error) {
	n := b.listeners()
	if n == 0 {
		b.Log.Info("mouth: paired with nobody, nothing said")
		return Spoken{}, nil
	}
	var done chan map[string]any
	var session, requestID string
	defer func() {
		if session != "" {
			b.mu.Lock()
			delete(b.spoken, session)
			b.mu.Unlock()
		}
	}()
	for attempt := 0; ; attempt++ {
		var err error
		session, err = b.voiceSession(ctx, traceparent)
		if err != nil {
			return Spoken{}, fmt.Errorf("speaking: %w", err)
		}
		done = make(chan map[string]any, 8)
		b.mu.Lock()
		b.spoken[session] = done
		b.mu.Unlock()
		var out struct {
			RequestID string `json:"request_id"`
		}
		err = b.speaking.Call(ctx, "speak", map[string]any{"session_id": session, "text": text}, traceparent, &out)
		if err == nil {
			requestID = out.RequestID
			break
		}
		b.mu.Lock()
		delete(b.spoken, session)
		if b.voice == session {
			b.voice = ""
		}
		b.mu.Unlock()
		session = ""
		if attempt > 0 || !IsCode(err, "unknown_session") {
			return Spoken{}, fmt.Errorf("speaking: %w", err)
		}
	}
	deadline := time.NewTimer(b.Cfg.SpeakTimeout)
	defer deadline.Stop()
	for {
		select {
		case d := <-done:
			if rid, _ := d["request_id"].(string); rid != requestID {
				continue // an earlier phrase that outlived its act
			}
			spoken, _ := d["spoken"].(string)
			cause, _ := d["completion_cause"].(string)
			b.Log.Info("mouth: spoken", "session", session, "request_id", requestID, "spoken", spoken,
				"completion_cause", cause, "targets", b.organs.mouth.targetIDs())
			return Spoken{Spoken: spoken, CompletionCause: cause, Listeners: n}, nil
		case <-deadline.C:
			return Spoken{Listeners: n}, fmt.Errorf("timeout: the phrase was not reported spoken within %s", b.Cfg.SpeakTimeout)
		case <-ctx.Done():
			return Spoken{Listeners: n}, ctx.Err()
		}
	}
}

// act runs one act under the body's one lock and reports it on its stream.
func (b *Body) act(ctx context.Context, tool string, args any, traceparent string, do func() (any, error)) (any, error) {
	b.actLock.Lock()
	defer b.actLock.Unlock()
	started := time.Now()
	result, err := do()
	ended := time.Now()
	b.Counts.Acts.Add(1)
	data := map[string]any{
		"tool": tool, "args": args, "result": result, "is_error": err != nil,
		"started_at": stamp(started), "ended_at": stamp(ended),
	}
	if err != nil {
		b.Counts.ActErrs.Add(1)
		data["result"] = nil
		data["error"] = err.Error()
	}
	b.Log.Info("act", "tool", tool, "args", args, "result", result, "is_error", err != nil, "act_ms", ended.Sub(started).Milliseconds())
	pub := events.Redis{Client: b.Redis, Stream: b.Cfg.Stream, Source: SourceFor(b.Cfg.Name)}
	if perr := pub.Publish(context.WithoutCancel(ctx), events.Event{Type: actComplete, Subject: b.Cfg.ID.String(),
		Data: data, Traceparent: traceparent, Time: ended}); perr != nil {
		b.Counts.Errors.Add(1)
		b.Log.Warn("act: not recorded on the stream", "tool", tool, "err", perr.Error())
	}
	return result, err
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }
