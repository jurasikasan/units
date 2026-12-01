// Package recorder is a sound recorder for calls (CONTRACT.md): one session per
// recording, one UDP port per leg, RTP in, each leg placed on one timeline,
// written as a WAV per leg and a mix into artifact_store, RECORD-COMPLETE on
// recorder_events. A leg can relay what it takes on, byte for byte, so the
// recorder can sit in a line that has only one destination.
package recorder

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"regexp"
	"strconv"
	"sync"
	"time"

	rtp "github.com/pion/rtp"
)

// Defaults of the deployment (unit.yaml config).
const (
	DefaultPort        = 8080
	DefaultHost        = "recorder"
	DefaultPortMin     = 47000
	DefaultPortMax     = 47199
	DefaultMaxSessions = 8
	DefaultMaxDuration = 30 * time.Minute
	DefaultIdleTimeout = 60 * time.Second
	DefaultSpace       = "recordings"
	DefaultArtifactURL = "http://artifact_store:8094"

	maxLegs = 4
)

// Config is the deployment's.
type Config struct {
	Host        string // the host part of the legs' addresses
	PortMin     int
	PortMax     int
	MaxSessions int
	MaxDuration time.Duration // a session's longest, and the ceiling of open's max_duration_ms
	IdleTimeout time.Duration // nothing on any leg this long ends the session; 0 is never
	Space       string        // the artifact_store space when open names none
	Store       Store
	Sink        Sink
}

// Error is a tool error: its text starts with the code (CONTRACT §2.4).
type Error struct{ Code, Msg string }

func (e *Error) Error() string { return e.Code + ": " + e.Msg }

func errf(code, format string, a ...any) error { return &Error{code, fmt.Sprintf(format, a...)} }

var (
	legName  = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,15}$`)
	fileName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,200}$`)
	space    = regexp.MustCompile(`^[a-z][a-z0-9-]{2,31}$`)
)

// Options is what open asks for.
type Options struct {
	Legs        []string          // default far, near
	Name        string            // the files' stem; default the session id
	Space       string            // default the deployment's
	Relay       map[string]string // leg → host:port its packets go on to
	MaxDuration time.Duration     // 0: the deployment's
	IdleTimeout *time.Duration    // nil: the deployment's; 0 never
}

// Leg is one leg as the tools and the record tell it.
type Leg struct {
	Name    string `json:"leg"`
	Address string `json:"address"`
}

// Track is one leg in the record.
type Track struct {
	Leg     string `json:"leg"`
	Packets int    `json:"packets"`
	Dropped int    `json:"dropped"`
	Relayed int    `json:"relayed"`
	File    *File  `json:"file,omitempty"`
}

// Record is what RECORD-COMPLETE says, and close answers.
type Record struct {
	SessionID       string  `json:"session_id"`
	Name            string  `json:"name"`
	Space           string  `json:"space"`
	CompletionCause string  `json:"completion_cause"`
	StartedAt       string  `json:"started_at"`
	DurationMS      int64   `json:"duration_ms"`
	Tracks          []Track `json:"tracks"`
	Mix             *File   `json:"mix,omitempty"`
	Error           string  `json:"error,omitempty"`
}

// Service holds the sessions.
type Service struct {
	cfg Config

	mu       sync.Mutex
	sessions map[string]*session
	finished map[string]Record
	order    []string // finished ids, oldest first, to forget the oldest
	ports    map[int]bool
}

// NewService makes a recorder.
func NewService(cfg Config) *Service {
	if cfg.Host == "" {
		cfg.Host = DefaultHost
	}
	if cfg.MaxSessions <= 0 {
		cfg.MaxSessions = DefaultMaxSessions
	}
	if cfg.MaxDuration <= 0 {
		cfg.MaxDuration = DefaultMaxDuration
	}
	if cfg.Space == "" {
		cfg.Space = DefaultSpace
	}
	return &Service{cfg: cfg, sessions: map[string]*session{}, finished: map[string]Record{}, ports: map[int]bool{}}
}

