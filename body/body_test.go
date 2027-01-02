package body

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/go-redis/redis/v8"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jurasikasan/units/shared/events"
)

// The body is tested at its walls: hearing, sight and speaking are fakes
// built with the MCP SDK (httptest), answering only the tools CONTRACT.md
// names; the streams are a real Redis (BODY_TEST_REDIS_ADDR), which check.sh
// starts. speaking's fake reports speak-complete on speech_events as
// speaking does.

// testDBs are the databases of that Redis, each lent to one test at a time and
// emptied for it: the streams' names are the contract's, so tests that run
// together are kept apart by the database, not by the name.
var testDBs = func() chan int {
	dbs := make(chan int, 16) // as many as a Redis has unless told otherwise
	for i := range cap(dbs) {
		dbs <- i
	}
	return dbs
}()

var sayNoRedis = sync.OnceFunc(func() {
	fmt.Println("BODY_TEST_REDIS_ADDR not set: most of body's tests SKIP; bash check.sh starts a Redis and runs them all")
})

func testRedis(t *testing.T) *redis.Client {
	t.Helper()
	addr := os.Getenv("BODY_TEST_REDIS_ADDR")
	if addr == "" {
		sayNoRedis()
		t.Skip("BODY_TEST_REDIS_ADDR not set: no Redis for the stream tests")
	}
	db := <-testDBs
	t.Cleanup(func() { testDBs <- db })
	rdb := redis.NewClient(&redis.Options{Addr: addr, DB: db})
	t.Cleanup(func() { _ = rdb.Close() })
	if err := rdb.FlushDB(context.Background()).Err(); err != nil {
		t.Fatal(err)
	}
	return rdb
}

// fakeSense is hearing or sight: open hands out a session and its address,
// close is recorded. With idleAfter, a session idles out as the sense's
// does — its session-closed on the stream — unless it was opened with
// idle_timeout_ms 0.
type fakeSense struct {
	kind      string // hearing | sight
	rdb       *redis.Client
	idleAfter time.Duration
	mu        sync.Mutex
	n         int
	opens     []map[string]any
	closes    []string
	sinks     []*sink          // each session's input: hearing one port, sight a pair
	ready     *httptest.Server // the ready input: hearing_in, sight_in
	readies   []string         // what was posted there: path, body
	// refuse, when set, is open's own refusal of its arguments (hearing's
	// bad_argument, unsupported_recognizer): an error, or nil to open.
	refuse func(in map[string]any) error
	gone   map[string]bool // sessions it knows no more (restart)
	down   bool            // it answers nobody
	checks int             // empty packs refused: the body asking after its session
}

// sink is a session's input, as a sense has one: UDP ports that keep what
// arrives.
type sink struct {
	conns []*net.UDPConn
	got   chan []byte // packet, prefixed by the port's index
}

func newSink(t *testing.T, n int) *sink {
	conns, err := takeAny(n)
	if err != nil {
		t.Fatal(err)
	}
	s := &sink{conns: conns, got: make(chan []byte, 64)}
	for i, c := range conns {
		go func(i int, c *net.UDPConn) {
			buf := make([]byte, 2048)
			for {
				n, _, err := c.ReadFromUDP(buf)
				if err != nil {
					return
				}
				s.got <- append([]byte{byte(i)}, buf[:n]...)
			}
		}(i, c)
	}
	t.Cleanup(func() {
		for _, c := range conns {
			_ = c.Close()
		}
	})
	return s
}

func (s *sink) addr() string { return s.conns[0].LocalAddr().String() }

// next is the next packet that arrived (its port's index first), or nil.
func (s *sink) next(wait time.Duration) []byte {
	select {
	case p := <-s.got:
		return p
	case <-time.After(wait):
		return nil
	}
}

