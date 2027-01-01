package recollection

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"

	"github.com/jurasikasan/units/shared/events"
	sharedredis "github.com/jurasikasan/units/shared/redis"
)

const (
	streamTemplate = "recollection_{name}_events"
	eventSource    = "/senses/recollection"
	// typeRecognition is the one event: the recognizer shape of every sense.
	typeRecognition = "recollectionrecog.recognition-complete"
	// retention is how long a closed session's stream stays readable.
	retention = 24 * time.Hour

	suffixStart       = ".start-of-input"
	suffixRecognition = ".recognition-complete"
)

// StreamFor is the stream the session called name tells on.
func StreamFor(name string) string { return strings.ReplaceAll(streamTemplate, "{name}", name) }

var ssrc = regexp.MustCompile(`^[0-9a-f]{8}$`)

// nameless is a source that is nobody known: none, or an RTP SSRC, another for
// the same voice each time.
func nameless(source string) bool {
	source = strings.TrimSpace(source)
	return source == "" || ssrc.MatchString(source)
}

// ParsePercept reads another sense's event. Not ok: it marks nobody.
func ParsePercept(fields map[string]any) (p Percept, ok bool) {
	str := func(k string) string { s, _ := fields[k].(string); return s }
	typ := str("ce_type")
	if !strings.HasSuffix(typ, suffixStart) && !strings.HasSuffix(typ, suffixRecognition) {
		return p, false
	}
	var data struct {
		Source    string    `json:"source"`
		StartedAt time.Time `json:"started_at"`
		EndedAt   time.Time `json:"ended_at"`
	}
	if json.Unmarshal([]byte(str("data")), &data) != nil || data.StartedAt.IsZero() || nameless(data.Source) {
		return p, false
	}
	p = Percept{Mark: Mark{path.Base(strings.TrimRight(str("ce_source"), "/")), data.Source}, At: data.EndedAt, Traceparent: str("ce_traceparent")}
	if p.At.Before(data.StartedAt) {
		p.At = data.StartedAt
	}
	// What memory would refuse is not asked.
	return p, senseWord.MatchString(p.Sense) && p.Sense != Channel && len(p.Value) <= 512 && !strings.ContainsRune(p.Value, 0)
}

// senseWord is what memory takes for a sense.
var senseWord = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// publish tells one recollection on a session's stream.
func publish(ctx context.Context, client *redis.Client, stream string, owner uuid.UUID, r Recollection) error {
	at := r.At.UTC().Format("2006-01-02T15:04:05.000Z")
	f, err := events.Fields(eventSource, events.Event{Type: typeRecognition, Subject: owner.String(), Traceparent: r.Traceparent,
		Data: map[string]any{
			"request_id": "rc-" + uuid.NewString()[:8], "completion_cause": "success", "input_type": Channel,
			"source": r.Source, "text": r.Text, "started_at": at, "ended_at": at,
			"is_state": true, "visit": r.Visit, "urgency": "low", "cards": r.Cards,
		}})
	if err != nil {
		return err
	}
	args := sharedredis.XAddArgs(stream, f)
	args.MaxLen, args.Approx = sharedredis.EphemeralStreamMaxLen, true
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return client.XAdd(ctx, args).Err()
}

// end is the id of a stream's last entry: what comes after it is followed.
func end(ctx context.Context, client *redis.Client, stream string) (string, error) {
	last, err := client.XRevRangeN(ctx, stream, "+", "-", 1).Result()
	if err != nil || len(last) == 0 {
		return "0-0", err
	}
	return last[0].ID, nil
}

// follow reads every stream the sessions follow until ctx ends, one reader for
// them all, and hands each entry to those who follow its stream.
func (s *Service) follow(ctx context.Context) {
	pause := func(d time.Duration) {
		select {
		case <-ctx.Done():
		case <-time.After(d):
		}
	}
	for ctx.Err() == nil {
		names := s.cursors()
		if len(names) == 0 {
			pause(100 * time.Millisecond)
			continue
		}
		res, err := s.redis.XRead(ctx, &redis.XReadArgs{Streams: names, Count: 256, Block: 250 * time.Millisecond}).Result()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if err != nil {
			if ctx.Err() == nil {
				s.log.Warn("streams: read failed, trying again", "err", err.Error())
				pause(time.Second)
			}
			continue
		}
		for _, st := range res {
			for _, msg := range st.Messages {
				p, ok := ParsePercept(msg.Values)
				s.deliver(st.Stream, msg.ID, p, ok)
			}
		}
	}
}
