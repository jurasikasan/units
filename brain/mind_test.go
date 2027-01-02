package brain

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The brain is tested at its walls: a fake model, a fake threads and a fake
// artifact_store, each speaking only the routes CONTRACT.md names, and sense
// events in the envelope a sense writes.

// fakeModel is an OpenAI chat door that records what it was sent and
// answers with a numbered thought.
type fakeModel struct {
	mu       sync.Mutex
	requests []map[string]any
	delay    time.Duration
	inFlight atomic.Int32
	maxIn    atomic.Int32
	// answer, when set, is the k-th answer's message (tool calls and all).
	answer func(k int) map[string]any
	// usage, when set, goes with every answer as the completion's usage.
	usage map[string]any
	// hold, when set, keeps each request until it is closed or the caller
	// withdraws the request (a seat holding a turn): held counts those
	// taken, withdrawn those whose caller went away.
	hold            chan struct{}
	held, withdrawn atomic.Int32
}

func (f *fakeModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
		http.NotFound(w, r)
		return
	}
	n := f.inFlight.Add(1)
	defer f.inFlight.Add(-1)
	for {
		old := f.maxIn.Load()
		if n <= old || f.maxIn.CompareAndSwap(old, n) {
			break
		}
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	if f.hold != nil {
		f.held.Add(1)
		select {
		case <-r.Context().Done():
			f.withdrawn.Add(1)
			return
		case <-f.hold:
		}
	}
	time.Sleep(f.delay)
	f.mu.Lock()
	f.requests = append(f.requests, body)
	k := len(f.requests)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	resp := map[string]any{"choices": []any{map[string]any{"message": f.message(k)}}}
	if f.usage != nil {
		resp["usage"] = f.usage
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func (f *fakeModel) message(k int) map[string]any {
	if f.answer != nil {
		return f.answer(k)
	}
	return map[string]any{"role": "assistant", "content": "thought " + strconv.Itoa(k)}
}

func (f *fakeModel) got() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.requests...)
}

// fakeThreads keeps threads in memory and answers the routes the brain uses.
type fakeThreads struct {
	mu   sync.Mutex
	down bool
	// deaf writes this many entries and answers as if it had not.
	deaf    int
	opened  []string
	entries map[string][]map[string]any
}

func (f *fakeThreads) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		http.Error(w, "down", http.StatusServiceUnavailable)
		return
	}
	if f.entries == nil {
		f.entries = map[string][]map[string]any{}
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/threads":
		var out []map[string]any
		for i := len(f.opened) - 1; i >= 0; i-- {
			for _, e := range f.entries[f.opened[i]] {
				if e["kind"] == "join" && e["sender"] == r.URL.Query().Get("member") {
					out = append(out, map[string]any{"id": f.opened[i]})
					break
				}
			}
		}
		_ = json.NewEncoder(w).Encode(append([]map[string]any{}, out...))
	case r.Method == http.MethodPost && r.URL.Path == "/threads":
		id := uuid.NewString()
		f.opened = append(f.opened, id)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id})
	case len(parts) == 3 && parts[2] == "entries" && r.Method == http.MethodPost:
		var e map[string]any
		d := json.NewDecoder(r.Body)
		if err := d.Decode(&e); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		e["seq"] = len(f.entries[parts[1]]) + 1
		e["id"] = uuid.NewString()
		f.entries[parts[1]] = append(f.entries[parts[1]], e)
		if f.deaf > 0 {
			f.deaf--
			http.Error(w, "lost on the way back", http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(e)
	case len(parts) == 3 && parts[2] == "entries" && r.Method == http.MethodGet:
		es := f.entries[parts[1]]
		if r.URL.Query().Get("tail") != "true" {
			http.Error(w, "the brain reads the tail", http.StatusBadRequest)
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if len(es) > limit {
			es = es[len(es)-limit:]
		}
		_ = json.NewEncoder(w).Encode(append([]map[string]any{}, es...))
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeThreads) all() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []map[string]any
	for _, id := range f.opened {
		out = append(out, f.entries[id]...)
	}
	return out
}

// fakeStore answers GET /v1/_sha256/{hex}.
type fakeStore struct{ frames map[string][]byte }

func (f *fakeStore) put(b []byte) string {
	sum := sha256.Sum256(b)
	h := hex.EncodeToString(sum[:])
	f.frames[h] = b
	return h
}

func (f *fakeStore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, ok := f.frames[strings.TrimPrefix(r.URL.Path, "/v1/_sha256/")]
	if r.Method != http.MethodGet || !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	_, _ = w.Write(b)
}

// syncBuffer is a log the test reads while the mind writes.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) lines(msg string) []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []map[string]any
	for _, l := range strings.Split(s.b.String(), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) == nil && m["msg"] == msg {
			out = append(out, m)
		}
	}
	return out
}

