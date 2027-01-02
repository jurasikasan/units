package body

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
)

// HostConfig is what a host of bodies has for all of them: the units a body
// may be given (an empty URL is a sense, or a mouth, no body here can
// have), its consumer group on their streams, and the bodies' timings.
type HostConfig struct {
	HearingURL, SightURL, ProprioceptionURL, SpeakingURL string
	// SpaceURL is where its bodies and their things are moved; empty: they pick
	// up, drop and give nothing, and go nowhere. Hands is how many things each holds; 0: no bound.
	SpaceURL string
	Hands    int
	// Group is the host's consumer group on the senses' and speaking's
	// streams: one per running host, never shared by two.
	Group string
	// SilentVoice is speaking's voice_name for a phrase no target takes the
	// sound of (UNIT-292); empty: every phrase in its body's own voice.
	SilentVoice  string
	SpeakTimeout time.Duration
	// PauseWait is how long a phrase called while another is speaking waits
	// for a pause (UNIT-295), for a body with barge_in whose spec does not
	// say; 0: it is not said.
	PauseWait  time.Duration
	PhraseIdle time.Duration
	Retry      time.Duration
	// SenseCheck is how often a sense is asked whether it still has a body's
	// session, and speaking while it says a phrase.
	SenseCheck time.Duration
	// ThingCheck is how often a held thing is asked for its tools.
	ThingCheck time.Duration
	// OrganHost is the host the organs' addresses are given out with;
	// OrganPortMin..Max the UDP ports they take (Min 0: any free port, on
	// 127.0.0.1 — tests).
	OrganHost                  string
	OrganPortMin, OrganPortMax int
	// URL is the base the host is reached by from outside (the organs'
	// ready buses); empty: not told in GET /body.
	URL string
	// StreamRetention is how long a let-go body's stream stays before it
	// expires (UNIT-220); 0: it stays for ever.
	StreamRetention time.Duration
	// StreamMaxLen is about how many entries each body's stream keeps
	// (UNIT-222); 0: no cap.
	StreamMaxLen int64
}

// Spec is what PUT /bodies/{name} says a body is (CONTRACT §2.6). The units
// its senses and mouth are made of are the host's; a spec names which.
type Spec struct {
	// ID is the subject's uuid; empty: derived from the name.
	ID string `json:"id,omitempty"`
	// Appearance is what an observer perceives of it: OpenAI content parts
	// (text, image_url with a data: URL, …), carried, not read.
	Appearance json.RawMessage `json:"appearance,omitempty"`
	// Description is appearance's older name, read for one release as one
	// text part; never answered.
	Description string `json:"description,omitempty"`
	// Senses it has: hearing, sight, proprioception.
	Senses []string `json:"senses,omitempty"`
	// Voice is speaking's voice_name; a body with a voice has a mouth.
	Voice string `json:"voice,omitempty"`
	// Language is the senses' session language, ISO 639-1; empty: they guess.
	Language string `json:"language,omitempty"`
	// Hearing is the rest of hearing's open arguments (recognize, tones_plan,
	// onset_ms, …), passed as given, unread (UNIT-216); idle_timeout_ms is
	// the body's own and refused here.
	Hearing map[string]any `json:"hearing,omitempty"`
	// BargeIn: while a phrase plays, its ear hearing another start speaking
	// cuts it (UNIT-218); off by default.
	BargeIn bool `json:"barge_in,omitempty"`
	// PauseWait: with barge_in, how long a phrase called while another is
	// speaking waits for a pause (UNIT-295), a Go duration; empty: the host's.
	PauseWait string `json:"pause_wait,omitempty"`
	// WakeWords are what wakes it when another says it aloud; absent: its name.
	WakeWords []string `json:"wake_words,omitzero"`
	// Tools is which acts it has, of those it could have, when it is made
	// (UNIT-255); absent: all. PUT /bodies/{name}/tools changes it after.
	Tools *ToolFilter `json:"tools,omitempty"`
}

// firstOpenWait bounds how long a PUT waits for a sense to open with the
// spec's arguments: one that answers later is the body's to ask again, as
// for any sense.
const firstOpenWait = 10 * time.Second

