package recollection

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
)

// Defaults of the deployment's config (CONTRACT §5).
const (
	DefaultPort        = 8080
	DefaultMemoryURL   = "http://memory:8101"
	DefaultAway        = 10 * time.Minute
	DefaultAskEvery    = time.Minute
	DefaultMaxSessions = 64

	// waiting is how many percepts wait for a session at most: past it they
	// are passed over, and whom they were of comes to mind at the next.
	waiting = 256
)

// Errors a tool answers with, by their code (CONTRACT §2).
var (
	ErrBadArgument    = errors.New("bad_argument")
	ErrCapacity       = errors.New("capacity")
	ErrUnknownSession = errors.New("unknown_session")
	ErrUnavailable    = errors.New("unavailable")
)

// Config is what a Service is made of.
type Config struct {
	Redis       *redis.Client
	Memory      Memory
	Away        time.Duration
	AskEvery    time.Duration
	MaxSessions int
	Log         *slog.Logger
}

// Service is the sense: a session for each character that recollects.
type Service struct {
	cfg   Config
	redis *redis.Client
	log   *slog.Logger

	opening  sync.Mutex // one open or close at a time
	mu       sync.Mutex // sessions, and their cursors
	sessions map[string]*session
}

type session struct {
	name    string
	owner   uuid.UUID
	senses  []string
	cursors map[string]string // stream → the last entry taken
	in      chan Percept
	stop    context.CancelFunc
	done    chan struct{}
	counts  Counts
}

// NewService starts the reading; it ends with ctx.
func NewService(ctx context.Context, cfg Config) *Service {
	s := &Service{cfg: cfg, redis: cfg.Redis, log: cfg.Log, sessions: map[string]*session{}}
	go s.follow(ctx)
	return s
}

var (
	sessionName = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)
	streamName  = regexp.MustCompile(`^[A-Za-z0-9_:.-]{1,200}$`)
)