func (f *fakeSense) server() *httptest.Server {
	f.ready = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		if f.down {
			f.mu.Unlock()
			panic(http.ErrAbortHandler)
		}
		if f.gone[strings.TrimPrefix(r.URL.Path, "/in/")] {
			f.mu.Unlock()
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error": "unknown_session: no such session"}`)
			return
		}
		if string(raw) == "[]" {
			f.checks++
			f.mu.Unlock()
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error": "bad_input: an empty pack"}`)
			return
		}
		f.readies = append(f.readies, r.URL.Path+" "+r.Header.Get("Content-Type")+" "+string(raw))
		f.mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"accepted": 1}`)
	}))
	srv := mcp.NewServer(&mcp.Implementation{Name: f.kind, Version: "0"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "open"}, func(_ context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, map[string]any, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.down {
			return nil, nil, errors.New("down")
		}
		if f.refuse != nil {
			if err := f.refuse(in); err != nil {
				return nil, nil, err
			}
		}
		f.n++
		f.opens = append(f.opens, in)
		idle := func(id, source, typ, stream string) {
			if v, set := in["idle_timeout_ms"]; f.idleAfter > 0 && (!set || v != float64(0)) {
				time.AfterFunc(f.idleAfter, func() {
					fields, _ := events.Fields(source, events.Event{Type: typ, Subject: id,
						Data: map[string]any{"session_id": id, "reason": "idle"}})
					_ = f.rdb.XAdd(context.Background(), &redis.XAddArgs{Stream: stream, Values: fields}).Err()
				})
			}
		}
		if f.kind == "hearing" {
			id := fmt.Sprintf("hs-%d", f.n)
			idle(id, "/senses/hearing", "speechrecog.session-closed", HearingStream)
			snk := newSinkQuiet(1)
			f.sinks = append(f.sinks, snk)
			return nil, map[string]any{"session_id": id, "audio_in": snk.addr(), "hearing_in": f.ready.URL + "/in/" + id}, nil
		}
		id := fmt.Sprintf("sg-%d", f.n)
		idle(id, "/senses/sight", "sightrecog.session-closed", SightStream)
		snk := newSinkQuiet(2)
		f.sinks = append(f.sinks, snk)
		return nil, map[string]any{"session_id": id, "video_in": snk.addr(), "sight_in": f.ready.URL + "/in/" + id}, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "close"}, func(_ context.Context, _ *mcp.CallToolRequest, in struct {
		SessionID string `json:"session_id"`
	}) (*mcp.CallToolResult, map[string]any, error) {
		f.mu.Lock()
		f.closes = append(f.closes, in.SessionID)
		f.mu.Unlock()
		return nil, map[string]any{"ok": true}, nil
	})
	return serve(srv)
}

// restart is the sense going down and coming back: it keeps no session and
// tells nobody. fall is only the first half.
func (f *fakeSense) fall() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = true
}

func (f *fakeSense) restart() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down, f.gone = false, map[string]bool{}
	for i := 1; i <= f.n; i++ {
		f.gone[fmt.Sprintf("hs-%d", i)], f.gone[fmt.Sprintf("sg-%d", i)] = true, true
	}
}

func (f *fakeSense) checked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.checks
}

// newSinkQuiet is a sink made inside a fake's handler, where there is no
// test to fail; its sockets close with the process.
func newSinkQuiet(n int) *sink {
	conns, err := takeAny(n)
	if err != nil {
		panic(err)
	}
	s := &sink{conns: conns, got: make(chan []byte, 256)}
	for i, c := range conns {
		go func(i int, c *net.UDPConn) {
			buf := make([]byte, 2048)
			for {
				n, _, err := c.ReadFromUDP(buf)
				if err != nil {
					return
				}
				select {
				case s.got <- append([]byte{byte(i)}, buf[:n]...):
				default:
				}
			}
		}(i, c)
	}
	return s
}

func (f *fakeSense) sinkOf(i int) *sink {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sinks[i]
}

func (f *fakeSense) posted() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.readies...)
}

func (f *fakeSense) closed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.closes...)
}

func (f *fakeSense) openCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.opens)
}

// fakeSpeaking opens sessions aimed at a target and reports each speak as
// spoken whole on speech_events, as speaking does; text with no letter or
// digit it refuses, nothing_to_say, as speaking does.
type fakeSpeaking struct {
	rdb      *redis.Client
	mu       sync.Mutex
	n        int
	sessions map[string]string // session → to
	opens    []map[string]any
	speaks   []map[string]any
	closes   []string
	// speakFor is how long a phrase plays before its speak-complete (50 ms
	// unset); barge_in_occurred cuts it, as speaking does (its §2.4).
	speakFor time.Duration
	playing  map[string]string // session → the request playing now
	// wordAfter is how long a phrase plays before a word of it is out: cut
	// sooner, its spoken is empty.
	wordAfter time.Duration
	since     map[string]time.Time // session → when what plays began
	barges    []string             // the sessions barge_in_occurred was called on
	stops     []string             // the sessions stop was called on
	growing   map[string]string    // a request opened with more → its text so far (speaking's §2.2)
	appends   []map[string]any
	fails     bool // no phrase is synthesised to its end; saidOf is what went out of it
	saidOf    string
	asked     int  // appends to no request: the body asking after its session
	down      bool // it answers nobody
}

func (f *fakeSpeaking) server() *httptest.Server {
	f.sessions = map[string]string{}
	f.playing = map[string]string{}
	f.growing = map[string]string{}
	f.since = map[string]time.Time{}
	pub := events.Redis{Client: f.rdb, Stream: SpeechStream, Source: "/abilities/speaking"}
	srv := mcp.NewServer(&mcp.Implementation{Name: "speech", Version: "0"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "open"}, func(_ context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, map[string]any, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.n++
		id := fmt.Sprintf("spk-%d", f.n)
		f.sessions[id], _ = in["to"].(string)
		f.opens = append(f.opens, in)
		return nil, map[string]any{"session_id": id}, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "speak"}, func(ctx context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, map[string]any, error) {
		f.mu.Lock()
		id, _ := in["session_id"].(string)
		_, ok := f.sessions[id]
		f.speaks = append(f.speaks, in)
		rid := fmt.Sprintf("utt-%d", len(f.speaks))
		f.mu.Unlock()
		if text, _ := in["text"].(string); !strings.ContainsFunc(text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
			return nil, nil, errors.New("nothing_to_say: nothing to say aloud") // speaking's §2.2
		}
		if !ok {
			return nil, nil, fmt.Errorf("unknown_session: %s", id)
		}
		f.mu.Lock()
		f.playing[id], f.since[id] = rid, time.Now()
		f.mu.Unlock()
		if more, _ := in["more"].(bool); more {
			f.mu.Lock()
			f.growing[rid], _ = in["text"].(string)
			f.mu.Unlock()
			return nil, map[string]any{"request_id": rid}, nil
		}
		text, _ := in["text"].(string)
		f.complete(pub, id, rid, text)
		return nil, map[string]any{"request_id": rid}, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "append"}, func(_ context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, map[string]any, error) {
		f.mu.Lock()
		id, _ := in["session_id"].(string)
		rid, _ := in["request_id"].(string)
		if rid == "" {
			f.asked++
		} else {
			f.appends = append(f.appends, in)
		}
		if _, there := f.sessions[id]; !there {
			f.mu.Unlock()
			return nil, nil, fmt.Errorf("unknown_session: %s", id)
		}
		text, open := f.growing[rid]
		if !open || f.playing[id] != rid {
			f.mu.Unlock()
			return nil, nil, fmt.Errorf("not_open: %s is not open for more text", rid)
		}
		piece, _ := in["text"].(string)
		text += piece
		f.growing[rid] = text
		more, _ := in["more"].(bool)
		if !more {
			delete(f.growing, rid)
		}
		f.mu.Unlock()
		if !more {
			f.complete(pub, id, rid, text)
		}
		return nil, map[string]any{"ok": true}, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "barge_in_occurred"}, func(_ context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, map[string]any, error) {
		f.mu.Lock()
		id, _ := in["session_id"].(string)
		f.barges = append(f.barges, id)
		rid, playing := f.playing[id]
		spoken := "hello,"
		if time.Since(f.since[id]) < f.wordAfter {
			spoken = ""
		}
		delete(f.playing, id)
		f.mu.Unlock()
		if playing { // cut where it was: its first word said
			_ = pub.Publish(context.Background(), events.Event{Type: "speechsynth.speak-complete", Subject: id,
				Data: map[string]any{"session_id": id, "request_id": rid, "completion_cause": "barge-in", "spoken": spoken}})
		}
		return nil, map[string]any{"ok": true}, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "stop"}, func(_ context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, map[string]any, error) {
		f.mu.Lock()
		id, _ := in["session_id"].(string)
		f.stops = append(f.stops, id)
		rid, playing := f.playing[id]
		delete(f.playing, id)
		f.mu.Unlock()
		if playing { // stopped where it was, its speak-complete before the answer (speaking's §2.4)
			_ = pub.Publish(context.Background(), events.Event{Type: "speechsynth.speak-complete", Subject: id,
				Data: map[string]any{"session_id": id, "request_id": rid, "completion_cause": "cancelled", "spoken": "hello,"}})
		}
		return nil, map[string]any{"ok": true}, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "close"}, func(_ context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, map[string]any, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		id, _ := in["session_id"].(string)
		delete(f.sessions, id)
		f.closes = append(f.closes, id)
		return nil, map[string]any{"ok": true}, nil
	})
	up := serve(srv)
	inner := up.Config.Handler
	up.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		down := f.down
		f.mu.Unlock()
		if down {
			panic(http.ErrAbortHandler)
		}
		inner.ServeHTTP(w, r)
	})
	return up
}

// complete plays a request's text for speakFor, then reports it spoken
// whole, unless it was cut meanwhile.
func (f *fakeSpeaking) complete(pub events.Redis, id, rid, text string) {
	f.mu.Lock()
	wait := f.speakFor
	f.mu.Unlock()
	if wait == 0 {
		wait = 50 * time.Millisecond
	}
	go func() {
		time.Sleep(wait)
		f.mu.Lock()
		still := f.playing[id] == rid
		if still { // cut, it is over: what plays now is another's
			delete(f.playing, id)
		}
		cause := "normal"
		if f.fails {
			cause, text = "error", f.saidOf
		}
		f.mu.Unlock()
		if still {
			_ = pub.Publish(context.Background(), events.Event{Type: "speechsynth.speak-complete", Subject: id,
				Data: map[string]any{"session_id": id, "request_id": rid, "completion_cause": cause, "spoken": text}})
		}
	}()
}

func (f *fakeSpeaking) appended() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.appends...)
}

// forget is a session closed by speaking on its own (idle), unannounced.
func (f *fakeSpeaking) forget(id string) {
	f.mu.Lock()
	delete(f.sessions, id)
	f.mu.Unlock()
}

// die is speaking killed: no session, nothing playing, nothing reported; back
// at once, or down.
func (f *fakeSpeaking) die(down bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = down
	f.sessions, f.playing, f.growing = map[string]string{}, map[string]string{}, map[string]string{}
}

func (f *fakeSpeaking) stopped() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.stops...)
}

func (f *fakeSpeaking) bargedIn() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.barges...)
}

func (f *fakeSpeaking) snapshot() (opens, speaks []map[string]any, closes []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.opens...), append([]map[string]any(nil), f.speaks...), append([]string(nil), f.closes...)
}

func serve(srv *mcp.Server) *httptest.Server {
	return httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
}

type running struct {
	body *Body
	host *Host
	srv  *httptest.Server
	stop func()
	done chan struct{}
}

// startHost runs a host of its own (its own group, as a process of its own
// would have) with the units' URLs of cfg; no body yet.
func startHost(t *testing.T, rdb *redis.Client, group string, hc HostConfig) *running {
	t.Helper()
	hc.Group = group
	hc.Retry, hc.SpeakTimeout, hc.ThingCheck = 50*time.Millisecond, 5*time.Second, 200*time.Millisecond
	if hc.SenseCheck == 0 {
		hc.SenseCheck = 100 * time.Millisecond
	}
	hc.URL = "http://body.test"
	h := NewHost(hc, rdb, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{host: h, done: make(chan struct{})}
	go func() { _ = h.Run(ctx); close(r.done) }()
	<-h.Ready()
	r.stop = func() {
		cancel()
		<-r.done
		if r.srv != nil {
			r.srv.Close()
		}
	}
	t.Cleanup(func() {
		select {
		case <-r.done:
		default:
			r.stop()
		}
	})
	return r
}

// startBody runs a host with one body made of cfg, as the env makes one:
// served at /mcp and GET /body too.
func startBody(t *testing.T, rdb *redis.Client, cfg Config) *running {
	t.Helper()
	r := startHost(t, rdb, GroupFor(cfg.Name), HostConfig{HearingURL: cfg.HearingURL, SightURL: cfg.SightURL, SpeakingURL: cfg.SpeakingURL,
		ProprioceptionURL: cfg.ProprioceptionURL, SpaceURL: cfg.SpaceURL, Hands: cfg.Hands})
	r.host.Default = cfg.Name
	spec := Spec{Appearance: cfg.Appearance, Voice: cfg.Voice, Language: cfg.Language}
	if cfg.HearingURL != "" {
		spec.Senses = append(spec.Senses, "hearing")
	}
	if cfg.SightURL != "" {
		spec.Senses = append(spec.Senses, "sight")
	}
	if cfg.ProprioceptionURL != "" {
		spec.Senses = append(spec.Senses, "proprioception")
	}
	if _, _, err := r.host.Put(cfg.Name, spec); err != nil {
		t.Fatal(err)
	}
	r.body = r.host.Body(cfg.Name)
	r.srv = httptest.NewServer(r.host.Handler())
	return r
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting: %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func getSelf(t *testing.T, base string) Self {
	t.Helper()
	resp, err := http.Get(base + "/body")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var s Self
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// entries is the stream but for the body's own life (made, let go, a sense
// attached or detached), which every test would otherwise wade through;
// lifeOf is that life alone.
func entries(t *testing.T, rdb *redis.Client, stream string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, e := range allEntries(t, rdb, stream) {
		if !life[fmt.Sprint(e["ce_type"])] {
			out = append(out, e)
		}
	}
	return out
}

var life = map[string]bool{bodyMade: true, bodyLetGo: true, senseAttached: true, senseDetached: true}

func lifeOf(t *testing.T, rdb *redis.Client, stream string) []string {
	t.Helper()
	var out []string
	for _, e := range allEntries(t, rdb, stream) {
		if typ := fmt.Sprint(e["ce_type"]); life[typ] {
			out = append(out, typ)
		}
	}
	return out
}

func allEntries(t *testing.T, rdb *redis.Client, stream string) []map[string]any {
	t.Helper()
	msgs, err := rdb.XRange(context.Background(), stream, "-", "+").Result()
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, m := range msgs {
		out = append(out, m.Values)
	}
	return out
}

func publish(t *testing.T, rdb *redis.Client, stream, source, typ, subject string, data map[string]any) map[string]any {
	t.Helper()
	f, err := events.Fields(source, events.Event{Type: typ, Subject: subject, Data: data,
		Traceparent: "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"})
	if err != nil {
		t.Fatal(err)
	}
	if err := rdb.XAdd(context.Background(), &redis.XAddArgs{Stream: stream, Values: f}).Err(); err != nil {
		t.Fatal(err)
	}
	return f
}

func client(t *testing.T, base string) *mcp.ClientSession {
	t.Helper()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "head", Version: "0"}, nil).Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: base + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) map[string]any {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("%s: tool error: %s", name, text(res))
	}
	out, _ := res.StructuredContent.(map[string]any)
	return out
}

// senseOn reports whether the body's organ of kind has its sense attached.
func senseOn(b *Body, kind string) bool {
	s := b.Self()
	switch kind {
	case "ear":
		return len(s.Ears) == 1 && s.Ears[0].Sense
	case "eye":
		return len(s.Eyes) == 1 && s.Eyes[0].Sense
	}
	return false
}

// rtp is an RTP packet: version 2, payload type 96, the given SSRC,
// sequence and timestamp, and a payload.
func rtp(ssrc uint32, seq uint16, ts uint32, payload string) []byte {
	p := make([]byte, 12, 12+len(payload))
	p[0], p[1] = 0x80, 96
	binary.BigEndian.PutUint16(p[2:4], seq)
	binary.BigEndian.PutUint32(p[4:8], ts)
	binary.BigEndian.PutUint32(p[8:12], ssrc)
	return append(p, payload...)
}

func sendUDP(t *testing.T, to string, pkt []byte) {
	t.Helper()
	c, err := net.Dial("udp", to)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Write(pkt); err != nil {
		t.Fatal(err)
	}
}

func types(t *testing.T, rdb *redis.Client, stream string) []string {
	t.Helper()
	var out []string
	for _, e := range entries(t, rdb, stream) {
		out = append(out, fmt.Sprint(e["ce_type"]))
	}
	return out
}

// A body has its organs: their addresses, not its senses', are what it
// tells; it republishes its own sessions' events — only its own —
// unchanged but for source and subject.
func TestSelfAndItsOwnPerceptionOnly(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing, sight := &fakeSense{kind: "hearing"}, &fakeSense{kind: "sight"}
	hs, ss := hearing.server(), sight.server()
	defer hs.Close()
	defer ss.Close()
	a := startBody(t, rdb, Config{Name: "a", Appearance: Words("a tall woman in a grey coat"), HearingURL: hs.URL, SightURL: ss.URL, Language: "en"})
	eventually(t, "ears and eyes", func() bool { return senseOn(a.body, "ear") && senseOn(a.body, "eye") })

	self := getSelf(t, a.srv.URL)
	if self.ID != DerivedID("a").String() || self.Name != "a" || string(self.Appearance) != string(Words("a tall woman in a grey coat")) {
		t.Fatalf("self: %+v", self)
	}
	ear, eye := self.Ears[0], self.Eyes[0]
	if ear.AudioIn != a.body.organs.ear.addr || ear.AudioIn == hearing.sinkOf(0).addr() || !ear.Open ||
		ear.HearingIn != "http://body.test/bodies/a/ear/in" {
		t.Fatalf("ear: %+v", ear)
	}
	if eye.VideoIn != a.body.organs.eye.addr || eye.VideoIn == sight.sinkOf(0).addr() || !eye.Open ||
		eye.SightIn != "http://body.test/bodies/a/eye/in" {
		t.Fatalf("eye: %+v", eye)
	}
	if self.Mouth != nil {
		t.Fatalf("a mouth without a voice: %+v", self.Mouth)
	}
	if hearing.opens[0]["speech_language"] != "en" || sight.opens[0]["language"] != "en" {
		t.Fatalf("open's language: %v %v", hearing.opens, sight.opens)
	}

	data := map[string]any{"session_id": "hs-1", "request_id": "utt-1", "completion_cause": "success", "text": "hello",
		"started_at": "2026-11-27T10:00:00.000Z", "ended_at": "2026-11-27T10:00:00.600Z"}
	mine := publish(t, rdb, HearingStream, "/senses/hearing", "speechrecog.recognition-complete", "hs-1", data)
	publish(t, rdb, HearingStream, "/senses/hearing", "speechrecog.recognition-complete", "hs-99",
		map[string]any{"session_id": "hs-99", "text": "not for a"})
	publish(t, rdb, HearingStream, "/senses/hearing", "speechrecog.something-new", "hs-1", map[string]any{"session_id": "hs-1"})
	publish(t, rdb, SightStream, "/senses/sight", "sightrecog.recognition-complete", "sg-1",
		map[string]any{"session_id": "sg-1", "text": "a door", "started_at": "2026-11-27T10:00:00.100Z"})

	eventually(t, "three relayed", func() bool { return len(entries(t, rdb, "body_a_events")) == 3 })
	time.Sleep(100 * time.Millisecond)
	got := entries(t, rdb, "body_a_events")
	if len(got) != 3 {
		t.Fatalf("relayed %d, want 3: %v", len(got), got)
	}
	h := got[0]
	if h["ce_source"] != "/bodies/a/hearing" || h["ce_subject"] != DerivedID("a").String() {
		t.Fatalf("envelope: %v", h)
	}
	for _, k := range []string{"ce_id", "ce_type", "ce_time", "ce_traceparent", "data", "ce_specversion", "ce_datacontenttype"} {
		if h[k] != mine[k] {
			t.Fatalf("%s changed: %v → %v", k, mine[k], h[k])
		}
	}
	// A type no contract names yet is its session's all the same (UNIT-216).
	if got[1]["ce_source"] != "/bodies/a/hearing" || got[1]["ce_type"] != "speechrecog.something-new" {
		t.Fatalf("a new type: %v", got[1])
	}
	if got[2]["ce_source"] != "/bodies/a/sight" || got[2]["ce_type"] != "sightrecog.recognition-complete" {
		t.Fatalf("sight: %v", got[2])
	}
	c := a.body.Counts.Snapshot()
	if c["relayed"] != 3 || a.host.Foreign.Load() != 1 || c["unlisted"] != 1 {
		t.Fatalf("counts: %v", c)
	}

	// Stopping closes the senses' sessions.
	a.stop()
	if !equal(hearing.closed(), []string{"hs-1"}) || !equal(sight.closed(), []string{"sg-1"}) {
		t.Fatalf("closed: %v %v", hearing.closed(), sight.closed())
	}
}

// The ear and the eye relay what reaches them to their sense's session,
// unchanged — the eye RTP and RTCP each to its own port; closed, they let
// nothing through, and opening and closing are recorded on the stream.
func TestTheEarAndTheEyeRelay(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing, sight := &fakeSense{kind: "hearing"}, &fakeSense{kind: "sight"}
	hs, ss := hearing.server(), sight.server()
	defer hs.Close()
	defer ss.Close()
	a := startBody(t, rdb, Config{Name: "a", HearingURL: hs.URL, SightURL: ss.URL})
	eventually(t, "ears and eyes", func() bool { return senseOn(a.body, "ear") && senseOn(a.body, "eye") })
	ear, eye := a.body.organs.ear.addr, a.body.organs.eye.conns

	pkt := rtp(0xabcdef01, 7, 960, "sound")
	sendUDP(t, ear, pkt)
	if got := hearing.sinkOf(0).next(2 * time.Second); got == nil || got[0] != 0 || !bytes.Equal(got[1:], pkt) {
		t.Fatalf("the ear relayed %x, sent %x", got, pkt)
	}
	sendUDP(t, eye[0].LocalAddr().String(), []byte("video"))
	sendUDP(t, eye[1].LocalAddr().String(), []byte("rtcp"))
	got := map[byte]string{}
	for i := 0; i < 2; i++ {
		if p := sight.sinkOf(0).next(2 * time.Second); p != nil {
			got[p[0]] = string(p[1:])
		}
	}
	if got[0] != "video" || got[1] != "rtcp" {
		t.Fatalf("the eye relayed %v", got)
	}

	// Closed: nothing through, counted; open again: through again.
	if code, raw := do(t, http.MethodPut, a.srv.URL+"/bodies/a/ear", map[string]any{"open": false}); code != http.StatusOK ||
		!strings.Contains(string(raw), `"open":false`) {
		t.Fatalf("close the ear: %d %s", code, raw)
	}
	do(t, http.MethodPut, a.srv.URL+"/bodies/a/ear", map[string]any{"open": false}) // no change, not recorded
	sendUDP(t, ear, pkt)
	eventually(t, "dropped as closed", func() bool { return a.body.organs.ear.n.Closed.Load() == 1 })
	if p := hearing.sinkOf(0).next(200 * time.Millisecond); p != nil {
		t.Fatalf("a closed ear let through %x", p)
	}
	if getSelf(t, a.srv.URL).Ears[0].Open {
		t.Fatal("a closed ear says open")
	}
	do(t, http.MethodPut, a.srv.URL+"/bodies/a/ear", map[string]any{"open": true})
	sendUDP(t, ear, pkt)
	if p := hearing.sinkOf(0).next(2 * time.Second); p == nil {
		t.Fatal("an ear opened again hears nothing")
	}
	if got := types(t, rdb, "body_a_events"); !equal(got, []string{organClosed, organOpened}) {
		t.Fatalf("recorded: %v", got)
	}
	if code, _ := do(t, http.MethodPut, a.srv.URL+"/bodies/a/ear", map[string]any{"shut": true}); code != http.StatusBadRequest {
		t.Fatalf("a bad organ request: %d", code)
	}
	if code, _ := do(t, http.MethodPut, a.srv.URL+"/bodies/a/mouth", map[string]any{"open": false}); code != http.StatusNotFound {
		t.Fatalf("a mouth it has not: %d", code)
	}
}

// The ready buses: words already heard or seen go through the organ to the
// sense's ready input as they came; closed, they do not.
func TestTheReadyBuses(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing, sight := &fakeSense{kind: "hearing"}, &fakeSense{kind: "sight"}
	hs, ss := hearing.server(), sight.server()
	defer hs.Close()
	defer ss.Close()
	a := startBody(t, rdb, Config{Name: "a", HearingURL: hs.URL, SightURL: ss.URL})
	eventually(t, "ears and eyes", func() bool { return senseOn(a.body, "ear") && senseOn(a.body, "eye") })

	post := func(kind, body string) (int, string) {
		resp, err := http.Post(a.srv.URL+"/bodies/a/"+kind+"/in", "application/senml+json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}
	words := `[{"bn":"urn:dev:line:","n":"speech","vs":"hello there"}]`
	if code, raw := post("ear", words); code != http.StatusAccepted || !strings.Contains(raw, "accepted") {
		t.Fatalf("the ear's ready bus: %d %s", code, raw)
	}
	if got := hearing.posted(); len(got) != 1 || got[0] != "/in/hs-1 application/senml+json "+words {
		t.Fatalf("hearing_in got %v", got)
	}
	seen := `[{"n":"description","vs":"a door opens"}]`
	if code, _ := post("eye", seen); code != http.StatusAccepted {
		t.Fatalf("the eye's ready bus: %d", code)
	}
	if got := sight.posted(); len(got) != 1 || got[0] != "/in/sg-1 application/senml+json "+seen {
		t.Fatalf("sight_in got %v", got)
	}
	do(t, http.MethodPut, a.srv.URL+"/bodies/a/eye", map[string]any{"open": false})
	if code, _ := post("eye", seen); code != http.StatusConflict {
		t.Fatalf("a closed eye's ready bus: %d", code)
	}
	if len(sight.posted()) != 1 {
		t.Fatalf("a closed eye passed words on: %v", sight.posted())
	}
	if code, _ := post("mouth", seen); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
		t.Fatalf("a mouth has no ready bus: %d", code)
	}
}

// A session that closes by itself (it failed) is relayed as such, and the
// sense is opened again; the ear stays where it was and relays to the new
// session.
func TestASenseIsOpenedAgain(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing"}
	hs := hearing.server()
	defer hs.Close()
	a := startBody(t, rdb, Config{Name: "a", HearingURL: hs.URL})
	eventually(t, "an ear", func() bool { return senseOn(a.body, "ear") })
	ear := a.body.Self().Ears[0]

	publish(t, rdb, HearingStream, "/senses/hearing", "speechrecog.session-closed", "hs-1",
		map[string]any{"session_id": "hs-1", "reason": "failed"})
	eventually(t, "hearing opened again", func() bool { return hearing.openCount() == 2 && senseOn(a.body, "ear") })
	now := a.body.Self().Ears[0]
	if now.AudioIn != ear.AudioIn || now.HearingIn != ear.HearingIn || !now.Open || !now.Sense {
		t.Fatalf("the ear moved: %+v, was %+v", now, ear)
	}
	if now.Session != "hs-2" { // the session behind it is the new one (UNIT-223)
		t.Fatalf("the ear's session: %q, want hs-2", now.Session)
	}
	sendUDP(t, ear.AudioIn, rtp(1, 1, 1, "x"))
	if p := hearing.sinkOf(1).next(2 * time.Second); p == nil {
		t.Fatal("the ear does not relay to the new session")
	}
	got := entries(t, rdb, "body_a_events")
	if len(got) != 1 || got[0]["ce_type"] != "speechrecog.session-closed" {
		t.Fatalf("relayed: %v", got)
	}
	// The old session is no longer the body's.
	publish(t, rdb, HearingStream, "/senses/hearing", "speechrecog.recognition-complete", "hs-1", map[string]any{"session_id": "hs-1"})
	eventually(t, "counted foreign", func() bool { return a.host.Foreign.Load() == 1 })
	if a.body.Counts.Opened.Load() != 2 {
		t.Fatalf("opened: %d", a.body.Counts.Opened.Load())
	}
}

// UNIT-131: a body opens its ear and its eye never to idle out, so left in
// silence and darkness its senses open once and publish no session-closed —
// where the senses would close a session opened without it every idle
// timeout.
func TestAnEarAndAnEyeInSilenceStay(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing", rdb: rdb, idleAfter: 100 * time.Millisecond}
	hs := hearing.server()
	defer hs.Close()
	sight := &fakeSense{kind: "sight", rdb: rdb, idleAfter: 100 * time.Millisecond}
	ss := sight.server()
	defer ss.Close()
	a := startBody(t, rdb, Config{Name: "a", HearingURL: hs.URL, SightURL: ss.URL, Language: "en"})
	eventually(t, "an ear and an eye", func() bool { return senseOn(a.body, "ear") && senseOn(a.body, "eye") })

	time.Sleep(800 * time.Millisecond) // eight idle timeouts of silence
	for _, f := range []*fakeSense{hearing, sight} {
		if n := f.openCount(); n != 1 {
			t.Fatalf("%s opened %d times, want once", f.kind, n)
		}
	}
	hearing.mu.Lock()
	args := hearing.opens[0]
	hearing.mu.Unlock()
	if args["idle_timeout_ms"] != float64(0) || args["speech_language"] != "en" {
		t.Fatalf("hearing open's arguments: %v", args)
	}
	sight.mu.Lock()
	args = sight.opens[0]
	sight.mu.Unlock()
	if args["idle_timeout_ms"] != float64(0) || args["language"] != "en" {
		t.Fatalf("sight open's arguments: %v", args)
	}
	for _, e := range entries(t, rdb, "body_a_events") {
		if strings.HasSuffix(fmt.Sprint(e["ce_type"]), ".session-closed") {
			t.Fatalf("published a session-closed: %v", e)
		}
	}
}

// A sense that is down at the start is asked again until it opens; the
// ear is there all along, with no sense behind it, and drops what comes.
func TestASenseDownAtStartIsAskedAgain(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing"}
	inner := hearing.server()
	defer inner.Close()
	var up sync.Mutex
	down := true
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up.Lock()
		d := down
		up.Unlock()
		if d {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		req, _ := http.NewRequest(r.Method, inner.URL+r.URL.Path, r.Body)
		req.Header = r.Header.Clone()
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		for k, v := range resp.Header {
			w.Header()[k] = v
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer proxy.Close()
	a := startBody(t, rdb, Config{Name: "a", HearingURL: proxy.URL})
	eventually(t, "open refused", func() bool { return a.body.Counts.OpenErrs.Load() >= 2 })
	self := getSelf(t, a.srv.URL)
	if len(self.Ears) != 1 || self.Ears[0].Sense {
		t.Fatalf("while hearing is down: %+v", self.Ears)
	}
	sendUDP(t, self.Ears[0].AudioIn, rtp(1, 1, 1, "x"))
	eventually(t, "dropped, no sense", func() bool { return a.body.organs.ear.n.NoSense.Load() == 1 })
	up.Lock()
	down = false
	up.Unlock()
	eventually(t, "an ear with a sense", func() bool { return senseOn(a.body, "ear") })
}

// The mouth: speak_aloud goes through one speaking session aimed at the
// mouth, and the mouth sends it to every target paired with it, under its
// own SSRC, going on across speaking's sessions. Pairing is recorded.
func TestTheMouthSpeaksToItsTargets(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	speaking := &fakeSpeaking{rdb: rdb}
	sp := speaking.server()
	defer sp.Close()
	a := startBody(t, rdb, Config{Name: "a", SpeakingURL: sp.URL + "/", Voice: "piper_lessac"})
	cs := client(t, a.srv.URL)
	mouth := a.body.organs.mouth.addr

	// Paired with nobody: nothing said, nothing opened, not an error.
	if out := call(t, cs, "speak_aloud", map[string]any{"text": "hello?"}); out["spoken"] != "" || out["listeners"] != float64(0) {
		t.Fatalf("to nobody: %v", out)
	}
	if opens, _, _ := speaking.snapshot(); len(opens) != 0 {
		t.Fatalf("speaking opened for nobody: %v", opens)
	}

	one, two := newSink(t, 1), newSink(t, 1)
	if code, raw := do(t, http.MethodPut, a.srv.URL+"/bodies/a/mouth/targets/b", map[string]any{"to": one.addr()}); code != http.StatusCreated {
		t.Fatalf("pair: %d %s", code, raw)
	}
	if code, _ := do(t, http.MethodPut, a.srv.URL+"/bodies/a/mouth/targets/b", map[string]any{"to": one.addr()}); code != http.StatusOK {
		t.Fatalf("pair again: %d", code)
	}
	do(t, http.MethodPut, a.srv.URL+"/bodies/a/mouth/targets/line", map[string]any{"to": two.addr()})
	if code, _ := do(t, http.MethodPut, a.srv.URL+"/bodies/a/mouth/targets/x", map[string]any{"to": "nowhere"}); code != http.StatusBadRequest {
		t.Fatalf("a target that is no host:port: %d", code)
	}
	if m := getSelf(t, a.srv.URL).Mouth; m == nil || !m.Open || m.Targets["b"] != one.addr() || m.Targets["line"] != two.addr() {
		t.Fatalf("self's mouth: %+v", m)
	}

	out := call(t, cs, "speak_aloud", map[string]any{"text": "hello, who is there?"})
	if out["spoken"] != "hello, who is there?" || out["completion_cause"] != "normal" || out["listeners"] != float64(2) {
		t.Fatalf("speak_aloud: %v", out)
	}
	opens, speaks, _ := speaking.snapshot()
	if len(opens) != 1 || opens[0]["to"] != mouth || opens[0]["voice_name"] != "piper_lessac" {
		t.Fatalf("speaking open: %v", opens)
	}
	if len(speaks) != 1 || speaks[0]["session_id"] != "spk-1" {
		t.Fatalf("speaking speak: %v", speaks)
	}

	// What speaking sends into the mouth reaches both targets under the
	// mouth's SSRC; a new speaking stream goes on where the last one ended.
	sendUDP(t, mouth, rtp(0x11111111, 500, 10000, "a"))
	sendUDP(t, mouth, rtp(0x11111111, 501, 10960, "b"))
	time.Sleep(30 * time.Millisecond)
	sendUDP(t, mouth, rtp(0x22222222, 9, 77, "c"))
	voice := voiceSSRC(DerivedID("a").String())
	for _, s := range []*sink{one, two} {
		var seqs []uint16
		for i := 0; i < 3; i++ {
			p := s.next(2 * time.Second)
			if p == nil {
				t.Fatalf("a target got %d of 3", i)
			}
			p = p[1:]
			if binary.BigEndian.Uint32(p[8:12]) != voice {
				t.Fatalf("not under the mouth's SSRC: %x", p)
			}
			seqs = append(seqs, binary.BigEndian.Uint16(p[2:4]))
		}
		if seqs[0] != 500 || seqs[1] != 501 || seqs[2] != 502 {
			t.Fatalf("sequence: %v", seqs)
		}
	}
	acts := entries(t, rdb, "body_a_events")
	var act map[string]any
	_ = json.Unmarshal([]byte(acts[len(acts)-1]["data"].(string)), &act)
	if act["tool"] != "speak_aloud" || act["result"].(map[string]any)["listeners"] != float64(2) {
		t.Fatalf("act: %v", act)
	}

	// The same session for the next phrase; speaking forgot it: a new one.
	call(t, cs, "speak_aloud", map[string]any{"text": "anyone?"})
	if opens, _, _ := speaking.snapshot(); len(opens) != 1 {
		t.Fatalf("opened again: %v", opens)
	}
	speaking.forget("spk-1")
	if out := call(t, cs, "speak_aloud", map[string]any{"text": "one more time"}); out["spoken"] != "one more time" {
		t.Fatalf("after speaking forgot: %v", out)
	}
	if opens, _, _ := speaking.snapshot(); len(opens) != 2 || opens[1]["to"] != mouth {
		t.Fatalf("not reopened at the mouth: %v", opens)
	}

	// Unpaired: gone from the mouth, recorded; again: 404.
	if code, _ := do(t, http.MethodDelete, a.srv.URL+"/bodies/a/mouth/targets/line", nil); code != http.StatusNoContent {
		t.Fatalf("unpair: %d", code)
	}
	if code, _ := do(t, http.MethodDelete, a.srv.URL+"/bodies/a/mouth/targets/line", nil); code != http.StatusNotFound {
		t.Fatalf("unpair again: %d", code)
	}
	var organ []string
	for _, typ := range types(t, rdb, "body_a_events") {
		if strings.HasPrefix(typ, "body.organ-") {
			organ = append(organ, typ)
		}
	}
	if !equal(organ, []string{organPaired, organPaired, organUnpaired}) {
		t.Fatalf("recorded: %v", organ)
	}

	// Stopping closes its speaking session.
	a.stop()
	if _, _, closes := speaking.snapshot(); len(closes) == 0 || closes[len(closes)-1] != "spk-2" {
		t.Fatalf("closed on the way out: %v", closes)
	}
}

// The mouth's stream goes on across speaking's sessions: the timestamp
// moves by the wall time between them, the sequence by one.
func TestTheVoiceGoesOn(t *testing.T) {
	t.Parallel()
	v := voiceState{ssrc: 42}
	at := time.Unix(1000, 0)
	p := rtp(1, 65535, 4294967000, "")
	v.rewrite(p, at)
	if binary.BigEndian.Uint16(p[2:4]) != 65535 || binary.BigEndian.Uint32(p[8:12]) != 42 {
		t.Fatalf("first: %x", p)
	}
	q := rtp(2, 100, 5, "")
	v.rewrite(q, at.Add(500*time.Millisecond))
	if seq := binary.BigEndian.Uint16(q[2:4]); seq != 0 {
		t.Fatalf("sequence did not wrap on: %d", seq)
	}
	base := uint32(4294967000)
	if ts := binary.BigEndian.Uint32(q[4:8]); ts != base+24000 {
		t.Fatalf("timestamp: %d, want %d (wrapped)", ts, base+24000)
	}
	r := rtp(2, 101, 965, "")
	v.rewrite(r, at.Add(520*time.Millisecond))
	if binary.BigEndian.Uint16(r[2:4]) != 1 || binary.BigEndian.Uint32(r[4:8]) != base+24000+960 {
		t.Fatalf("within a stream: %x", r)
	}
}

// The head discovers the tools; skip_turn does nothing and says so at once;
// the body describes itself as a resource. Without a mouth, no speak_aloud.
func TestToolsSkipTurnAndSelfResource(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	a := startBody(t, rdb, Config{Name: "a", Appearance: Words("a cat"), SpeakingURL: "http://127.0.0.1:1/", Voice: "piper_lessac"})
	quiet := startBody(t, rdb, Config{Name: "q"})

	names := func(cs *mcp.ClientSession) []string {
		res, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, tool := range res.Tools {
			out = append(out, tool.Name)
		}
		return out
	}
	cs := client(t, a.srv.URL)
	if got := names(cs); !equal(got, []string{"fall_asleep", "set_state", "skip_turn", "speak_aloud"}) {
		t.Fatalf("tools: %v", got)
	}
	if got := names(client(t, quiet.srv.URL)); !equal(got, []string{"fall_asleep", "set_state", "skip_turn"}) {
		t.Fatalf("a body without a mouth: %v", got)
	}

	if out := call(t, cs, "skip_turn", nil); out["skipped"] != true {
		t.Fatalf("skip_turn: %v", out)
	}
	acts := entries(t, rdb, "body_a_events") // its start, then its completion (UNIT-230)
	if len(acts) != 2 || acts[0]["ce_type"] != actStart || acts[1]["ce_type"] != actComplete ||
		!strings.Contains(acts[1]["data"].(string), `"tool":"skip_turn"`) {
		t.Fatalf("act: %v", acts)
	}

	res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: SelfURI})
	if err != nil {
		t.Fatal(err)
	}
	var self Self
	if err := json.Unmarshal([]byte(res.Contents[0].Text), &self); err != nil || string(self.Appearance) != string(Words("a cat")) || self.Name != "a" {
		t.Fatalf("body://self: %v %v", res.Contents[0].Text, err)
	}

	// Speaking that cannot be reached is an error the head sees, and recorded.
	if _, err := a.body.Pair(context.Background(), "l", newSink(t, 1).addr(), "", ""); err != nil {
		t.Fatal(err)
	}
	res2, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "speak_aloud", Arguments: map[string]any{"text": "hi"}})
	if err != nil || !res2.IsError {
		t.Fatalf("unreachable speaking: %v %v", res2, err)
	}
	if a.body.Counts.ActErrs.Load() != 1 {
		t.Fatalf("act errors: %v", a.body.Counts.Snapshot())
	}
	var failed bool
	for _, e := range entries(t, rdb, "body_a_events") {
		if e["ce_type"] == actComplete && strings.Contains(e["data"].(string), `"is_error":true`) {
			failed = true
		}
	}
	if !failed {
		t.Fatal("a failed act not recorded")
	}
}

// UNIT-164: words that make no sound are not said. Speaking refuses text with
// no letter or digit; the body passes its error on as the act's own — the head
// sees is_error, nothing to say aloud, and no listeners reached — and records
// the act failed. A phrase with words is said to the listeners there.
func TestSpeakAloud_NothingToSayAloud(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	speaking := &fakeSpeaking{rdb: rdb}
	sp := speaking.server()
	defer sp.Close()
	a := startBody(t, rdb, Config{Name: "a", SpeakingURL: sp.URL + "/", Voice: "piper_lessac"})
	cs := client(t, a.srv.URL)
	if _, err := a.body.Pair(context.Background(), "b", newSink(t, 1).addr(), "", ""); err != nil {
		t.Fatal(err)
	}

	for _, text := range []string{"?", "...", ""} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "speak_aloud", Arguments: map[string]any{"text": text}})
		if err != nil || !res.IsError {
			t.Fatalf("%q: not refused: %v %v", text, res, err)
		}
		if got := res.Content[0].(*mcp.TextContent).Text; got != "nothing_to_say: nothing to say aloud" {
			t.Fatalf("%q: error %q", text, got)
		}
		if res.StructuredContent != nil {
			t.Fatalf("%q: listeners reported: %v", text, res.StructuredContent)
		}
		acts := entries(t, rdb, "body_a_events")
		var act map[string]any
		_ = json.Unmarshal([]byte(acts[len(acts)-1]["data"].(string)), &act)
		if act["tool"] != "speak_aloud" || act["is_error"] != true || act["result"] != nil {
			t.Fatalf("%q: act: %v", text, act)
		}
	}
	if out := call(t, cs, "speak_aloud", map[string]any{"text": "who is there?"}); out["spoken"] != "who is there?" || out["listeners"] != float64(1) {
		t.Fatalf("a phrase with words: %v", out)
	}
}

// UNIT-144: look_around asks the perceiving organs named (all, when none
// named) and answers at once with them; it is an act like any, on the
// stream. A body with no ear and no eye has no look_around.
func TestLookAround(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing, sight := &fakeSense{kind: "hearing"}, &fakeSense{kind: "sight"}
	hs, vs := hearing.server(), sight.server()
	defer hs.Close()
	defer vs.Close()
	a := startBody(t, rdb, Config{Name: "a", HearingURL: hs.URL, SightURL: vs.URL})
	cs := client(t, a.srv.URL)

	for _, c := range []struct {
		organs []any
		asked  []string
	}{{nil, []string{"ear", "eye"}}, {[]any{"eye"}, []string{"eye"}}, {[]any{"eye", "ear", "ear"}, []string{"ear", "eye"}}} {
		args := map[string]any{}
		if c.organs != nil {
			args["organs"] = c.organs
		}
		out := call(t, cs, "look_around", args)
		if fmt.Sprint(out["asked"]) != fmt.Sprint(c.asked) {
			t.Fatalf("look_around(%v): %v, want %v", c.organs, out, c.asked)
		}
	}
	for _, bad := range []string{"mouth", "nose"} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "look_around", Arguments: map[string]any{"organs": []any{bad}}})
		if err != nil || !res.IsError || !strings.HasPrefix(res.Content[0].(*mcp.TextContent).Text, "bad_argument") {
			t.Fatalf("look_around(%s): %v %v", bad, res, err)
		}
	}
	var asked []string
	for _, e := range entries(t, rdb, "body_a_events") {
		var d struct {
			Tool string `json:"tool"`
			Args struct {
				Organs []string `json:"organs"`
			} `json:"args"`
		}
		_ = json.Unmarshal([]byte(e["data"].(string)), &d)
		if e["ce_type"] == actComplete && d.Tool == "look_around" {
			asked = append(asked, strings.Join(d.Args.Organs, "+"))
		}
	}
	if !equal(asked, []string{"ear+eye", "eye", "ear+eye"}) {
		t.Fatalf("acts recorded: %v", asked)
	}

	earOnly := startBody(t, rdb, Config{Name: "e", HearingURL: hs.URL})
	res, err := client(t, earOnly.srv.URL).CallTool(context.Background(), &mcp.CallToolParams{Name: "look_around", Arguments: map[string]any{"organs": []any{"eye"}}})
	if err != nil || !res.IsError {
		t.Fatalf("an eye the body has not: %v %v", res, err)
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