// ErrSpec is a spec the host refuses (400).
var ErrSpec = errors.New("bad_spec")

// Listed is a body as GET /bodies and PUT /bodies/{name} answer it: its
// spec and its addresses, relative to the host.
type Listed struct {
	Name   string `json:"name"`
	ID     string `json:"id"`
	Spec   Spec   `json:"spec"`
	Body   string `json:"body"`
	MCP    string `json:"mcp"`
	Events string `json:"events"`
	Organs string `json:"organs"`
}

type hosted struct {
	body   *Body
	spec   Spec
	mcp    http.Handler
	cancel context.CancelFunc
	done   chan struct{}
}

// Host carries many bodies in one process (CONTRACT §2.6): made, changed and
// removed through PUT and DELETE, kept nowhere — after a restart it has none
// until they are declared again. One reader takes the senses' and speaking's
// streams for all of them and hands each entry to the body whose session it
// is about.
type Host struct {
	Cfg   HostConfig
	Redis *redis.Client
	HTTP  *http.Client
	Log   *slog.Logger
	// Default is the body served at /mcp and GET /body too: one made from
	// the env, as a body run alone always was.
	Default string
	// Overrides adjust a body's config after its spec is read (the env's
	// BODY_STREAM for the default body).
	Overrides func(*Config)

	Foreign atomic.Int64 // entries about nobody's session here
	Errors  atomic.Int64 // reads and acks that failed

	pool *portPool

	mu     sync.Mutex
	bodies map[string]*hosted
	ctx    context.Context
	ready  chan struct{}
}

// NewHost builds a host; Run brings it to life.
func NewHost(cfg HostConfig, rdb *redis.Client, client *http.Client, log *slog.Logger) *Host {
	if cfg.Retry <= 0 {
		cfg.Retry = DefaultRetry
	}
	if cfg.SpeakTimeout <= 0 {
		cfg.SpeakTimeout = DefaultSpeakTimeout
	}
	if cfg.Group == "" {
		cfg.Group = DefaultHostGroup
	}
	if cfg.OrganHost == "" {
		cfg.OrganHost = "127.0.0.1"
	}
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	return &Host{Cfg: cfg, Redis: rdb, HTTP: client, Log: log, bodies: map[string]*hosted{}, ready: make(chan struct{}),
		pool: newPortPool(cfg.OrganHost, cfg.OrganPortMin, cfg.OrganPortMax)}
}

// Ready is closed once the host reads its streams and takes bodies.
func (h *Host) Ready() <-chan struct{} { return h.ready }

func (h *Host) streams() []string {
	var out []string
	if h.Cfg.HearingURL != "" {
		out = append(out, HearingStream)
	}
	if h.Cfg.SightURL != "" {
		out = append(out, SightStream)
	}
	if h.Cfg.ProprioceptionURL != "" {
		out = append(out, ProprioceptionStream)
	}
	if h.Cfg.SpeakingURL != "" {
		out = append(out, SpeechStream)
	}
	return out
}

// Run makes the consumer groups, reads until ctx ends, then lets every body
// go (their sessions closed) and returns.
func (h *Host) Run(ctx context.Context) error {
	streams := h.streams()
	if err := ensureGroups(ctx, h.Redis, streams, h.Cfg.Group); err != nil {
		return err
	}
	h.mu.Lock()
	h.ctx = ctx
	h.mu.Unlock()
	done := make(chan struct{})
	go func() { defer close(done); h.read(ctx, streams) }()
	close(h.ready)
	<-ctx.Done()
	<-done
	h.mu.Lock()
	all := h.bodies
	h.bodies = map[string]*hosted{}
	h.mu.Unlock()
	for _, x := range all {
		x.cancel()
	}
	for _, x := range all {
		<-x.done
	}
	return nil
}