// Open has a character recollect, and answers the stream it is told on. What
// is open already, opened the same, goes on as it was.
func (s *Service) Open(ctx context.Context, name, owner string, senses []string) (string, error) {
	if !sessionName.MatchString(name) {
		return "", fmt.Errorf("%w: name is 1 to 64 of a-z, 0-9, _ and -", ErrBadArgument)
	}
	id, err := uuid.Parse(owner)
	if err != nil || id == uuid.Nil {
		return "", fmt.Errorf("%w: owner is a uuid", ErrBadArgument)
	}
	if len(senses) == 0 {
		senses = []string{"body_" + name + "_events"}
	}
	for _, st := range senses {
		if !streamName.MatchString(st) {
			return "", fmt.Errorf("%w: senses are names of streams", ErrBadArgument)
		}
	}
	senses = slices.Compact(slices.Sorted(slices.Values(senses)))

	s.opening.Lock()
	defer s.opening.Unlock()
	s.mu.Lock()
	old, n := s.sessions[name], len(s.sessions)
	s.mu.Unlock()
	if old != nil && old.owner == id && slices.Equal(old.senses, senses) {
		return StreamFor(name), nil
	}
	if old == nil && n >= s.cfg.MaxSessions {
		return "", fmt.Errorf("%w: %d sessions are open", ErrCapacity, n)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cursors := map[string]string{}
	for _, st := range senses {
		if cursors[st], err = end(ctx, s.redis, st); err != nil {
			return "", fmt.Errorf("%w: redis: %v", ErrUnavailable, err)
		}
	}
	if err := s.redis.Persist(ctx, StreamFor(name)).Err(); err != nil {
		return "", fmt.Errorf("%w: redis: %v", ErrUnavailable, err)
	}
	if old != nil {
		s.end(old)
	}
	runCtx, stop := context.WithCancel(context.Background())
	se := &session{name: name, owner: id, senses: senses, cursors: cursors, in: make(chan Percept, waiting), stop: stop, done: make(chan struct{})}
	log := s.log.With("session", name)
	m := &mind{
		owner: id, memory: s.cfg.Memory, away: s.cfg.Away, askEvery: s.cfg.AskEvery, now: time.Now, log: log, counts: &se.counts,
		near: map[string]*meeting{}, by: map[string]string{},
		tell: func(ctx context.Context, r Recollection) error {
			return publish(ctx, s.redis, StreamFor(name), id, r)
		},
	}
	go func() {
		defer close(se.done)
		for {
			select {
			case <-runCtx.Done():
				return
			case p := <-se.in:
				m.perceive(runCtx, p)
			}
		}
	}()
	s.mu.Lock()
	s.sessions[name] = se
	s.mu.Unlock()
	log.Info("session: open", "senses", senses)
	return StreamFor(name), nil
}

// end stops a session and waits until it tells nothing more.
func (s *Service) end(se *session) {
	s.mu.Lock()
	delete(s.sessions, se.name)
	s.mu.Unlock()
	se.stop()
	<-se.done
}

// Close has a character recollect no more; its stream goes a day after.
func (s *Service) Close(ctx context.Context, name string) error {
	s.opening.Lock()
	defer s.opening.Unlock()
	s.mu.Lock()
	se := s.sessions[name]
	s.mu.Unlock()
	if se == nil {
		return fmt.Errorf("%w: %s", ErrUnknownSession, name)
	}
	s.end(se)
	s.log.Info("session: closed", "session", name)
	if err := s.redis.Expire(ctx, StreamFor(name), retention).Err(); err != nil {
		s.log.Warn("session: its stream is left without an expiry", "session", name, "err", err.Error())
	}
	return nil
}

// cursors is XREAD's list, the streams and then an entry of each: the earliest
// any session has read to.
func (s *Service) cursors() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	from := map[string]string{}
	for _, se := range s.sessions {
		for st, id := range se.cursors {
			if have, ok := from[st]; !ok || before(id, have) {
				from[st] = id
			}
		}
	}
	names := make([]string, 0, 2*len(from))
	for st := range from {
		names = append(names, st)
	}
	for _, st := range names[:len(names):len(names)] {
		names = append(names, from[st])
	}
	return names
}

// deliver gives an entry to each session that follows its stream and has not
// had it.
func (s *Service) deliver(stream, id string, p Percept, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, se := range s.sessions {
		at, follows := se.cursors[stream]
		if !follows || !before(at, id) {
			continue
		}
		se.cursors[stream] = id
		if !ok {
			continue
		}
		select {
		case se.in <- p:
		default:
			se.counts.Dropped.Add(1)
		}
	}
}

// before compares two ids of entries, <milliseconds>-<sequence>.
func before(a, b string) bool {
	part := func(id string) (ms, seq uint64) {
		l, r, _ := strings.Cut(id, "-")
		ms, _ = strconv.ParseUint(l, 10, 64)
		seq, _ = strconv.ParseUint(r, 10, 64)
		return ms, seq
	}
	am, as := part(a)
	bm, bs := part(b)
	return am < bm || am == bm && as < bs
}

// View is a session as GET /health shows it.
type View struct {
	Name         string   `json:"name"`
	Owner        string   `json:"owner"`
	Senses       []string `json:"senses"`
	Events       string   `json:"events"`
	Perceived    int64    `json:"perceived"`
	Asked        int64    `json:"asked"`
	Told         int64    `json:"told"`
	MemoryErrors int64    `json:"memory_errors"`
	Dropped      int64    `json:"dropped"`
}

// Sessions is those open, by name.
func (s *Service) Sessions() []View {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []View{}
	for _, se := range s.sessions {
		c := &se.counts
		out = append(out, View{se.name, se.owner.String(), se.senses, StreamFor(se.name),
			c.Perceived.Load(), c.Asked.Load(), c.Told.Load(), c.MemoryErrors.Load(), c.Dropped.Load()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
