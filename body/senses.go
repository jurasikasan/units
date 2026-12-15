package body

import (
	"context"
	"sync"
	"time"
)

// sense is one of the body's senses: one session at a time, opened on the
// sense's MCP tool open, its address the body's ear or eye.
type sense struct {
	channel string         // hearing, sight: the last segment of the republished ce_source
	stream  string         // the sense's stream
	closed  string         // its session-closed type
	door    *Door          // its MCP
	args    map[string]any // open's arguments
	organ   *organ         // the ear or the eye its input comes through
	input   string         // the key of open's answer the organ relays to: audio_in, video_in
	ready   string         // the key of its ready bus: hearing_in, sight_in

	mu      sync.Mutex
	session string            // the open session; empty while there is none
	at      map[string]string // what open answered: audio_in, or video_in and sight_in
	gone    chan struct{}     // signalled when the session closed by itself
	first   map[string]any    // what open answered before the body was made (openFirst); keep takes it
}

// refused is a sense's answer that the arguments it was given are wrong:
// asking again with the same would be refused again.
func refused(err error) bool {
	return IsCode(err, "bad_argument") || IsCode(err, "unsupported_recognizer")
}

// openFirst opens s's first session before its body is made, so that
// arguments the sense refuses are the spec's refusal (UNIT-216): that error
// is returned, and nothing is left open. Any other failure (the sense down,
// at capacity, too slow) is not the spec's: nil, and keep asks again as it
// does for any sense.
func (s *sense) openFirst(ctx context.Context, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	var out map[string]any
	err := s.door.Call(ctx, "open", s.args, "", &out)
	if refused(err) {
		s.door.Close()
		return err
	}
	if id, _ := out["session_id"].(string); err == nil && id != "" {
		s.mu.Lock()
		s.first = out
		s.mu.Unlock()
	}
	return nil
}

// takeFirst is the session openFirst opened, once; nil when there is none.
func (s *sense) takeFirst() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.first
	s.first = nil
	return out
}

// dropFirst closes a session openFirst opened that no body took.
func (s *sense) dropFirst() {
	if out := s.takeFirst(); out != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = s.door.Call(ctx, "close", map[string]any{"session_id": out["session_id"]}, "", nil)
		cancel()
	}
	s.door.Close()
}

func (s *sense) address() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.at
}

// keep holds a session of s open until ctx ends: opens it, waits for it to
// close by itself (a failure — its session-closed on the stream), opens
// it again; a sense that will not open is asked again every Retry. On the
// way out the session is closed.
func (b *Body) keep(ctx context.Context, s *sense) {
	s.mu.Lock()
	s.gone = make(chan struct{}, 1)
	s.mu.Unlock()
	for ctx.Err() == nil {
		var err error
		out := s.takeFirst()
		if out == nil {
			args := s.args
			if args == nil {
				args = map[string]any{}
			}
			err = s.door.Call(ctx, "open", args, "", &out)
		}
		id, _ := out["session_id"].(string)
		if err == nil && id == "" {
			err = &ToolError{Text: "open answered no session_id"}
		}
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			b.Counts.OpenErrs.Add(1)
			b.Log.Warn("sense: not opened, asking again", "sense", s.channel, "in", b.Cfg.Retry.String(), "err", err.Error())
			select {
			case <-ctx.Done():
			case <-time.After(b.Cfg.Retry):
			}
			continue
		}
		at := map[string]string{}
		for k, v := range out {
			if str, ok := v.(string); ok && k != "session_id" {
				at[k] = str
			}
		}
		b.mu.Lock()
		b.mine[id] = s
		b.mu.Unlock()
		s.mu.Lock()
		s.session, s.at = id, at
		s.mu.Unlock()
		b.Counts.Opened.Add(1)
		b.Log.Info("sense: opened", "sense", s.channel, "session", id, "at", at)
		attached := false
		if s.organ != nil {
			if err := s.organ.attach(at[s.input], id); err != nil {
				b.Counts.Errors.Add(1)
				b.Log.Warn("organ: its sense's input does not resolve", "organ", s.organ.kind, "at", at[s.input], "err", err.Error())
			} else {
				attached = true
				b.record(ctx, senseAttached, map[string]any{"organ": s.organ.kind, "sense": s.channel, "session_id": id})
			}
		}

		select {
		case <-ctx.Done():
		case <-s.gone:
			b.Log.Info("sense: its session closed, opening again", "sense", s.channel, "session", id)
		}
		s.mu.Lock()
		s.session, s.at = "", nil
		s.mu.Unlock()
		if s.organ != nil {
			_ = s.organ.attach("", "")
			// A body let go says so once, with body.let-go; a session lost
			// while it lives is told, as the organ now passes nothing on.
			if attached && ctx.Err() == nil {
				b.record(ctx, senseDetached, map[string]any{"organ": s.organ.kind, "sense": s.channel, "session_id": id})
			}
		}
		if ctx.Err() != nil {
			cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			if err := s.door.Call(cctx, "close", map[string]any{"session_id": id}, "", nil); err != nil {
				b.Log.Warn("sense: close failed", "sense", s.channel, "session", id, "err", err.Error())
			}
			cancel()
			b.forget(id)
		}
	}
	s.dropFirst() // let go before it took the session it was made with
}

// closedBy is called by the reader on a session-closed of one of the body's
// sessions: the last event of that session, so it is forgotten, and its
// sense opens a new one.
func (b *Body) closedBy(s *sense, id string) {
	b.forget(id)
	s.mu.Lock()
	current := s.session == id
	gone := s.gone
	s.mu.Unlock()
	if current && gone != nil {
		select {
		case gone <- struct{}{}:
		default:
		}
	}
}

func (b *Body) forget(id string) {
	b.mu.Lock()
	delete(b.mine, id)
	b.mu.Unlock()
}

func (b *Body) senseOf(id string) *sense {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.mine[id]
}
