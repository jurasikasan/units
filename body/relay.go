package body

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"

	"github.com/jurasikasan/units/shared/events"
	sharedredis "github.com/jurasikasan/units/shared/redis"
)

// named are the types the senses' contracts name today, and the body's
// manifest with them: what a reader of its stream may expect. A body
// republishes every event of its own sessions, of these types or not
// (UNIT-216): what a session was asked to recognise is what it passes on.
// One of no listed type is counted (unlisted), so a manifest that lags
// behind a sense shows.
var named = map[string]bool{
	"speechrecog.start-of-input":        true,
	"speechrecog.recognition-complete":  true,
	"speechrecog.session-closed":        true,
	"dtmfrecog.start-of-input":          true,
	"dtmfrecog.recognition-complete":    true,
	"tonerecog.start-of-input":          true,
	"tonerecog.recognition-complete":    true,
	"levelrecog.start-of-input":         true,
	"levelrecog.recognition-complete":   true,
	"qualityrecog.recognition-complete": true,
	"voicerecog.recognition-complete":   true,
	"soundrecog.start-of-input":         true,
	"soundrecog.recognition-complete":   true,
	"sightrecog.start-of-input":         true,
	"sightrecog.recognition-complete":   true,
	"sightrecog.session-closed":         true,
	"propriorecog.current-state":        true,
	"propriorecog.recognition-complete": true,
	"propriorecog.session-closed":       true,
}

// startOfSpeech is hearing's word that someone began to speak: what cuts a
// phrase of a body with barge_in.
const startOfSpeech = "speechrecog.start-of-input"

// endOfSpeech closes what a start-of-input opened, by its request_id: until
// it comes, a body with barge_in says no new phrase over it (UNIT-231).
const endOfSpeech = "speechrecog.recognition-complete"

// What a body reads of speaking's stream, about its own speaking sessions.
const (
	speechMarker   = "speechsynth.speech-marker"
	speakComplete  = "speechsynth.speak-complete"
	speakingClosed = "speechsynth.session-closed"
)

// ensureGroups creates the body's group on each stream (and the stream, if
// nothing has written yet), at its end: a body perceives from its start.
func ensureGroups(ctx context.Context, rdb *redis.Client, streams []string, group string) error {
	for _, name := range streams {
		err := rdb.XGroupCreateMkStream(ctx, name, group, "$").Err()
		if err != nil && !strings.HasPrefix(err.Error(), "BUSYGROUP") {
			return fmt.Errorf("group %s on %s: %w", group, name, err)
		}
	}
	return nil
}

func (b *Body) take(ctx context.Context, stream string, f map[string]any) {
	str := func(k string) string { s, _ := f[k].(string); return s }
	typ, subject := str("ce_type"), str("ce_subject")
	if stream == SpeechStream {
		b.heardFromMouth(typ, subject, str("data"))
		return
	}
	s := b.senseOf(subject)
	if s == nil { // the host hands a body only its own; one closed meanwhile
		return
	}
	if !named[typ] {
		b.Counts.Unlisted.Add(1)
	}
	if !b.reaches(ctx, typ, str("data")) {
		b.Counts.SleptThrough.Add(1)
	} else if err := b.republish(ctx, s, f); err != nil {
		b.Counts.Errors.Add(1)
		b.Log.Warn("relay: not republished", "type", typ, "session", subject, "err", err.Error())
	} else {
		b.Counts.Relayed.Add(1)
	}
	if strings.HasSuffix(typ, currentState) {
		s.says(subject, str("data"))
	}
	if s == b.hearing {
		switch typ {
		case startOfSpeech:
			b.startOfInput(str("data"))
		case endOfSpeech:
			b.endOfInput(str("data"))
		}
	}
	if typ == s.closed {
		if s == b.hearing {
			b.endOfInput("") // what was open on that session ends with it
		}
		b.closedBy(s, subject)
	}
}

// republish puts a sense's event onto the body's stream as it came — its id,
// type, time, trace and data unchanged — from /bodies/<name>/<channel>,
// about the body.
func (b *Body) republish(ctx context.Context, s *sense, f map[string]any) error {
	out := map[string]any{
		"ce_specversion":     "1.0",
		"ce_source":          SourceFor(b.Cfg.Name) + "/" + s.channel,
		"ce_subject":         b.Cfg.ID.String(),
		"ce_datacontenttype": "application/json",
	}
	for _, k := range []string{"ce_id", "ce_type", "ce_time", "ce_traceparent", "data"} {
		if v, ok := f[k]; ok {
			out[k] = v
		}
	}
	return b.xadd(ctx, out)
}

// publish puts one of the body's own events (an act, an organ's, its life)
// on its stream, from /bodies/<name>.
func (b *Body) publish(ctx context.Context, e events.Event) error {
	f, err := events.Fields(SourceFor(b.Cfg.Name), e)
	if err != nil {
		return err
	}
	return b.xadd(ctx, f)
}

// xadd is every write to the body's stream: each trims it to about
// Cfg.StreamMaxLen entries (MAXLEN ~), none when that is 0.
func (b *Body) xadd(ctx context.Context, f map[string]any) error {
	args := sharedredis.XAddArgs(b.Cfg.Stream, f)
	if n := b.Cfg.StreamMaxLen; n > 0 {
		args.MaxLen, args.Approx = n, true
	}
	if err := b.Redis.XAdd(ctx, args).Err(); err != nil {
		return fmt.Errorf("XAdd %s: %w", b.Cfg.Stream, err)
	}
	return nil
}

// heardFromMouth takes speaking's events about the body's own speaking
// sessions: a speak-complete goes to the act waiting for it; a closed
// session is forgotten, so the next phrase opens another. Those paired in
// words are told of the phrase by the same events (words.go), whether or not
// an act still waits for it.
func (b *Body) heardFromMouth(typ, session, data string) {
	switch typ {
	case speechMarker:
		var d struct {
			RequestID string `json:"request_id"`
			Text      string `json:"text"`
		}
		_ = json.Unmarshal([]byte(data), &d)
		b.wordsBegin(session, d.RequestID, d.Text, time.Now())
	case speakComplete:
		var said struct {
			RequestID string `json:"request_id"`
			Spoken    string `json:"spoken"`
		}
		_ = json.Unmarshal([]byte(data), &said)
		if said.RequestID != "" {
			b.wordsEnd(session, said.RequestID, said.Spoken, time.Now())
		}
		b.mu.Lock()
		ch := b.spoken[session]
		b.mu.Unlock()
		if ch == nil {
			return
		}
		var d map[string]any
		if json.Unmarshal([]byte(data), &d) != nil {
			return
		}
		select {
		case ch <- d:
		default:
		}
	case speakingClosed:
		b.wordsEnd(session, "", "", time.Now())
		b.mu.Lock()
		if b.voice == session {
			b.voice = ""
			b.Log.Info("mouth: its speaking session closed", "session", session)
		}
		b.mu.Unlock()
	}
}