type leg struct {
	name string
	conn *net.UDPConn
	port int
	addr string

	mu      sync.Mutex
	relay   *net.UDPAddr
	sources map[uint32]*source
	track   track
	packets int
	dropped int
	relayed int
	heard   bool
}

type session struct {
	svc         *Service
	id, name    string
	space       string
	traceparent string
	t0          time.Time
	legs        []*leg
	idle        time.Duration
	maxDur      time.Duration

	mu   sync.Mutex
	last time.Time // the last packet on any leg, or open

	once   sync.Once
	done   chan struct{} // closed when the session starts to end: no more packets
	ended  chan struct{} // closed once its record is made
	wg     sync.WaitGroup
	record Record
}

// Open starts a recording: one UDP port per leg, given out as Host:port.
func (s *Service) Open(ctx context.Context, o Options, traceparent string) (string, []Leg, error) {
	legs := o.Legs
	if len(legs) == 0 {
		legs = []string{"far", "near"}
	}
	if len(legs) > maxLegs {
		return "", nil, errf("bad_argument", "at most %d legs", maxLegs)
	}
	seen := map[string]bool{}
	for _, l := range legs {
		if !legName.MatchString(l) || l == "mix" {
			return "", nil, errf("bad_argument", "leg %q: lower-case letters, digits, '_' and '-', not mix", l)
		}
		if seen[l] {
			return "", nil, errf("bad_argument", "leg %q twice", l)
		}
		seen[l] = true
	}
	relays := map[string]*net.UDPAddr{}
	for l, to := range o.Relay {
		if !seen[l] {
			return "", nil, errf("unknown_leg", "relay of %q, which is not a leg", l)
		}
		if to == "" {
			continue
		}
		a, err := resolve(to)
		if err != nil {
			return "", nil, err
		}
		relays[l] = a
	}
	sp := o.Space
	if sp == "" {
		sp = s.cfg.Space
	}
	if !space.MatchString(sp) {
		return "", nil, errf("bad_argument", "space %q: ^[a-z][a-z0-9-]{2,31}$", sp)
	}
	id := "rec-" + randHex(4)
	name := o.Name
	if name == "" {
		name = id
	}
	if !fileName.MatchString(name) {
		return "", nil, errf("bad_argument", "name %q: ^[A-Za-z0-9_][A-Za-z0-9._-]{0,200}$", name)
	}
	maxDur := s.cfg.MaxDuration
	if o.MaxDuration > 0 && o.MaxDuration < maxDur {
		maxDur = o.MaxDuration
	}
	idle := s.cfg.IdleTimeout
	if o.IdleTimeout != nil {
		idle = *o.IdleTimeout
	}

	s.mu.Lock()
	if len(s.sessions) >= s.cfg.MaxSessions {
		s.mu.Unlock()
		return "", nil, errf("capacity", "%d recordings at once", s.cfg.MaxSessions)
	}
	now := time.Now()
	ses := &session{svc: s, id: id, name: name, space: sp, traceparent: traceparent, t0: now, last: now,
		idle: idle, maxDur: maxDur, done: make(chan struct{}), ended: make(chan struct{})}
	for _, l := range legs {
		conn, port, err := s.bindLocked()
		if err != nil {
			for _, g := range ses.legs {
				_ = g.conn.Close()
				delete(s.ports, g.port)
			}
			s.mu.Unlock()
			return "", nil, err
		}
		ses.legs = append(ses.legs, &leg{name: l, conn: conn, port: port,
			addr:    net.JoinHostPort(s.cfg.Host, strconv.Itoa(port)),
			relay:   relays[l],
			sources: map[uint32]*source{},
			track:   track{max: int64(maxDur.Seconds() * Rate)}})
	}
	s.sessions[id] = ses
	s.mu.Unlock()

	out := make([]Leg, len(ses.legs))
	for i, g := range ses.legs {
		out[i] = Leg{Name: g.name, Address: g.addr}
		ses.wg.Add(1)
		go ses.read(context.Background(), g) // the session outlives the open call
	}
	go ses.watch()
	log.Printf("recorder: %s open, legs %v, into %s/%s.*", id, legs, sp, name)
	return id, out, nil
}

