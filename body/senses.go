package body

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sync"
	"time"
)

// sense is one of the body's senses: one session at a time, opened on the
// sense's MCP tool open, its address the body's ear or eye.
type sense struct {
	channel string         // hearing, sight, proprioception: the last segment of the republished ce_source
	stream  string         // the sense's stream
	closed  string         // its session-closed type
	door    *Door          // its MCP
	args    map[string]any // open's arguments
	organ   *organ         // the ear or the eye its input comes through; nil: one the body itself tells
	input   string         // the key of open's answer the organ relays to: audio_in, video_in
	ready   string         // the key of its ready bus: hearing_in, sight_in, proprioception_in

	mu      sync.Mutex
	session string            // the open session; empty while there is none
	at      map[string]string // what open answered: audio_in, or video_in and sight_in
	gone    chan struct{}     // the open session's own: signalled when it closed by itself, or was found gone
	state   *Now              // what it said is so now, its last current-state; nil: nothing yet
	said    chan struct{}     // closed when it says anew; nil while nobody waits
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

// now is what the open session answered, and its gone.
func (s *sense) now() (map[string]string, chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.at, s.gone
}

func wake(gone chan struct{}) {
	select {
	case gone <- struct{}{}:
	default:
	}
}

// sessionGone says whether a sense's answer on a ready input is that the
// session is not there: unknown (404, the sense restarted) or closed (410).
// A 404 that does not say unknown_session is somebody else's.
func sessionGone(status int, answer []byte) bool {
	return status == http.StatusGone ||
		(status == http.StatusNotFound && bytes.Contains(answer, []byte("unknown_session")))
}

// emptyPack is what a check posts: a SenML pack of no records, which a sense
// refuses (400) having found the session, so nothing is perceived by it.
var emptyPack = []byte("[]")

// checkWait bounds one check of a sense.
const checkWait = 5 * time.Second

// check asks the sense whether it has the session whose ready input is url
// (UNIT-285): a sense restarted keeps none and tells nobody. gone: it has
// not; an error: it did not answer, so nothing is known of the session.
func (b *Body) check(ctx context.Context, url string) (gone bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, checkWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(emptyPack))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/senml+json")
	resp, err := b.HTTP.Do(req)
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
	return sessionGone(resp.StatusCode, answer), err
}

// watch waits until the session is over: ctx ended, it closed by itself (its
// session-closed on the stream), or the sense, asked every SenseCheck or
// answering a pack, no longer has it.
func (b *Body) watch(ctx context.Context, s *sense, id string) {
	at, gone := s.now()
	tick := time.NewTicker(b.Cfg.SenseCheck)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-gone:
			return
		case <-tick.C:
		}
		if at[s.ready] == "" {
			continue // a sense with no ready input cannot be asked
		}
		lost, err := b.check(ctx, at[s.ready])
		if ctx.Err() != nil || lost {
			return
		}
		if s.organ != nil && s.organ.setSilent(err != nil) {
			if err != nil {
				b.Log.Warn("sense: does not answer", "sense", s.channel, "session", id, "err", err.Error())
			} else {
				b.Log.Info("sense: answers again, its session kept", "sense", s.channel, "session", id)
			}
		}
	}
}

// keep holds a session of s open until ctx ends: opens it, waits for it to
// close by itself (a failure — its session-closed on the stream) or to be
// found gone (the sense restarted), opens it again; a sense that will not open is asked again every Retry. On the
// way out the session is closed.
func (b *Body) keep(ctx context.Context, s *sense) {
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
		s.session, s.at, s.gone = id, at, make(chan struct{}, 1)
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

		if s == b.within {
			poke(b.feel) // a new session is told how the body is
		}

		b.watch(ctx, s, id)
		if ctx.Err() == nil {
			b.over(ctx, s, id)
		}
		s.mu.Lock()
		s.session, s.at, s.state = "", nil, nil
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

// over is a session that ended while the body lives. One that said so was
// forgotten by its session-closed (closedBy); any other was found gone.
func (b *Body) over(ctx context.Context, s *sense, id string) {
	if b.senseOf(id) == nil {
		b.Log.Info("sense: its session closed, opening again", "sense", s.channel, "session", id)
		return
	}
	b.Counts.Lost.Add(1)
	b.Log.Warn("sense: its session is gone without a word, opening again", "sense", s.channel, "session", id)
	if s == b.hearing {
		b.endOfInput("") // whoever was speaking on it is reported no more
	}
	// It stays the body's own: what it reported before it went may still be
	// on its way. Closed all the same, so that one still held somewhere (a
	// ready input that leads to another sense than the MCP does) is not left.
	cctx, cancel := context.WithTimeout(ctx, checkWait)
	defer cancel()
	_ = s.door.Call(cctx, "close", map[string]any{"session_id": id}, "", nil)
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
	if current {
		wake(gone)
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
