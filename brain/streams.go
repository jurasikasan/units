package brain

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
)

// Streams are the paths in: the senses' Redis streams named in BRAIN_SENSES,
// read by one consumer group so a restart resumes where the brain left off.
type Streams struct {
	Client   *redis.Client
	Names    []string
	Group    string
	Consumer string
	// Ledger acknowledges what cannot be read; the rest whoever takes it does.
	Ledger *Ledger
}

// Ensure creates the group on each stream (and the stream, if no sense has
// written yet). A new group starts at the stream's end: on its first start
// the brain perceives from now, not the stream's history.
func (s Streams) Ensure(ctx context.Context) error {
	for _, name := range s.Names {
		err := s.Client.XGroupCreateMkStream(ctx, name, s.Group, "$").Err()
		if err != nil && !strings.HasPrefix(err.Error(), "BUSYGROUP") {
			return fmt.Errorf("group %s on %s: %w", s.Group, name, err)
		}
	}
	return nil
}

func pendingEmpty(res []redis.XStream) bool {
	for _, st := range res {
		if len(st.Messages) > 0 {
			return false
		}
	}
	return true
}

// Run reads the streams until ctx ends and gives each entry to out as an
// Event, which stays pending until it is done with (ledger.go). An entry it
// cannot read is counted, logged and acknowledged: a bad entry is never read
// again. out is bounded, so a brain that is behind slows the reading, never
// grows a queue.
func (s Streams) Run(ctx context.Context, out chan<- Event, counts *Counts, log *slog.Logger) {
	// First what was delivered to this consumer and never acknowledged (a
	// brain that stopped before it was done with it), to its end; then what is new.
	pending, after := true, map[string]string{}
	for ctx.Err() == nil {
		streams := make([]string, 0, 2*len(s.Names))
		streams = append(streams, s.Names...)
		for _, name := range s.Names {
			switch {
			case !pending:
				streams = append(streams, ">")
			case after[name] == "":
				streams = append(streams, "0")
			default:
				streams = append(streams, after[name])
			}
		}
		args := &redis.XReadGroupArgs{Group: s.Group, Consumer: s.Consumer, Streams: streams, Count: 64, Block: time.Second}
		if pending {
			args.Block = -1 // the pending history answers at once: no BLOCK
		}
		res, err := s.Client.XReadGroup(ctx, args).Result()
		if errors.Is(err, redis.Nil) {
			pending = false
			continue
		}
		if err == nil && pending && pendingEmpty(res) {
			pending = false
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Warn("streams: read failed, trying again", "err", err.Error())
			if strings.HasPrefix(err.Error(), "NOGROUP") {
				_ = s.Ensure(ctx)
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
				ref := Ref{Stream: st.Stream, ID: msg.ID}
				if pending {
					after[st.Stream] = msg.ID
					if len(msg.Values) == 0 {
						log.Warn("streams: an entry not yet done with is no longer on its stream", "stream", st.Stream, "entry", msg.ID)
						s.Ledger.Done(ref)
						continue
					}
				}
				counts.Read.Add(1)
				ev, err := ParseEvent(msg.Values, time.Now())
				if err != nil {
					counts.Malformed.Add(1)
					log.Warn("streams: entry dropped", "stream", st.Stream, "entry", msg.ID, "err", err.Error())
					s.Ledger.Done(ref)
					continue
				}
				if ev.Ref = ref; ev.Percept != nil {
					ev.Percept.Ref = ref
				}
				select {
				case out <- ev:
				case <-ctx.Done():
					return
				}
			}
		}
	}
}