// bindLocked takes the first free port of the range.
func (s *Service) bindLocked() (*net.UDPConn, int, error) {
	for p := s.cfg.PortMin; p <= s.cfg.PortMax; p++ {
		if s.ports[p] {
			continue
		}
		conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: p})
		if err != nil {
			continue
		}
		_ = conn.SetReadBuffer(1 << 20)
		s.ports[p] = true
		return conn, p, nil
	}
	return nil, 0, errf("capacity", "no free port in %d-%d", s.cfg.PortMin, s.cfg.PortMax)
}

func resolve(to string) (*net.UDPAddr, error) {
	if _, _, err := net.SplitHostPort(to); err != nil {
		return nil, errf("bad_target", "%q is not host:port", to)
	}
	a, err := net.ResolveUDPAddr("udp", to)
	if err != nil {
		return nil, errf("bad_target", "%q: %v", to, err)
	}
	return a, nil
}

// Relay points a leg's relay at to, or stops it with "".
func (s *Service) Relay(id, legName, to string) error {
	s.mu.Lock()
	ses := s.sessions[id]
	s.mu.Unlock()
	if ses == nil {
		return errf("unknown_session", "%s", id)
	}
	var g *leg
	for _, l := range ses.legs {
		if l.name == legName {
			g = l
		}
	}
	if g == nil {
		return errf("unknown_leg", "%s has no leg %q", id, legName)
	}
	var a *net.UDPAddr
	if to != "" {
		var err error
		if a, err = resolve(to); err != nil {
			return err
		}
	}
	g.mu.Lock()
	g.relay = a
	g.mu.Unlock()
	return nil
}

// Close ends a recording and answers its record, once the files are stored.
// A session closed already answers the record it ended with.
func (s *Service) Close(id string) (Record, error) {
	s.mu.Lock()
	ses := s.sessions[id]
	rec, was := s.finished[id]
	s.mu.Unlock()
	if ses != nil {
		ses.finish(CauseStopped)
		return ses.record, nil
	}
	if was {
		return rec, nil
	}
	return Record{}, errf("unknown_session", "%s", id)
}

// read takes one leg's packets until the session ends.
func (ses *session) read(ctx context.Context, g *leg) {
	defer ses.wg.Done()
	buf := make([]byte, 2048)
	for {
		n, _, err := g.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		ses.take(ctx, g, buf[:n], time.Now())
	}
}

// take is one packet on a leg: relayed as it came, then placed on the timeline.
func (ses *session) take(ctx context.Context, g *leg, pkt []byte, at time.Time) {
	g.mu.Lock()
	if g.relay != nil {
		if _, err := g.conn.WriteToUDP(pkt, g.relay); err == nil {
			g.relayed++
		}
	}
	var p rtp.Packet
	if err := p.Unmarshal(pkt); err != nil {
		g.dropped++
		g.mu.Unlock()
		return
	}
	pcm, clock, ok := decode(p.PayloadType, p.Payload)
	if !ok {
		g.dropped++
		g.mu.Unlock()
		return
	}
	src := g.sources[p.SSRC]
	if src == nil {
		src = &source{clock: clock}
		g.sources[p.SSRC] = src
	}
	arrival := int64(at.Sub(ses.t0).Seconds() * Rate)
	pos, dup := src.place(p.SequenceNumber, p.Timestamp, arrival)
	if dup {
		g.dropped++
		g.mu.Unlock()
		return
	}
	g.track.add(pos, pcm)
	g.packets++
	first := !g.heard
	g.heard = true
	g.mu.Unlock()

	ses.mu.Lock()
	ses.last = at
	ses.mu.Unlock()
	if first {
		ses.svc.emit(ctx, Event{Type: TypeStartOfInput, Subject: ses.id, Traceparent: ses.traceparent,
			Data: map[string]any{"session_id": ses.id, "leg": g.name, "at": stamp(at)}})
	}
}