var (
	self    = uuid.MustParse("00000000-0000-0000-0000-00000000b0a1")
	hearsAs = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")
)

type rig struct {
	model   *fakeModel
	threads *fakeThreads
	store   *fakeStore
	log     *syncBuffer
	mind    *Mind
	events  chan Event
	t       *testing.T
}

func newRig(t *testing.T, tune func(*Config)) *rig { return newRigWith(t, tune, nil) }

// newRigWith lets setup change the rig (the model's answers, a body) before
// the mind runs.
func newRigWith(t *testing.T, tune func(*Config), setup func(*rig)) *rig {
	t.Helper()
	r := &rig{model: &fakeModel{}, threads: &fakeThreads{}, store: &fakeStore{frames: map[string][]byte{}}, log: &syncBuffer{}, t: t}
	ms, ts, ss := httptest.NewServer(r.model), httptest.NewServer(r.threads), httptest.NewServer(r.store)
	t.Cleanup(func() { ms.Close(); ts.Close(); ss.Close() })
	cfg := Config{
		Closed: map[string]bool{}, KeepDefault: 4 * time.Second, BufferMax: 32,
		Settle: 50 * time.Millisecond, MaxWait: 2 * time.Second, Bind: 200 * time.Millisecond,
		Recall: 10, Prompt: "be a mind", Self: self, Senders: map[string]uuid.UUID{"hearing": hearsAs},
		ModelTimeout: 5 * time.Second,
	}
	if tune != nil {
		tune(&cfg)
	}
	r.mind = &Mind{
		Cfg:    cfg,
		Store:  Store{URL: ss.URL},
		Memory: &Memory{URL: ts.URL, Self: self},
		Counts: &Counts{},
		Log:    slog.New(slog.NewJSONHandler(r.log, nil)),
	}
	r.mind.SetPolicy(&Policy{Model: Model{URL: ms.URL + "/v1", Name: "brain"}, Images: true, ImagesBy: "policy"})
	r.events = make(chan Event, 16)
	if setup != nil {
		setup(r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.mind.Run(ctx, r.events); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return r
}

func (r *rig) send(source, typ string, data map[string]any) {
	r.t.Helper()
	ev, err := ParseEvent(fields(r.t, source, typ, data), time.Now())
	if err != nil {
		r.t.Fatal(err)
	}
	r.events <- ev
}

func (r *rig) hear(id, text string, start, end time.Time) {
	r.send("/senses/hearing", "speechrecog.recognition-complete", map[string]any{
		"request_id": id, "completion_cause": "success", "text": text, "input_type": "speech",
		"started_at": stamp(start), "ended_at": stamp(end)})
}

// policyAt has another model answer from now on.
func (r *rig) policyAt(m *fakeModel) {
	srv := httptest.NewServer(m)
	r.t.Cleanup(srv.Close)
	r.mind.SetPolicy(&Policy{Model: Model{URL: srv.URL + "/v1", Name: "next"}})
}

func (r *rig) startHearing(id string, start time.Time) {
	r.send("/senses/hearing", "speechrecog.start-of-input", map[string]any{"request_id": id, "started_at": stamp(start)})
}

func (r *rig) see(id, text string, at time.Time, sha string) {
	data := map[string]any{"request_id": id, "completion_cause": "success", "text": text, "input_type": "video",
		"started_at": stamp(at), "ended_at": stamp(at)}
	if sha != "" {
		data["frame"] = map[string]any{"sha256": sha, "space": "sight", "name": id + ".jpg", "content_type": "image/jpeg", "at": stamp(at)}
	}
	r.send("/senses/sight", "sightrecog.recognition-complete", data)
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// userParts gives the content parts of a request's last user message.
func userParts(t *testing.T, req map[string]any) []map[string]any {
	t.Helper()
	msgs := req["messages"].([]any)
	last := msgs[len(msgs)-1].(map[string]any)
	if last["role"] != "user" {
		t.Fatalf("last message is %v", last["role"])
	}
	var out []map[string]any
	for _, p := range last["content"].([]any) {
		out = append(out, p.(map[string]any))
	}
	return out
}

// The whole loop through every wall: a sound and a sight of one moment, the
// picture fetched by its digest and sent as a data URL, the thought in the
// log with both times and the lag, memory written with occurred.
func TestOneMomentThroughEveryWall(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	jpeg := []byte("\xff\xd8 a picture \xff\xd9")
	sha := r.store.put(jpeg)
	now := time.Now().UTC().Truncate(time.Millisecond)
	start := now.Add(-time.Second)

	r.startHearing("utt-1", start)
	r.see("obs-1", "a person in the corridor", start.Add(100*time.Millisecond), sha)
	time.Sleep(150 * time.Millisecond) // a start is open: no thought yet
	if n := len(r.model.got()); n != 0 {
		t.Fatalf("thought with a start open: %d", n)
	}
	r.hear("utt-1", "stop", start, start.Add(600*time.Millisecond))

	eventually(t, "the model asked", func() bool { return len(r.model.got()) == 1 })
	req := r.model.got()[0]
	if req["model"] != "brain" {
		t.Fatalf("model %v", req["model"])
	}
	msgs := req["messages"].([]any)
	if sys := msgs[0].(map[string]any); sys["role"] != "system" || sys["content"] != "be a mind" {
		t.Fatalf("system: %v", sys)
	}
	parts := userParts(t, req)
	if len(parts) != 3 {
		t.Fatalf("parts: %v", parts)
	}
	hh := start.Format("15:04:05.000")
	if parts[0]["text"] != "["+hh+` hearing] "stop"` {
		t.Fatalf("first part: %v", parts[0])
	}
	if !strings.HasSuffix(parts[1]["text"].(string), "sight] a person in the corridor") {
		t.Fatalf("second part: %v", parts[1])
	}
	img := parts[2]["image_url"].(map[string]any)["url"].(string)
	if parts[2]["type"] != "image_url" || img != "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(jpeg) {
		t.Fatalf("image part: %v", parts[2])
	}

	eventually(t, "the thought logged", func() bool { return len(r.log.lines("thought")) == 1 })
	th := r.log.lines("thought")[0]
	if th["thought"] != "thought 1" || th["span_start"] != start.Format(time.RFC3339Nano) ||
		th["span_end"] != start.Add(600*time.Millisecond).Format(time.RFC3339Nano) {
		t.Fatalf("thought line: %v", th)
	}
	if lag := th["lag_ms"].(float64); lag < 400 {
		t.Fatalf("lag %v: now − end of span", lag)
	}
	if _, ok := th["model_ms"]; !ok {
		t.Fatalf("no model latency: %v", th)
	}
	if ps := r.log.lines("percept"); len(ps) != 2 || ps[0]["ce_time"] == nil || ps[0]["started_at"] == nil {
		t.Fatalf("percept lines: %v", ps)
	}

	eventually(t, "memory written", func() bool { return len(r.threads.all()) == 4 })
	es := r.threads.all()
	if es[0]["kind"] != "join" || es[0]["sender"] != self.String() {
		t.Fatalf("join: %v", es[0])
	}
	hearing, sight, thought := es[1], es[2], es[3]
	if hearing["sender"] != hearsAs.String() || hearing["kind"] != "create" {
		t.Fatalf("hearing entry: %v", hearing)
	}
	if sight["sender"] != DerivedSubject("channel:sight").String() {
		t.Fatalf("sight entry sender: %v", sight["sender"])
	}
	block := sight["content"].([]any)[1].(map[string]any)
	if block["type"] != "image" || block["sha256"] != sha || !strings.HasSuffix(block["url"].(string), "/v1/_sha256/"+sha) {
		t.Fatalf("image block: %v", block)
	}
	occ := thought["occurred"].(map[string]any)
	if thought["sender"] != self.String() || thought["content"].([]any)[0].(map[string]any)["text"] != "thought 1" ||
		occ["start"] != start.Format(time.RFC3339Nano) || occ["end"] != start.Add(600*time.Millisecond).Format(time.RFC3339Nano) {
		t.Fatalf("thought entry: %v", thought)
	}
	if hocc := hearing["occurred"].(map[string]any); hocc["start"] != start.Format(time.RFC3339Nano) {
		t.Fatalf("percept occurred: %v", hocc)
	}
}

// A start whose recognition never comes holds the tick only BRAIN_MAX_WAIT.
func TestMaxWaitFiresPastAnOpenStart(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(c *Config) { c.MaxWait = 300 * time.Millisecond })
	now := time.Now().UTC()
	r.startHearing("utt-9", now)
	r.see("obs-1", "a door", now, "")
	time.Sleep(150 * time.Millisecond)
	if len(r.model.got()) != 0 {
		t.Fatal("thought before max wait")
	}
	eventually(t, "thought after max wait", func() bool { return len(r.model.got()) == 1 })
}

// One thought in flight: what comes while it is made waits, and goes into
// the next one, with the first recalled from memory before it.
func TestOneThoughtAtATimeAndRecall(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	r.model.delay = 300 * time.Millisecond
	now := time.Now().UTC()
	r.hear("utt-1", "hello", now, now.Add(300*time.Millisecond))
	eventually(t, "the first thought asked", func() bool { return r.model.inFlight.Load() == 1 })
	r.hear("utt-2", "anyone?", now.Add(2*time.Second), now.Add(2500*time.Millisecond))
	r.see("obs-1", "an empty room", now.Add(2100*time.Millisecond), "")

	eventually(t, "two thoughts", func() bool { return len(r.model.got()) == 2 })
	time.Sleep(200 * time.Millisecond)
	if n := len(r.model.got()); n != 2 {
		t.Fatalf("%d thoughts", n)
	}
	if m := r.model.maxIn.Load(); m != 1 {
		t.Fatalf("%d thoughts in flight at once", m)
	}
	second := r.model.got()[1]
	msgs := second["messages"].([]any)
	// system, recall (the first percept, the first thought), the new moment
	if len(msgs) != 4 {
		t.Fatalf("messages: %v", msgs)
	}
	recalled, thought := msgs[1].(map[string]any), msgs[2].(map[string]any)
	if recalled["role"] != "user" || !strings.HasSuffix(recalled["content"].(string), `hearing] "hello"`) {
		t.Fatalf("recalled percept: %v", recalled)
	}
	if thought["role"] != "assistant" || thought["content"] != "thought 1" {
		t.Fatalf("recalled thought: %v", thought)
	}
	if parts := userParts(t, second); len(parts) != 2 {
		t.Fatalf("the second moment: %v", parts)
	}
}

// threads down and a frame that cannot be fetched: the thought still goes
// to the log, the picture is said to be missing, the loop goes on.
func TestOutagesDoNotStopThinking(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	r.threads.mu.Lock()
	r.threads.down = true
	r.threads.mu.Unlock()
	now := time.Now().UTC()
	r.see("obs-1", "a hall", now, digest) // not in the store

	eventually(t, "the thought logged", func() bool { return len(r.log.lines("thought")) == 1 })
	parts := userParts(t, r.model.got()[0])
	if len(parts) != 2 || parts[1]["type"] != "text" || !strings.Contains(parts[1]["text"].(string), "could not be fetched") {
		t.Fatalf("parts: %v", parts)
	}
	eventually(t, "memory errors counted", func() bool { return r.mind.Counts.MemoryErrs.Load() >= 2 })
	if r.mind.Counts.FrameErrors.Load() != 1 {
		t.Fatalf("frame errors %d", r.mind.Counts.FrameErrors.Load())
	}

	r.threads.mu.Lock()
	r.threads.down = false
	r.threads.mu.Unlock()
	r.see("obs-2", "a hall, still", now.Add(time.Second), "")
	eventually(t, "memory back", func() bool { return len(r.threads.all()) == 3 }) // join, percept, thought
}

// A closed gate drops a channel before the buffer; a type the brain does not
// read is counted and dropped; an event delivered twice is taken once.
func TestGateIgnoredAndDuplicates(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(c *Config) { c.Closed = map[string]bool{"sight": true}; c.MaxWait = 200 * time.Millisecond })
	now := time.Now().UTC()
	r.see("obs-1", "a hall", now, "")
	r.send("/senses/hearing", "speechrecog.session-closed", map[string]any{"reason": "idle"})
	ev, err := ParseEvent(fields(t, "/senses/hearing", "speechrecog.recognition-complete", map[string]any{
		"request_id": "utt-1", "text": "once", "started_at": stamp(now)}), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	r.events <- ev
	r.events <- ev

	eventually(t, "one thought", func() bool { return len(r.model.got()) == 1 })
	time.Sleep(300 * time.Millisecond)
	parts := userParts(t, r.model.got()[0])
	if len(r.model.got()) != 1 || len(parts) != 1 || !strings.Contains(parts[0]["text"].(string), "once") {
		t.Fatalf("thoughts %d, parts %v", len(r.model.got()), parts)
	}
	c := r.mind.Counts
	if c.Gated.Load() != 1 || c.Ignored.Load() != 1 || c.Duplicates.Load() != 1 {
		t.Fatalf("counts %v", c.Snapshot())
	}
}

// A thread is found again by the brain's subject: a restart keeps memory.
func TestMemoryFindsItsThreadAgain(t *testing.T) {
	t.Parallel()
	ts := httptest.NewServer(&fakeThreads{})
	defer ts.Close()
	ctx := context.Background()
	first := &Memory{URL: ts.URL, Self: self}
	id, opened, err := first.Resolve(ctx)
	if err != nil || !opened {
		t.Fatalf("%v %v", opened, err)
	}
	again := &Memory{URL: ts.URL, Self: self}
	id2, opened, err := again.Resolve(ctx)
	if err != nil || opened || id2 != id {
		t.Fatalf("%s %v %v, want %s", id2, opened, err, id)
	}
	other := &Memory{URL: ts.URL, Self: uuid.New()}
	if id3, _, _ := other.Resolve(ctx); id3 == id {
		t.Fatal("another brain found this brain's thread")
	}
	pinned := &Memory{URL: ts.URL, Self: self, Thread: "11111111-1111-1111-1111-111111111111"}
	if id4, _, _ := pinned.Resolve(ctx); id4 != pinned.Thread {
		t.Fatal("BRAIN_THREAD not kept")
	}
}

// UNIT-142: two named senders and one RTP voice are three sources a model
// tells apart; the same voice again is the same label, a new one the next.
func TestSourcesToldApart(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	heard := func(id, from, text string, at time.Time) {
		r.send("/bodies/ann/hearing", "speechrecog.recognition-complete", map[string]any{
			"request_id": id, "completion_cause": "success", "text": text, "input_type": "speech",
			"source": from, "started_at": stamp(at), "ended_at": stamp(at.Add(300 * time.Millisecond))})
	}
	start := time.Now().UTC().Truncate(time.Millisecond).Add(-2 * time.Second)
	heard("1", "urn:zone:tavern:bard:", "Once there lived Ragnar the Red", start)
	heard("2", "urn:zone:tavern:fire:", "The fire crackles in the hearth.", start.Add(500*time.Millisecond))
	heard("3", "05200b7d", "hello?", start.Add(time.Second))
	eventually(t, "the model asked", func() bool { return len(r.model.got()) == 1 })

	// Three moments of one channel: the last message is the voice's.
	msgs := r.model.got()[0]["messages"].([]any)
	var all []string
	for _, m := range msgs[1:] {
		for _, p := range m.(map[string]any)["content"].([]any) {
			all = append(all, p.(map[string]any)["text"].(string))
		}
	}
	want := []string{`hearing, bard] "Once there lived Ragnar the Red"`, `hearing, fire] "The fire crackles in the hearth."`, `hearing, voice 1] "hello?"`}
	if len(all) != 3 {
		t.Fatalf("lines: %q", all)
	}
	for i, w := range want {
		if !strings.HasSuffix(all[i], w) {
			t.Errorf("line %d: %q, want …%s", i, all[i], w)
		}
	}

	// The same voice again, and another: voice 1 again, voice 2.
	later := start.Add(1500 * time.Millisecond)
	heard("4", "05200b7d", "anybody?", later)
	heard("5", "7f00aa01", "here", later.Add(500*time.Millisecond))
	eventually(t, "the model asked again", func() bool { return len(r.model.got()) == 2 })
	text := fmt.Sprint(r.model.got()[1]["messages"])
	for _, w := range []string{`hearing, voice 1] "anybody?"`, `hearing, voice 2] "here"`} {
		if !strings.Contains(text, w) {
			t.Errorf("second request lacks %s: %s", w, text)
		}
	}
	// Memory keeps the lines as the model read them.
	eventually(t, "remembered", func() bool { return strings.Contains(fmt.Sprint(r.threads.all()), `hearing, voice 2] "here"`) })
}

// UNIT-161: a scene perceived again unchanged from a named source is a
// repeat — not buffered, no tick, not remembered; a source that changed is
// new and ticks. A voice with no name, or a percept with no source, is never
// a repeat.
func TestRepeatsDropped(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	sha := r.store.put([]byte("the shop"))
	seen := func(id, from, text, frame string, at time.Time) {
		data := map[string]any{"request_id": id, "completion_cause": "success", "text": text, "input_type": "video",
			"source": from, "started_at": stamp(at), "ended_at": stamp(at), "is_state": true}
		if frame != "" {
			data["frame"] = map[string]any{"sha256": frame, "space": "sight", "name": id + ".jpg", "content_type": "image/jpeg", "at": stamp(at)}
		}
		r.send("/bodies/ann/sight", "sightrecog.recognition-complete", data)
	}
	scene := func(n int, at time.Time, clock string) {
		seen(fmt.Sprint(n, "a"), "urn:space:shop:interier:", "a shop, shelves", sha, at)
		seen(fmt.Sprint(n, "b"), "urn:space:shop:clock:", clock, "", at)
	}
	entries := func() int { return len(r.threads.all()) }

	t0 := time.Now().UTC().Truncate(time.Millisecond).Add(-3 * time.Second)
	scene(1, t0, "the clock ticks")
	eventually(t, "the first look thought about", func() bool { return len(r.model.got()) == 1 })
	eventually(t, "remembered", func() bool { return entries() >= 4 }) // join, 2 percepts, thought
	before := entries()

	// The same scene again, later: two repeats, no tick, nothing remembered.
	scene(2, t0.Add(time.Second), "the clock ticks")
	eventually(t, "counted as repeats", func() bool { return r.mind.Counts.Repeats.Load() == 2 })
	time.Sleep(300 * time.Millisecond) // past settle: a tick would have fired
	if n := len(r.model.got()); n != 1 || entries() != before || r.mind.Buffered() != 0 {
		t.Fatalf("a repeat ticked: %d requests, %d entries (was %d), %d buffered", n, entries(), before, r.mind.Buffered())
	}

	// One source changed: a tick with that one percept only.
	scene(3, t0.Add(2*time.Second), "the clock strikes nine")
	eventually(t, "the change thought about", func() bool { return len(r.model.got()) == 2 })
	parts := userParts(t, r.model.got()[1])
	if len(parts) != 1 || !strings.HasSuffix(parts[0]["text"].(string), "sight, clock] the clock strikes nine") {
		t.Fatalf("the changed scene: %v", parts)
	}
	if c := r.mind.Counts.Snapshot(); c["repeats"] != 3 {
		t.Fatalf("counts: %v", c)
	}

	// A live voice (an SSRC, no name): the same words twice are two utterances.
	voice := func(id string, at time.Time) {
		r.send("/bodies/ann/hearing", "speechrecog.recognition-complete", map[string]any{
			"request_id": id, "completion_cause": "success", "text": "yes?", "input_type": "speech",
			"source": "85705989", "started_at": stamp(at), "ended_at": stamp(at)})
	}
	voice("v1", t0.Add(2200*time.Millisecond))
	eventually(t, "the voice thought about", func() bool { return len(r.model.got()) == 3 })
	voice("v2", t0.Add(2300*time.Millisecond))
	eventually(t, "the same words again thought about", func() bool { return len(r.model.got()) == 4 })
	if c := r.mind.Counts.Snapshot(); c["repeats"] != 3 {
		t.Fatalf("a voice counted as a repeat: %v", c)
	}

	// With no source, the same words are new each time.
	r.see("n1", "a draft", t0.Add(2500*time.Millisecond), "")
	eventually(t, "a sourceless percept thought about", func() bool { return len(r.model.got()) == 5 })
	r.see("n2", "a draft", t0.Add(2600*time.Millisecond), "")
	eventually(t, "the same again thought about", func() bool { return len(r.model.got()) == 6 })
}

// UNIT-258: an event that does not say it is a state is an occurrence: a
// named clock that says the same line after each pause is heard each time.
// An occurrence between two equal states does not make the second new.
func TestOccurrencesAreNeverRepeats(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	t0 := time.Now().UTC().Truncate(time.Millisecond).Add(-2 * time.Second)
	n := 0
	tell := func(text string, state any) {
		n++
		at := t0.Add(time.Duration(n) * 100 * time.Millisecond)
		data := map[string]any{"request_id": fmt.Sprint("c", n), "completion_cause": "success", "text": text,
			"input_type": "sound", "source": "urn:hall:clock:", "started_at": stamp(at), "ended_at": stamp(at)}
		if state != nil {
			data["is_state"] = state
		}
		r.send("/senses/hearing", "soundrecog.recognition-complete", data)
	}
	for i, state := range []any{nil, nil, false, "yes"} {
		tell("3 seconds since they stopped speaking", state)
		eventually(t, "heard again", func() bool { return len(r.model.got()) == i+1 })
	}
	tell("it stands at nine", true)
	eventually(t, "a state, new", func() bool { return len(r.model.got()) == 5 })
	tell("it strikes", nil)
	eventually(t, "an occurrence", func() bool { return len(r.model.got()) == 6 })
	tell("it stands at nine", true)
	eventually(t, "the same state, a repeat", func() bool { return r.mind.Counts.Repeats.Load() == 1 })
	time.Sleep(200 * time.Millisecond)
	if got := len(r.model.got()); got != 6 {
		t.Fatalf("a repeat ticked: %d", got)
	}
}

// UNIT-263: the same state on another visit — the brain went and came back, or
// what it sees did — is no repeat; on the same visit it is, marked or not.
// The mark is never told, for an input type with no renderer either.
func TestAnotherVisitIsNoRepeat(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	t0 := time.Now().UTC().Truncate(time.Millisecond).Add(-2 * time.Second)
	n := 0
	tell := func(visit any) {
		n++
		at := t0.Add(time.Duration(n) * 100 * time.Millisecond)
		data := map[string]any{"request_id": fmt.Sprint("s", n), "completion_cause": "success", "input_type": "smell",
			"odour": "smoke", "source": "urn:space:hall:hearth:", "started_at": stamp(at), "ended_at": stamp(at), "is_state": true}
		if visit != nil {
			data["visit"] = visit
		}
		r.send("/senses/smell", "smellrecog.recognition-complete", data)
	}
	thoughts, repeats := 0, int64(0)
	for _, c := range []struct {
		visit  any
		repeat bool
	}{{nil, false}, {nil, true}, {"v1", false}, {"v1", true}, {"v2", false}, {"v2", true}, {"v1", false}} {
		tell(c.visit)
		if c.repeat {
			repeats++
			eventually(t, "a repeat", func() bool { return r.mind.Counts.Repeats.Load() == repeats })
			continue
		}
		thoughts++
		eventually(t, "thought about", func() bool { return len(r.model.got()) == thoughts })
	}
	if got := r.mind.Counts.Repeats.Load(); got != repeats {
		t.Fatalf("%d repeats, want %d", got, repeats)
	}
	if text := fmt.Sprint(r.model.got()); strings.Contains(text, "visit") || !strings.Contains(text, "odour=smoke") {
		t.Fatalf("the mark told: %s", text)
	}
}

// Keys, a tone and a silence reach the model and memory as lines (UNIT-219);
// a tone's start holds the tick as speech's does; a voice's embedding is
// empty, counted.
func TestWordlessRecognitionsThoughtAbout(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	now := time.Now().UTC().Truncate(time.Millisecond)
	line := func(typ string, data map[string]any) {
		data["source"], data["completion_cause"] = "85705989", "success"
		r.send("/bodies/a/hearing", typ, data)
	}
	line("tonerecog.start-of-input", map[string]any{"request_id": "t1", "input_type": "tones", "tone": "busy", "started_at": stamp(now)})
	line("dtmfrecog.recognition-complete", map[string]any{"request_id": "d1", "input_type": "dtmf", "digits": "12#",
		"started_at": stamp(now), "ended_at": stamp(now.Add(500 * time.Millisecond))})
	line("voicerecog.recognition-complete", map[string]any{"request_id": "u1", "input_type": "voice", "dim": 2,
		"embedding": []any{0.1, 0.2}, "started_at": stamp(now), "ended_at": stamp(now)})
	time.Sleep(300 * time.Millisecond) // past settle: the tone's start holds the tick
	if len(r.model.got()) != 0 {
		t.Fatal("thought while the tone was open")
	}
	line("tonerecog.recognition-complete", map[string]any{"request_id": "t1", "input_type": "tones", "tone": "busy",
		"cycles": 3, "cadence": []any{map[string]any{"hz": []any{425}}}, "started_at": stamp(now.Add(time.Second)), "ended_at": stamp(now.Add(3 * time.Second))})
	eventually(t, "thought", func() bool { return len(r.model.got()) == 1 })
	b, _ := json.Marshal(r.model.got()[0]["messages"])
	got := string(b)
	if !strings.Contains(got, "hearing, source 1] dtmf: 12#") || !strings.Contains(got, "hearing, source 1] tones: busy, 3 cycles") ||
		strings.Contains(got, "425") || strings.Contains(got, "0.1") {
		t.Fatalf("lines: %s", got)
	}
	if c := r.mind.Counts.Snapshot(); c["empty"] != 1 {
		t.Fatalf("the voice's embedding: %v", c)
	}
	eventually(t, "remembered", func() bool {
		for _, e := range r.threads.all() {
			if b, _ := json.Marshal(e); strings.Contains(string(b), "dtmf: 12#") {
				return true
			}
		}
		return false
	})
}

// A quiet channel (tick hearing:no) never starts a thought — not by settle,
// not by max wait, not past an open start of its own — and its percepts,
// kept for minutes, go with the thought a cue starts, in perception order
// (UNIT-214).
func TestAQuietChannelWaitsForACue(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(c *Config) {
		c.Quiet = map[string]bool{"hearing": true}
		c.Keep = map[string]time.Duration{"hearing": 5 * time.Minute}
		c.MaxWait = 300 * time.Millisecond
		c.BufferMax = 256
	})
	t0 := time.Now().UTC().Truncate(time.Millisecond).Add(-2 * time.Minute)
	for i := 0; i < 40; i++ {
		at := t0.Add(time.Duration(i) * 3 * time.Second)
		r.hear(fmt.Sprint("utt-", i), fmt.Sprint("line ", i), at, at.Add(time.Second))
	}
	r.startHearing("utt-open", t0.Add(2*time.Minute))
	time.Sleep(600 * time.Millisecond) // past settle and max wait
	if n := len(r.model.got()); n != 0 || r.mind.Buffered() != 40 {
		t.Fatalf("a quiet channel ticked: %d requests, %d buffered", n, r.mind.Buffered())
	}

	// A cue: an ordinary percept of a channel that starts thoughts. The open
	// start on hearing holds nothing.
	cueAt := t0.Add(2*time.Minute + time.Second)
	r.send("/director/cue", "cuerecog.recognition-complete", map[string]any{"request_id": "c1",
		"completion_cause": "success", "text": "decide now: the reflexes cannot tell", "started_at": stamp(cueAt)})
	eventually(t, "the cue's thought", func() bool { return len(r.model.got()) == 1 })
	b, _ := json.Marshal(r.model.got()[0]["messages"])
	got := string(b)
	first, last, cue := strings.Index(got, `\"line 0\"`), strings.Index(got, `\"line 39\"`), strings.Index(got, "cue] decide now")
	if first < 0 || last < first || cue < last || r.mind.Buffered() != 0 {
		t.Fatalf("the thought did not carry the quiet percepts in order: %s", got)
	}
	if c := r.mind.Counts.Snapshot(); c["expired"] != 0 || c["overflow"] != 0 {
		t.Fatalf("counts: %v", c)
	}

	// Without a cue nothing more is thought however long it waits.
	r.hear("utt-late", "anyone?", cueAt.Add(time.Second), cueAt.Add(2*time.Second))
	time.Sleep(600 * time.Millisecond)
	if len(r.model.got()) != 1 {
		t.Fatal("a quiet percept started a thought")
	}
}
