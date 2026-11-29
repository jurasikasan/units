package space

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
)

// Stream is a body's stream, as its host names it (body CONTRACT §2.2).
func Stream(body string) string { return "body_" + body + "_events" }

// Streams reads the occupants' bodies' streams with one consumer group of
// space's own. A stream is read from the moment it is followed: what a body
// told before that, space learns by asking it (GET {body}).
type Streams struct {
	Client   *redis.Client
	Group    string
	Consumer string
	Log      *slog.Logger

	mu     sync.Mutex
	bodies map[string]bool
}

// Follow reads the body's stream from now on: the group made at its end, or,
// when it is there from an earlier run, moved to its end. Following one
// already followed changes nothing.
func (s *Streams) Follow(ctx context.Context, body string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bodies[body] {
		return nil
	}
	name := Stream(body)
	err := s.Client.XGroupCreateMkStream(ctx, name, s.Group, "$").Err()
	if err != nil && strings.HasPrefix(err.Error(), "BUSYGROUP") {
		err = s.Client.XGroupSetID(ctx, name, s.Group, "$").Err()
	}
	if err != nil {
		return err
	}
	if s.bodies == nil {
		s.bodies = map[string]bool{}
	}
	s.bodies[body] = true
	return nil
}

// Unfollow stops reading it.
func (s *Streams) Unfollow(body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.bodies, body)
}

func (s *Streams) followed() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.bodies))
	for b := range s.bodies {
		out = append(out, b)
	}
	sort.Strings(out)
	return out
}

// Run reads until ctx ends, handing each entry's ce_type and data to handle
// and acknowledging it. The streams read are those followed when a read
// starts: one followed meanwhile is read from the next (at most a second).
func (s *Streams) Run(ctx context.Context, handle func(ctx context.Context, body, typ string, data []byte)) {
	for ctx.Err() == nil {
		bodies := s.followed()
		if len(bodies) == 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
			continue
		}
		args := make([]string, 0, 2*len(bodies))
		of := map[string]string{}
		for _, b := range bodies {
			args = append(args, Stream(b))
			of[Stream(b)] = b
		}
		for range bodies {
			args = append(args, ">")
		}
		res, err := s.Client.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group: s.Group, Consumer: s.Consumer, Streams: args, Count: 64, Block: time.Second,
		}).Result()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.Log.Warn("streams: read failed, trying again", "err", err.Error())
			if strings.HasPrefix(err.Error(), "NOGROUP") {
				s.refollow(ctx, bodies)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}
		for _, st := range res {
			for _, msg := range st.Messages {
				typ, _ := msg.Values["ce_type"].(string)
				data, _ := msg.Values["data"].(string)
				handle(ctx, of[st.Stream], typ, []byte(data))
				actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
				if err := s.Client.XAck(actx, st.Stream, s.Group, msg.ID).Err(); err != nil {
					s.Log.Warn("streams: ack failed", "stream", st.Stream, "entry", msg.ID, "err", err.Error())
				}
				cancel()
			}
		}
	}
}

// refollow makes the group again on streams that lost it (a stream deleted).
func (s *Streams) refollow(ctx context.Context, bodies []string) {
	for _, b := range bodies {
		err := s.Client.XGroupCreateMkStream(ctx, Stream(b), s.Group, "$").Err()
		if err != nil && !strings.HasPrefix(err.Error(), "BUSYGROUP") {
			s.Log.Warn("streams: group not made", "stream", Stream(b), "err", err.Error())
		}
	}
}