// config turns a spec into a body's config, or refuses it.
func (h *Host) config(name string, spec Spec) (Config, Spec, error) {
	if err := CheckName(name); err != nil {
		return Config{}, spec, fmt.Errorf("%w: name: %v", ErrSpec, err)
	}
	appearance, err := appearanceOf(spec.Appearance, spec.Description)
	if err != nil {
		return Config{}, spec, fmt.Errorf("%w: %v", ErrSpec, err)
	}
	cfg := Config{Name: name, Appearance: appearance, Language: spec.Language,
		Stream: StreamFor(name), Group: h.Cfg.Group, SpeakTimeout: h.Cfg.SpeakTimeout, PhraseIdle: h.Cfg.PhraseIdle, Retry: h.Cfg.Retry, SenseCheck: h.Cfg.SenseCheck, ThingCheck: h.Cfg.ThingCheck,
		StreamMaxLen: h.Cfg.StreamMaxLen, URL: h.Cfg.URL, SpaceURL: strings.TrimRight(h.Cfg.SpaceURL, "/"), Hands: h.Cfg.Hands, pool: h.pool}
	spec.Appearance, spec.Description = appearance, ""
	cfg.ID = DerivedID(name)
	if spec.ID != "" {
		id, err := uuid.Parse(spec.ID)
		if err != nil || id == uuid.Nil {
			return Config{}, spec, fmt.Errorf("%w: id %q is not a uuid", ErrSpec, spec.ID)
		}
		cfg.ID, spec.ID = id, id.String()
	}
	senses := slices.Clone(spec.Senses)
	sort.Strings(senses)
	senses = slices.Compact(senses)
	for _, s := range senses {
		switch {
		case s == "hearing" && h.Cfg.HearingURL != "":
			cfg.HearingURL = h.Cfg.HearingURL
		case s == "sight" && h.Cfg.SightURL != "":
			cfg.SightURL = h.Cfg.SightURL
		case s == "proprioception" && h.Cfg.ProprioceptionURL != "":
			cfg.ProprioceptionURL = h.Cfg.ProprioceptionURL
		case s == "hearing" || s == "sight" || s == "proprioception":
			return Config{}, spec, fmt.Errorf("%w: senses: this host has no %s", ErrSpec, s)
		default:
			return Config{}, spec, fmt.Errorf("%w: senses: %q is none of hearing, sight, proprioception", ErrSpec, s)
		}
	}
	spec.Senses = senses
	if len(spec.Hearing) == 0 {
		spec.Hearing = nil
	} else {
		if cfg.HearingURL == "" {
			return Config{}, spec, fmt.Errorf("%w: hearing: open's arguments for a body without hearing", ErrSpec)
		}
		if _, set := spec.Hearing["idle_timeout_ms"]; set {
			return Config{}, spec, fmt.Errorf("%w: hearing: idle_timeout_ms is the body's own (0: an ear never idles out)", ErrSpec)
		}
		cfg.HearingArgs = spec.Hearing
	}
	if spec.Voice != "" {
		if h.Cfg.SpeakingURL == "" {
			return Config{}, spec, fmt.Errorf("%w: voice: this host has no speaking, so no mouth", ErrSpec)
		}
		cfg.SpeakingURL, cfg.Voice, cfg.SilentVoice = h.Cfg.SpeakingURL, spec.Voice, h.Cfg.SilentVoice
	}
	if spec.BargeIn {
		if cfg.SpeakingURL == "" || cfg.HearingURL == "" {
			return Config{}, spec, fmt.Errorf("%w: barge_in: a phrase is cut by what its ear hears, so a body with a voice and hearing", ErrSpec)
		}
		cfg.BargeIn, cfg.PauseWait = true, h.Cfg.PauseWait
	}
	if spec.PauseWait != "" {
		d, err := time.ParseDuration(spec.PauseWait)
		if err != nil || d < 0 {
			return Config{}, spec, fmt.Errorf("%w: pause_wait: %q is not a duration, 0 or more", ErrSpec, spec.PauseWait)
		}
		if d > 0 && !spec.BargeIn {
			return Config{}, spec, fmt.Errorf("%w: pause_wait: only a body with barge_in waits, any other talks on", ErrSpec)
		}
		cfg.PauseWait = d
	}
	if err := CheckWakeWords(spec.WakeWords); err != nil {
		return Config{}, spec, fmt.Errorf("%w: %v", ErrSpec, err)
	}
	cfg.WakeWords = spec.WakeWords
	if spec.Tools != nil {
		if err := spec.Tools.check(); err != nil {
			return Config{}, spec, fmt.Errorf("%w: %v", ErrSpec, err)
		}
		cfg.Tools = *spec.Tools
	}
	if h.Overrides != nil && name == h.Default {
		h.Overrides(&cfg)
	}
	return cfg, spec, nil
}

