package brain

import (
	"context"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"

	"github.com/jurasikasan/units/shared/events"
	sharedredis "github.com/jurasikasan/units/shared/redis"
)

// What a brain tells of itself on its own stream (CONTRACT §2.8): a
// thought's passport, never its texts. Acts stay the body's
// (body.act-complete, linked by traceparent), texts stay in threads.
const (
	// TypeThought is one answered thought.
	TypeThought = "brain.thought"
	// TypeNoThought is a thought that did not happen, though it may have
	// cost a call: the model failed, or the thought was withdrawn.
	TypeNoThought = "brain.no-thought"

	streamTemplate = "brain_{name}_events"
	sourceTemplate = "/brains/{name}"
)

// StreamFor is the stream a brain called name publishes on.
func StreamFor(name string) string { return strings.ReplaceAll(streamTemplate, "{name}", name) }

// SourceFor is the ce_source of a brain called name.
func SourceFor(name string) string { return strings.ReplaceAll(sourceTemplate, "{name}", name) }

// Publisher puts a brain's events on its stream.
type Publisher interface {
	Publish(ctx context.Context, e events.Event) error
}

// Outbox is a brain's own stream in Redis, in the envelope of
// contracts/events.md, capped at shared/redis's EphemeralStreamMaxLen
// entries (approximately): a judge or a watchdog reads it as it comes or
// soon after; it is no archive.
type Outbox struct {
	Client *redis.Client
	Stream string
	Source string
}

// Publish writes e as one entry on the stream.
func (o Outbox) Publish(ctx context.Context, e events.Event) error {
	f, err := events.Fields(o.Source, e)
	if err != nil {
		return err
	}
	args := sharedredis.XAddArgs(o.Stream, f)
	args.MaxLen, args.Approx = sharedredis.EphemeralStreamMaxLen, true
	return o.Client.XAdd(ctx, args).Err()
}

// publish sends one event of the brain's, about its subject; a failure is
// logged and counted, and stops nothing.
func (m *Mind) publish(ctx context.Context, typ, traceparent string, data map[string]any) {
	if m.Events == nil {
		return
	}
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	err := m.Events.Publish(pctx, events.Event{Type: typ, Subject: m.Cfg.Self.String(), Data: data,
		Traceparent: traceparent, Time: m.now()})
	if err != nil {
		m.Counts.EventErrors.Add(1)
		m.Log.Warn("events: not published", "type", typ, "err", err.Error())
	}
}

// takenRefs are the percepts a thought took, as brain.thought names them:
// fired is true for a percept of a channel that starts thoughts (what made
// the tick fire, §3), false for a quiet channel's, which came along.
func (m *Mind) takenRefs(ps []Percept) []map[string]any {
	out := make([]map[string]any, 0, len(ps))
	for _, p := range ps {
		out = append(out, map[string]any{"ce_id": p.ID, "ce_source": p.Source, "channel": p.Channel, "type": p.Type, "fired": m.starts(p.Channel)})
	}
	return out
}