// watch ends the session at its longest, or after the idle timeout.
func (ses *session) watch() {
	limit := time.NewTimer(ses.maxDur)
	defer limit.Stop()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ses.done:
			return
		case <-limit.C:
			go ses.finish(CauseMaxtime)
			return
		case now := <-tick.C:
			if ses.idle <= 0 {
				continue
			}
			ses.mu.Lock()
			quiet := now.Sub(ses.last)
			ses.mu.Unlock()
			if quiet >= ses.idle {
				go ses.finish(CauseSilence)
				return
			}
		}
	}
}

// finish ends the session once: the legs closed, the tracks and the mix
// written and stored, RECORD-COMPLETE emitted, the ports given back.
func (ses *session) finish(cause string) {
	ses.once.Do(func() {
		close(ses.done)
		for _, g := range ses.legs {
			_ = g.conn.Close()
		}
		ses.wg.Wait()
		ses.record = ses.store(cause)
		s := ses.svc
		s.mu.Lock()
		delete(s.sessions, ses.id)
		for _, g := range ses.legs {
			delete(s.ports, g.port)
		}
		s.finished[ses.id] = ses.record
		s.order = append(s.order, ses.id)
		if len(s.order) > 1024 {
			delete(s.finished, s.order[0])
			s.order = s.order[1:]
		}
		s.mu.Unlock()
		data, _ := asMap(ses.record)
		s.emit(context.Background(), Event{Type: TypeRecordComplete, Subject: ses.id, Traceparent: ses.traceparent, Data: data})
		log.Printf("recorder: %s %s, %d ms", ses.id, ses.record.CompletionCause, ses.record.DurationMS)
		close(ses.ended)
	})
	<-ses.ended
}

func (ses *session) store(cause string) Record {
	rec := Record{SessionID: ses.id, Name: ses.name, Space: ses.space, CompletionCause: cause, StartedAt: stamp(ses.t0)}
	n := 0
	heard := false
	pcms := make([][]int16, len(ses.legs))
	for i, g := range ses.legs {
		g.mu.Lock()
		pcms[i] = g.track.pcm
		rec.Tracks = append(rec.Tracks, Track{Leg: g.name, Packets: g.packets, Dropped: g.dropped, Relayed: g.relayed})
		heard = heard || g.heard
		g.mu.Unlock()
		if len(pcms[i]) > n {
			n = len(pcms[i])
		}
	}
	rec.DurationMS = int64(n) * 1000 / Rate
	if !heard {
		rec.CompletionCause = CauseNoInput
		return rec
	}
	if ses.svc.cfg.Store == nil {
		rec.CompletionCause, rec.Error = CauseURIFail, "no store configured"
		return rec
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	put := func(suffix string, pcm []int16) (*File, error) {
		f, err := ses.svc.cfg.Store.Put(ctx, ses.space, ses.name+"."+suffix+".wav", mediaTypeAudio, wav(pcm))
		if err != nil {
			return nil, err
		}
		return &f, nil
	}
	var errs []error
	for i := range ses.legs {
		f, err := put(ses.legs[i].name, padded(pcms[i], n))
		errs = append(errs, err)
		rec.Tracks[i].File = f
	}
	f, err := put("mix", mix(pcms, n))
	errs = append(errs, err)
	rec.Mix = f
	if err := errors.Join(errs...); err != nil {
		rec.CompletionCause, rec.Error = CauseURIFail, err.Error()
	}
	return rec
}

func (s *Service) emit(ctx context.Context, ev Event) {
	if s.cfg.Sink != nil {
		s.cfg.Sink.Emit(ctx, ev)
	}
}

// asMap is v as the JSON object it marshals to.
func asMap(v any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	return m, json.Unmarshal(raw, &m)
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