// Put makes the body name as spec says. The same spec again changes
// nothing; another one lets the body go and makes it anew (its stream stays,
// its senses' sessions are opened again). created: there was none.
func (h *Host) Put(name string, spec Spec) (Listed, bool, error) {
	cfg, spec, err := h.config(name, spec)
	if err != nil {
		return Listed{}, false, err
	}
	h.mu.Lock()
	hctx := h.ctx
	if old := h.bodies[name]; hctx != nil && old != nil && reflect.DeepEqual(old.spec, spec) {
		defer h.mu.Unlock()
		return listed(name, old), false, nil
	}
	h.mu.Unlock()
	if hctx == nil {
		return Listed{}, false, errors.New("the host is not running")
	}
	b := New(cfg, h.Redis, h.HTTP, h.Log.With("body", name))
	// Hearing's arguments from the spec are tried before anything is let go
	// or made: ones hearing refuses are the spec's refusal (UNIT-216). Done
	// outside the host's lock, which the reader takes for every entry.
	if b.hearing != nil && len(cfg.HearingArgs) > 0 {
		if err := b.hearing.openFirst(hctx, firstOpenWait); err != nil {
			return Listed{}, false, fmt.Errorf("%w: hearing: %v", ErrSpec, err)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	old := h.bodies[name]
	if old != nil && reflect.DeepEqual(old.spec, spec) { // the same PUT, done meanwhile
		if b.hearing != nil {
			b.hearing.dropFirst()
		}
		return listed(name, old), false, nil
	}
	if old != nil {
		old.cancel()
		<-old.done
		h.Log.Info("host: a body made anew", "body", name)
	}
	if err := b.makeOrgans(); err != nil {
		if b.hearing != nil {
			b.hearing.dropFirst()
		}
		if old != nil {
			delete(h.bodies, name)
		}
		return Listed{}, false, fmt.Errorf("organs: %w", err)
	}
	ctx, cancel := context.WithCancel(hctx)
	x := &hosted{body: b, spec: spec, mcp: b.mcpHandler(), cancel: cancel, done: make(chan struct{})}
	go func() { defer close(x.done); b.live(ctx) }()
	<-b.Ready()
	h.bodies[name] = x
	// Made again before its stream expired: the stream is its again, kept
	// (UNIT-220).
	if err := h.Redis.Persist(ctx, cfg.Stream).Err(); err != nil {
		h.Errors.Add(1)
		h.Log.Warn("host: its stream's expiry not removed", "body", name, "stream", cfg.Stream, "err", err.Error())
	}
	// Whoever plays space reads it here instead of asking every body: the
	// organs are new (a body made anew pairs with nobody), their addresses
	// may still be the same as before.
	b.record(ctx, bodyMade, map[string]any{"body": b.Self(), "anew": old != nil})
	if old == nil {
		h.Log.Info("host: a body made", "body", name, "id", cfg.ID.String(), "senses", spec.Senses,
			"mouth", cfg.SpeakingURL != "", "organs", b.Organs())
	}
	return listed(name, x), old == nil, nil
}

// Delete lets the body go: its senses' sessions and mouths closed. false:
// there was none.
func (h *Host) Delete(name string) bool {
	h.mu.Lock()
	x := h.bodies[name]
	delete(h.bodies, name)
	h.mu.Unlock()
	if x == nil {
		return false
	}
	x.cancel()
	<-x.done
	x.body.record(context.Background(), bodyLetGo, map[string]any{})
	h.Log.Info("host: a body let go", "body", name)
	// Its stream outlives it for a while, for whoever reads it after the end
	// (a judge, a replay), then goes (UNIT-220): body.let-go is its last entry.
	// Under the host's lock, as Put's PERSIST is: a body made again under
	// this name meanwhile keeps its stream.
	h.mu.Lock()
	defer h.mu.Unlock()
	if ttl := h.Cfg.StreamRetention; ttl > 0 && h.bodies[name] == nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		if err := h.Redis.PExpire(ctx, x.body.Cfg.Stream, ttl).Err(); err != nil {
			h.Errors.Add(1)
			h.Log.Warn("host: its stream's expiry not set", "body", name, "stream", x.body.Cfg.Stream, "err", err.Error())
		}
		cancel()
	}
	return true
}

// Body is the body called name here, or nil.
func (h *Host) Body(name string) *Body {
	if x := h.get(name); x != nil {
		return x.body
	}
	return nil
}

func (h *Host) get(name string) *hosted {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.bodies[name]
}

// List is every body here, by name.
func (h *Host) List() []Listed {
	h.mu.Lock()
	out := make([]Listed, 0, len(h.bodies))
	for name, x := range h.bodies {
		out = append(out, listed(name, x))
	}
	h.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func listed(name string, x *hosted) Listed {
	at := "/bodies/" + name
	return Listed{Name: name, ID: x.body.Cfg.ID.String(), Spec: x.spec, Body: at, MCP: at + "/mcp", Events: at + "/events", Organs: at + "/organs"}
}

// owner is the body whose session an entry is about, or nil.
func (h *Host) owner(stream, subject string) *Body {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, x := range h.bodies {
		if x.body.owns(stream, subject) {
			return x.body
		}
	}
	return nil
}

// read takes what is new on the senses' and speaking's streams until ctx
// ends, hands each entry to the body whose session it is about, and
// acknowledges it.
func (h *Host) read(ctx context.Context, streams []string) {
	if len(streams) == 0 {
		return
	}
	args := make([]string, 0, 2*len(streams))
	args = append(args, streams...)
	for range streams {
		args = append(args, ">")
	}
	for ctx.Err() == nil {
		res, err := h.Redis.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group: h.Cfg.Group, Consumer: "body", Streams: args, Count: 64, Block: time.Second,
		}).Result()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			h.Errors.Add(1)
			h.Log.Warn("streams: read failed, trying again", "err", err.Error())
			if strings.HasPrefix(err.Error(), "NOGROUP") {
				_ = ensureGroups(ctx, h.Redis, streams, h.Cfg.Group)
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
				subject, _ := msg.Values["ce_subject"].(string)
				if b := h.owner(st.Stream, subject); b != nil {
					b.take(ctx, st.Stream, msg.Values)
				} else if st.Stream != SpeechStream {
					h.Foreign.Add(1)
				}
				actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
				if err := h.Redis.XAck(actx, st.Stream, h.Cfg.Group, msg.ID).Err(); err != nil {
					h.Errors.Add(1)
					h.Log.Warn("streams: ack failed", "stream", st.Stream, "entry", msg.ID, "err", err.Error())
				}
				cancel()
			}
		}
	}
}

