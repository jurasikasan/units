package recorder

import (
	"context"
	"log"
	"sync"

	sharedevents "github.com/jurasikasan/units/shared/events"
	sharedredis "github.com/jurasikasan/units/shared/redis"
)

// EventStream is the Redis stream the recorder's events go to.
const EventStream = "recorder_events"

// EventSource is the CloudEvents source of every event.
const EventSource = "/devices/recorder"

// Event types (CONTRACT §4), named for MRCPv2's recorder resource (RFC 6787 §10).
const (
	TypeStartOfInput   = "recorder.start-of-input"
	TypeRecordComplete = "recorder.record-complete"
)

// Completion causes of RECORD-COMPLETE. The first four are RFC 6787 §10.4.1's;
// stopped is a close by the tool, which MRCP answers on STOP instead.
const (
	CauseSilence   = "success-silence"  // 000: nothing arrived for the idle timeout
	CauseMaxtime   = "success-maxtime"  // 001: the session reached its longest
	CauseNoInput   = "no-input-timeout" // 002: nothing ever arrived; no files
	CauseURIFail   = "uri-failure"      // 003: the store refused a file
	CauseStopped   = "stopped"          // close
	mediaTypeAudio = "audio/wav"
)

// Event is one recorder event about a session.
type Event struct {
	Type        string
	Subject     string
	Data        map[string]any
	Traceparent string
}

// Sink receives events.
type Sink interface {
	Emit(ctx context.Context, ev Event)
}

// RedisSink writes events to recorder_events in the CloudEvents envelope.
type RedisSink struct {
	pub sharedevents.Redis
}

// NewRedisSink connects to Redis (REDIS_ADDR).
func NewRedisSink(ctx context.Context) *RedisSink {
	return &RedisSink{pub: sharedevents.Redis{
		Client: sharedredis.GetRedisClient(ctx),
		Stream: EventStream,
		Source: EventSource,
	}}
}

// Emit implements Sink. A failure is logged; the recording goes on.
func (r *RedisSink) Emit(ctx context.Context, ev Event) {
	if err := r.pub.Publish(ctx, sharedevents.Event{
		Type: ev.Type, Subject: ev.Subject, Data: ev.Data, Traceparent: ev.Traceparent,
	}); err != nil {
		log.Printf("recorder: event %s: %v", ev.Type, err)
	}
}

// MemorySink keeps events in memory, for tests.
type MemorySink struct {
	mu     sync.Mutex
	events []Event
}

// Emit implements Sink.
func (m *MemorySink) Emit(_ context.Context, ev Event) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, ev)
}

// Events is a copy of what was emitted so far.
func (m *MemorySink) Events() []Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Event(nil), m.events...)
}