// Handler serves the host's walls (CONTRACT §2.3–2.6): the bodies' API, each
// body under /bodies/{name}/, GET /health; and for a default body, /mcp and
// GET /body as a body run alone.
func (h *Host) Handler() *http.ServeMux {
	mux := http.NewServeMux()
	writeJSON := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	notHere := func(w http.ResponseWriter) { http.Error(w, "not_found: no such body here", http.StatusNotFound) }

	mux.HandleFunc("PUT /bodies/{name}", func(w http.ResponseWriter, r *http.Request) {
		var spec Spec
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&spec); err != nil {
			http.Error(w, "bad_spec: "+err.Error(), http.StatusBadRequest)
			return
		}
		l, created, err := h.Put(r.PathValue("name"), spec)
		switch {
		case errors.Is(err, ErrSpec):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case err != nil:
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
		case created:
			writeJSON(w, http.StatusCreated, l)
		default:
			writeJSON(w, http.StatusOK, l)
		}
	})
	mux.HandleFunc("GET /bodies", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, h.List()) })
	mux.HandleFunc("GET /bodies/{name}", func(w http.ResponseWriter, r *http.Request) {
		if b := h.Body(r.PathValue("name")); b != nil {
			writeJSON(w, http.StatusOK, b.Self())
			return
		}
		notHere(w)
	})
	mux.HandleFunc("DELETE /bodies/{name}", func(w http.ResponseWriter, r *http.Request) {
		if h.Delete(r.PathValue("name")) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		notHere(w)
	})
	mux.HandleFunc("/bodies/{name}/mcp", func(w http.ResponseWriter, r *http.Request) {
		if x := h.get(r.PathValue("name")); x != nil {
			x.mcp.ServeHTTP(w, r)
			return
		}
		notHere(w)
	})
	mux.HandleFunc("GET /bodies/{name}/events", func(w http.ResponseWriter, r *http.Request) {
		if b := h.Body(r.PathValue("name")); b != nil {
			b.serveEvents(w, r)
			return
		}
		notHere(w)
	})
	mux.HandleFunc("GET /bodies/{name}/organs", func(w http.ResponseWriter, r *http.Request) {
		if b := h.Body(r.PathValue("name")); b != nil {
			writeJSON(w, http.StatusOK, b.Organs())
			return
		}
		notHere(w)
	})
	mux.HandleFunc("GET /bodies/{name}/tools", func(w http.ResponseWriter, r *http.Request) {
		if b := h.Body(r.PathValue("name")); b != nil {
			writeJSON(w, http.StatusOK, b.Tools())
			return
		}
		notHere(w)
	})
	mux.HandleFunc("PUT /bodies/{name}/tools", func(w http.ResponseWriter, r *http.Request) {
		b := h.Body(r.PathValue("name"))
		if b == nil {
			notHere(w)
			return
		}
		var in ToolFilter
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			http.Error(w, "bad_argument: "+err.Error(), http.StatusBadRequest)
			return
		}
		if err := b.SetTools(in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, in)
	})
	for _, kind := range []string{"ear", "eye", "mouth"} {
		mux.HandleFunc("PUT /bodies/{name}/"+kind, func(w http.ResponseWriter, r *http.Request) {
			b := h.Body(r.PathValue("name"))
			if b == nil {
				notHere(w)
				return
			}
			var in struct {
				Open *bool `json:"open"`
			}
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&in); err != nil || in.Open == nil {
				http.Error(w, `bad_argument: {"open": true|false}`, http.StatusBadRequest)
				return
			}
			if _, err := b.SetOpen(r.Context(), kind, *in.Open); err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			writeJSON(w, http.StatusOK, b.Organ(kind).view())
		})
	}
	for _, kind := range []string{"ear", "eye"} {
		mux.HandleFunc("POST /bodies/{name}/"+kind+"/in", func(w http.ResponseWriter, r *http.Request) {
			b := h.Body(r.PathValue("name"))
			if b == nil {
				notHere(w)
				return
			}
			raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<20))
			if err != nil {
				http.Error(w, "too_large: "+err.Error(), http.StatusRequestEntityTooLarge)
				return
			}
			code, out, err := b.ReadyIn(r.Context(), kind, r.Header.Get("Content-Type"), raw)
			if err != nil {
				http.Error(w, "sense: "+err.Error(), http.StatusBadGateway)
				return
			}
			w.WriteHeader(code)
			_, _ = w.Write(out)
		})
	}
	mux.HandleFunc("PUT /bodies/{name}/mouth/targets/{id}", func(w http.ResponseWriter, r *http.Request) {
		b := h.Body(r.PathValue("name"))
		if b == nil {
			notHere(w)
			return
		}
		var in struct {
			To string `json:"to"`
			In string `json:"in"`
			As string `json:"as"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			http.Error(w, "bad_argument: "+err.Error(), http.StatusBadRequest)
			return
		}
		created, err := b.Pair(r.Context(), r.PathValue("id"), in.To, in.In, in.As)
		switch {
		case err != nil && strings.HasPrefix(err.Error(), "not_found"):
			http.Error(w, err.Error(), http.StatusNotFound)
		case err != nil:
			http.Error(w, err.Error(), http.StatusBadRequest)
		case created:
			writeJSON(w, http.StatusCreated, b.Organ("mouth").view())
		default:
			writeJSON(w, http.StatusOK, b.Organ("mouth").view())
		}
	})
	mux.HandleFunc("DELETE /bodies/{name}/mouth/targets/{id}", func(w http.ResponseWriter, r *http.Request) {
		b := h.Body(r.PathValue("name"))
		if b == nil || !b.Unpair(r.Context(), r.PathValue("id")) {
			http.Error(w, "not_found: no such body or target here", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	for _, kind := range []string{"ear", "eye"} {
		mux.HandleFunc("PUT /bodies/{name}/"+kind+"/taps/{id}", func(w http.ResponseWriter, r *http.Request) {
			b := h.Body(r.PathValue("name"))
			if b == nil {
				notHere(w)
				return
			}
			var in struct {
				To string `json:"to"`
				In string `json:"in"`
			}
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&in); err != nil {
				http.Error(w, "bad_argument: "+err.Error(), http.StatusBadRequest)
				return
			}
			created, err := b.Tap(r.Context(), kind, r.PathValue("id"), in.To, in.In)
			switch {
			case err != nil && strings.HasPrefix(err.Error(), "not_found"):
				http.Error(w, err.Error(), http.StatusNotFound)
			case err != nil:
				http.Error(w, err.Error(), http.StatusBadRequest)
			case created:
				writeJSON(w, http.StatusCreated, b.Organ(kind).view())
			default:
				writeJSON(w, http.StatusOK, b.Organ(kind).view())
			}
		})
		mux.HandleFunc("DELETE /bodies/{name}/"+kind+"/taps/{id}", func(w http.ResponseWriter, r *http.Request) {
			b := h.Body(r.PathValue("name"))
			if b == nil || !b.Untap(r.Context(), kind, r.PathValue("id")) {
				http.Error(w, "not_found: no such body or tap here", http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}
	// What the body holds (CONTRACT §2.8).
	held := func(pattern string, do func(b *Body, r *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			b := h.Body(r.PathValue("name"))
			if b == nil {
				notHere(w)
				return
			}
			err := do(b, r)
			switch {
			case err == nil:
				w.WriteHeader(http.StatusNoContent)
			case errors.Is(err, ErrFull):
				http.Error(w, "The hands of "+b.Cfg.Name+" are full.", http.StatusConflict)
			case strings.HasPrefix(err.Error(), "no_space"), strings.HasPrefix(err.Error(), "space_knows"):
				http.Error(w, err.Error(), http.StatusConflict)
			case strings.HasPrefix(err.Error(), "bad_argument"):
				http.Error(w, err.Error(), http.StatusBadRequest)
			case strings.HasPrefix(err.Error(), "not_found"):
				http.Error(w, err.Error(), http.StatusNotFound)
			default:
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
			}
		})
	}
	read := func(r *http.Request, in any) error {
		dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err := dec.Decode(in); err != nil {
			return fmt.Errorf("bad_argument: %v", err)
		}
		return nil
	}
	readAny := func(r *http.Request, in any) error {
		if r.ContentLength == 0 {
			return nil
		}
		return read(r, in)
	}
	const sleeps = "asleep: it sleeps, and is seen asleep until it wakes"
	held("POST /bodies/{name}/held", func(b *Body, r *http.Request) error {
		if b.Cfg.SpaceURL == "" {
			return errors.New("no_space: there is no space to ask: tell it what it holds")
		}
		b.Told(r.Context())
		return nil
	})
	// Where there is a space it alone knows, and nobody else tells.
	tells := func(pattern string, do func(b *Body, r *http.Request) error) {
		held(pattern, func(b *Body, r *http.Request) error {
			if b.Cfg.SpaceURL != "" {
				return errors.New("space_knows: what it holds is asked of space: move the thing there")
			}
			return do(b, r)
		})
	}
	tells("PUT /bodies/{name}/held/{thing}", func(b *Body, r *http.Request) error {
		var g Given
		if err := read(r, &g); err != nil {
			return err
		}
		g.ID = r.PathValue("thing")
		_, err := b.Put(g)
		return err
	})
	tells("DELETE /bodies/{name}/held/{thing}", func(b *Body, r *http.Request) error {
		if !b.Take(r.PathValue("thing")) {
			return errors.New("not_found: it holds no such thing")
		}
		return nil
	})
	tells("PUT /bodies/{name}/held", func(b *Body, r *http.Request) error {
		var in struct {
			Things []Given `json:"things"`
		}
		if err := read(r, &in); err != nil {
			return err
		}
		return b.PutAll(in.Things)
	})
	tells("DELETE /bodies/{name}/held", func(b *Body, _ *http.Request) error {
		b.Untell()
		return nil
	})
	// What the body is doing, said by whoever runs the host (CONTRACT §2.9).
	mux.HandleFunc("PUT /bodies/{name}/state", func(w http.ResponseWriter, r *http.Request) {
		b := h.Body(r.PathValue("name"))
		if b == nil {
			notHere(w)
			return
		}
		var in struct {
			Text string `json:"text"`
		}
		err := read(r, &in)
		if err == nil {
			in.Text, err = CheckState(in.Text)
		}
		if err == nil && in.Text == "" {
			err = errors.New(`bad_argument: {"text": what the body is doing}; DELETE clears it`)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s, err := b.SetState(r.Context(), in.Text)
		if err != nil {
			http.Error(w, sleeps, http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, s)
	})
	mux.HandleFunc("DELETE /bodies/{name}/state", func(w http.ResponseWriter, r *http.Request) {
		b := h.Body(r.PathValue("name"))
		if b == nil {
			notHere(w)
			return
		}
		if _, err := b.SetState(r.Context(), ""); err != nil {
			http.Error(w, sleeps, http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// Sleep, by whoever runs the host (CONTRACT §2.10); an empty body is {}.
	mux.HandleFunc("POST /bodies/{name}/sleep", func(w http.ResponseWriter, r *http.Request) {
		b := h.Body(r.PathValue("name"))
		if b == nil {
			notHere(w)
			return
		}
		var in struct {
			Text string `json:"text"`
		}
		err := readAny(r, &in)
		if err == nil {
			in.Text, err = CheckSleep(in.Text)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, b.FallAsleep(r.Context(), in.Text, byHost))
	})
	mux.HandleFunc("POST /bodies/{name}/wake", func(w http.ResponseWriter, r *http.Request) {
		b := h.Body(r.PathValue("name"))
		if b == nil {
			notHere(w)
			return
		}
		var in struct {
			Why string `json:"why"`
		}
		err := readAny(r, &in)
		if err == nil {
			in.Why, err = CheckState(in.Why)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		b.Wake(r.Context(), waking{by: byHost, why: in.Why})
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		bodies := map[string]map[string]any{}
		for _, l := range h.List() {
			if b := h.Body(l.Name); b != nil {
				counts := map[string]any{}
				for k, v := range b.Counts.Snapshot() {
					counts[k] = v
				}
				counts["organs"] = b.Organs()
				counts["held"] = b.HeldThings()
				bodies[l.Name] = counts
			}
		}
		out := map[string]any{"status": "ok", "version": Version, "bodies": bodies,
			"foreign": h.Foreign.Load(), "errors": h.Errors.Load()}
		if b := h.Body(h.Default); b != nil {
			counts := b.Counts.Snapshot()
			counts["foreign"] = h.Foreign.Load()
			counts["errors"] += h.Errors.Load()
			out["self"], out["counts"] = b.Self(), counts
		}
		writeJSON(w, http.StatusOK, out)
	})
	if h.Default != "" {
		mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
			if x := h.get(h.Default); x != nil {
				x.mcp.ServeHTTP(w, r)
				return
			}
			notHere(w)
		})
		mux.HandleFunc("GET /body", func(w http.ResponseWriter, _ *http.Request) {
			if b := h.Body(h.Default); b != nil {
				writeJSON(w, http.StatusOK, b.Self())
				return
			}
			notHere(w)
		})
	}
	return mux
}
