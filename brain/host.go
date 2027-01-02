package brain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
)

// HostConfig is what a host of brains has for all of them: where memory
// and frames are, and the defaults a spec does not name.
type HostConfig struct {
	ThreadsURL, ArtifactURL string
	// Prompt is the system prompt of a brain whose spec names none.
	Prompt string
	// ModelTimeout bounds one thought of a policy that names no timeout.
	ModelTimeout time.Duration
	// StreamRetention is how long a brain's own stream outlives its letting
	// go (BRAIN_STREAM_RETENTION); 0 keeps it for ever.
	StreamRetention time.Duration
}

// PolicySpec is who answers a brain's thoughts (CONTRACT §2.7): a model at
// an OpenAI chat door. Timeout is a duration ("90s"); empty: the host's.
type PolicySpec struct {
	ModelURL string `json:"model_url"`
	Model    string `json:"model"`
	Key      string `json:"key,omitempty"`
	Timeout  string `json:"timeout,omitempty"`
	// Reframe: a thought in flight is withdrawn and framed anew when new
	// percepts are due (CONTRACT §2.7).
	Reframe bool `json:"reframe,omitempty"`
	// Images: whether the model takes pictures (CONTRACT §2.3). Absent: the
	// router is asked, once, when the policy is set.
	Images *bool `json:"images,omitempty"`
	// Seat: the policy is a person at a seat: reframe is next for it, and
	// interrupt stops acts only (CONTRACT §3, Attention).
	Seat bool `json:"seat,omitempty"`
	// Stream: the completion is streamed, and speak_aloud's words are handed
	// to the body while the model writes them (CONTRACT §2.3, UNIT-243). A
	// seat never streams.
	Stream bool `json:"stream,omitempty"`
	// ActsInRow is the spec's acts_in_row for this policy, over it, changed
	// alive as the policy is (CONTRACT §2.5); absent: the spec's.
	ActsInRow *int `json:"acts_in_row,omitempty"`
	// Realtime: the person at the seat lives there as it goes (CONTRACT §2.9);
	// it says Seat too.
	Realtime bool `json:"realtime,omitempty"`
}

// PolicyView is a policy as the host answers it: its key left out, images
// as resolved and how (CONTRACT §2.7).
type PolicyView struct {
	PolicySpec
	ImagesBy string `json:"images_by,omitempty"`
}

// Spec is what PUT /brains/{name} says a brain is (CONTRACT §2.7). The
// knobs take the env's syntax; an empty one is the default.
type Spec struct {
	// Subject is the character's subject id: its memory is found by it.
	// Empty: derived from the name.
	Subject string `json:"subject,omitempty"`
	// Body is the body's URL (/bodies/<name> on a body host): its MCP is
	// Body + "/mcp", its stream body_<name>_events. Empty: it only thinks.
	Body string `json:"body,omitempty"`
	// Senses are the streams to read; empty: the body's stream.
	Senses []string `json:"senses,omitempty"`
	Thread string   `json:"thread,omitempty"`
	// Self is who the mind is (a name, what it looks like, its language):
	// put before the prompt, which says how a mind works.
	Self   string `json:"self,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	// Timezone is the zone percepts are written in, an IANA name; empty:
	// UTC. Changed alone, as the policy is (SetZone).
	Timezone string `json:"timezone,omitempty"`
	// Form is how a percept is written to the model (CONTRACT §2.3).
	Form *FormSpec `json:"form,omitempty"`
	Gate string    `json:"gate,omitempty"`
	Tick string    `json:"tick,omitempty"`
	// Attention is each channel's level, "hearing.speech:reframe,door:interrupt";
	// Backchannel what the judge takes for one (CONTRACT §3, Attention).
	Attention   string           `json:"attention,omitempty"`
	Backchannel *BackchannelSpec `json:"backchannel,omitempty"`
	Keep        string           `json:"keep,omitempty"`
	Senders     string           `json:"senders,omitempty"`
	BufferMax   int              `json:"buffer_max,omitempty"`
	// TellMissed: a thought is told how many percepts were let go unthought
	// before those it has (CONTRACT §2.3).
	TellMissed bool   `json:"tell_missed,omitempty"`
	Settle     string `json:"settle,omitempty"`
	MaxWait    string `json:"max_wait,omitempty"`
	Bind       string `json:"bind,omitempty"`
	Recall     *int   `json:"recall,omitempty"`
	// RecallLow is what a cut leaves of recall entries, the window standing
	// still between cuts (CONTRACT §2.3); 0: it slides.
	RecallLow  int    `json:"recall_low,omitempty"`
	ActTimeout string `json:"act_timeout,omitempty"`
	// ActsInRow is how many acts it may do with nothing new perceived in
	// between (CONTRACT §2.5); 0 or 1: an act's answer starts no thought.
	ActsInRow int         `json:"acts_in_row,omitempty"`
	Policy    *PolicySpec `json:"policy,omitempty"`
}

// ErrSpec is a spec the host refuses (400).
var ErrSpec = errors.New("bad_spec")

// Built is a brain as its spec makes it, before it runs.
type Built struct {
	Cfg     Config
	Senses  []string
	Group   string
	BodyMCP string
	Thread  string
	Policy  *Policy
	Zone    *time.Location
}

// Listed is a brain as GET /brains and PUT /brains/{name} answer it, its
// policy's key left out.
type Listed struct {
	Name     string      `json:"name"`
	Subject  string      `json:"subject"`
	Spec     Spec        `json:"spec"`
	Policy   *PolicyView `json:"policy"`
	Buffered int         `json:"buffered"`
	Counts   any         `json:"counts,omitempty"`
}

type hostedBrain struct {
	mind    *Mind
	streams Streams // what it reads, by its group
	body    *Body
	spec    Spec // without its policy and time zone
	policy  *PolicySpec
	zone    string
	counts  *Counts
	cancel  context.CancelFunc
	done    chan struct{}
}

// Host carries many brains in one process (CONTRACT §2.7): made, changed and
// removed through PUT and DELETE, kept nowhere. Each reads its own streams
// with a group of its own, brain_<name>.
type Host struct {
	Cfg   HostConfig
	Redis *redis.Client
	Log   *slog.Logger
	// Default is the brain made from the env, whose counts GET /health
	// reports at its top, as a brain run alone always did.
	Default string
	// Overrides adjust the default brain after its spec is built (the env's
	// BRAIN_BODY as an MCP URL, BRAIN_GROUP).
	Overrides func(*Built)

	mu     sync.Mutex
	brains map[string]*hostedBrain
	ctx    context.Context
}

// NewHost builds a host of brains; Run brings it to life.
func NewHost(cfg HostConfig, rdb *redis.Client, log *slog.Logger) *Host {
	if cfg.Prompt == "" {
		cfg.Prompt = DefaultPrompt
	}
	if cfg.ModelTimeout <= 0 {
		cfg.ModelTimeout = DefaultModelTimeout
	}
	if cfg.ThreadsURL == "" {
		cfg.ThreadsURL = DefaultThreadsURL
	}
	if cfg.ArtifactURL == "" {
		cfg.ArtifactURL = DefaultArtifactURL
	}
	return &Host{Cfg: cfg, Redis: rdb, Log: log, brains: map[string]*hostedBrain{}}
}

// Start lets the host take brains, living as long as ctx; Stop lets them go.
func (h *Host) Start(ctx context.Context) {
	h.mu.Lock()
	h.ctx = ctx
	h.mu.Unlock()
}

// Stop lets every brain go.
func (h *Host) Stop() {
	h.mu.Lock()
	all := h.brains
	h.brains = map[string]*hostedBrain{}
	h.mu.Unlock()
	for _, x := range all {
		x.cancel()
	}
	for _, x := range all {
		<-x.done
	}
}

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// CheckName: a brain's name goes into its group's name.
func CheckName(name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("%q: a name is lower-case letters, digits, '_' and '-', at most 63", name)
	}
	return nil
}

func dur(s string, def time.Duration, what string) (time.Duration, error) {
	if s == "" {
		return def, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%w: %s: %q is not a positive duration", ErrSpec, what, s)
	}
	return d, nil
}

// BuildPolicy reads a policy spec; nil stays nil (nobody answers).
func BuildPolicy(p *PolicySpec) (*Policy, error) {
	if p == nil {
		return nil, nil
	}
	u, err := url.Parse(p.ModelURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%w: policy: model_url %q is not an http(s) URL", ErrSpec, p.ModelURL)
	}
	if strings.TrimSpace(p.Model) == "" {
		return nil, fmt.Errorf("%w: policy: model is empty", ErrSpec)
	}
	timeout, err := dur(p.Timeout, 0, "policy: timeout")
	if err != nil {
		return nil, err
	}
	pol := &Policy{Model: Model{URL: p.ModelURL, Key: p.Key, Name: p.Model, Client: &http.Client{}}, Timeout: timeout, Reframe: p.Reframe,
		Seat: p.Seat || p.Realtime, Realtime: p.Realtime, Stream: p.Stream && !p.Seat && !p.Realtime}
	if p.ActsInRow != nil {
		if *p.ActsInRow < 0 {
			return nil, fmt.Errorf("%w: policy: acts_in_row is negative", ErrSpec)
		}
		n := *p.ActsInRow
		pol.ActsInRow = &n
	}
	if p.Images != nil {
		pol.Images, pol.ImagesBy = *p.Images, "policy"
	}
	return pol, nil
}

// rowFits: an act's answer reaches the model by recall, its call and it.
func rowFits(acts int, w Window) error {
	if acts > 1 && w.least() < 2 {
		return fmt.Errorf("%w: acts_in_row wants a recall (and recall_low) of 2 at least", ErrSpec)
	}
	return nil
}

// visionTimeout bounds asking the router whether a model takes pictures.
const visionTimeout = 5 * time.Second

// ResolveImages decides, for a policy whose spec does not say, whether its
// model takes pictures, by asking its door (Model.Vision); unknown is no.
// Logged once, as it was decided. A policy that says, or nil, is left.
func ResolveImages(ctx context.Context, pol *Policy, log *slog.Logger) {
	if pol == nil {
		return
	}
	if pol.ImagesBy == "" {
		ctx, cancel := context.WithTimeout(ctx, visionTimeout)
		sees, known, err := pol.Model.Vision(ctx)
		cancel()
		pol.Images, pol.ImagesBy = sees, "router"
		if !known {
			pol.Images, pol.ImagesBy = false, "router: unknown"
		}
		if err != nil {
			log = log.With("err", err.Error())
		}
	}
	log.Info(fmt.Sprintf("images: %t (%s)", pol.Images, pol.ImagesBy), "model", pol.Model.Name,
		"images", pol.Images, "images_by", pol.ImagesBy)
}

// bodyName is the body's name in a URL …/bodies/<name>, or "".
func bodyName(u string) string {
	if i := strings.LastIndex(u, "/bodies/"); i >= 0 {
		if name := u[i+len("/bodies/"):]; CheckName(name) == nil {
			return name
		}
	}
	return ""
}

// Build reads a spec into a brain, or refuses it.
func (h *Host) Build(name string, spec Spec) (Built, error) {
	var b Built
	if err := CheckName(name); err != nil {
		return b, fmt.Errorf("%w: name: %v", ErrSpec, err)
	}
	cfg := Config{Prompt: h.Cfg.Prompt, ModelTimeout: h.Cfg.ModelTimeout, Self: DerivedSubject(name)}
	if spec.Subject != "" {
		id, err := uuid.Parse(spec.Subject)
		if err != nil || id == uuid.Nil {
			return b, fmt.Errorf("%w: subject %q is not a uuid", ErrSpec, spec.Subject)
		}
		cfg.Self = id
	}
	if spec.Prompt != "" {
		cfg.Prompt = spec.Prompt
	}
	// Who the mind is comes first, then how a mind works (UNIT-133): an
	// application names its character without copying the unit's prompt.
	if self := strings.TrimSpace(spec.Self); self != "" {
		cfg.Prompt = self + "\n\n" + cfg.Prompt
	}
	var err error
	if cfg.Closed, err = ParseGate(spec.Gate); err != nil {
		return b, fmt.Errorf("%w: gate: %v", ErrSpec, err)
	}
	if cfg.Quiet, err = ParseTick(spec.Tick); err != nil {
		return b, fmt.Errorf("%w: tick: %v", ErrSpec, err)
	}
	if cfg.Attention, err = ParseAttention(spec.Attention); err != nil {
		return b, fmt.Errorf("%w: attention: %v", ErrSpec, err)
	}
	if cfg.Backchannel, err = BuildBackchannel(spec.Backchannel); err != nil {
		return b, fmt.Errorf("%w: backchannel: %v", ErrSpec, err)
	}
	if cfg.Keep, cfg.KeepDefault, err = ParseKeep(spec.Keep, DefaultKeep); err != nil {
		return b, fmt.Errorf("%w: keep: %v", ErrSpec, err)
	}
	if cfg.Senders, err = ParseSenders(spec.Senders); err != nil {
		return b, fmt.Errorf("%w: senders: %v", ErrSpec, err)
	}
	cfg.BufferMax = DefaultBufferMax
	if spec.BufferMax < 0 {
		return b, fmt.Errorf("%w: buffer_max is negative", ErrSpec)
	} else if spec.BufferMax > 0 {
		cfg.BufferMax = spec.BufferMax
	}
	cfg.TellMissed = spec.TellMissed
	cfg.Recall = DefaultRecall
	if spec.Recall != nil {
		if *spec.Recall < 0 || *spec.Recall > 1000 {
			return b, fmt.Errorf("%w: recall is 0 to 1000, threads' page", ErrSpec)
		}
		cfg.Recall = *spec.Recall
	}
	if spec.RecallLow < 0 || spec.RecallLow > cfg.Recall {
		return b, fmt.Errorf("%w: recall_low is 0 to recall (%d)", ErrSpec, cfg.Recall)
	}
	cfg.RecallLow = spec.RecallLow
	if spec.ActsInRow < 0 {
		return b, fmt.Errorf("%w: acts_in_row is negative", ErrSpec)
	} else if err := rowFits(spec.ActsInRow, cfg.Window()); err != nil {
		return b, err
	}
	cfg.ActsInRow = spec.ActsInRow
	if cfg.Settle, err = dur(spec.Settle, DefaultSettle, "settle"); err != nil {
		return b, err
	}
	if cfg.MaxWait, err = dur(spec.MaxWait, DefaultMaxWait, "max_wait"); err != nil {
		return b, err
	}
	if cfg.Bind, err = dur(spec.Bind, DefaultBind, "bind"); err != nil {
		return b, err
	}
	if cfg.ActTimeout, err = dur(spec.ActTimeout, DefaultActTimeout, "act_timeout"); err != nil {
		return b, err
	}
	if spec.Thread != "" {
		if _, err := uuid.Parse(spec.Thread); err != nil {
			return b, fmt.Errorf("%w: thread %q is not a uuid", ErrSpec, spec.Thread)
		}
	}
	if b.Zone, err = LoadZone(spec.Timezone); err != nil {
		return b, err
	}
	if cfg.Form, err = BuildForm(spec.Form); err != nil {
		return b, fmt.Errorf("%w: form: %v", ErrSpec, err)
	}
	b.Senses = spec.Senses
	if spec.Body != "" {
		base := strings.TrimRight(spec.Body, "/")
		u, err := url.Parse(base)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return b, fmt.Errorf("%w: body %q is not an http(s) URL", ErrSpec, spec.Body)
		}
		b.BodyMCP = base + "/mcp"
		if len(b.Senses) == 0 {
			if n := bodyName(base); n != "" {
				b.Senses = []string{"body_" + n + "_events"}
			}
		}
	}
	if len(b.Senses) == 0 {
		return b, fmt.Errorf("%w: senses: none named, and no body at …/bodies/<name> to read", ErrSpec)
	}
	if b.Policy, err = BuildPolicy(spec.Policy); err != nil {
		return b, err
	}
	if b.Policy != nil && b.Policy.ActsInRow != nil {
		if err := rowFits(*b.Policy.ActsInRow, cfg.Window()); err != nil {
			return b, fmt.Errorf("policy: %w", err)
		}
	}
	b.Cfg, b.Group, b.Thread = cfg, "brain_"+name, spec.Thread
	if h.Overrides != nil && name == h.Default {
		h.Overrides(&b)
	}
	return b, nil
}

// Put makes the brain name as spec says. A spec that differs only in its
// policy or its time zone changes those and nothing else; another one lets the brain go
// and makes it anew (its memory found again by its subject, its group
// resumed). created: there was none.
func (h *Host) Put(ctx context.Context, name string, spec Spec) (Listed, bool, error) {
	b, err := h.Build(name, spec)
	if err != nil {
		return Listed{}, false, err
	}
	policy := spec.Policy
	spec.Policy = nil
	zone := spec.Timezone
	spec.Timezone = ""
	// Whether the model takes pictures is asked once per policy: a policy
	// the brain has already keeps its answer; another is asked before the
	// host is locked, the router being slow to say.
	kept := false
	h.mu.Lock()
	if old := h.brains[name]; old != nil && b.Policy != nil && reflect.DeepEqual(old.policy, policy) {
		if had := old.mind.Policy(); had != nil {
			b.Policy.Images, b.Policy.ImagesBy, kept = had.Images, had.ImagesBy, true
		}
	}
	h.mu.Unlock()
	if !kept {
		ResolveImages(ctx, b.Policy, h.Log.With("brain", name))
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ctx == nil {
		return Listed{}, false, errors.New("the host is not running")
	}
	old := h.brains[name]
	if old != nil && reflect.DeepEqual(old.spec, spec) {
		old.setZone(zone, b.Zone) // first: a thought of the new policy is in it
		old.mind.SetPolicy(b.Policy)
		old.policy = policy
		return h.listed(name, old, false), false, nil
	}
	streams := Streams{Client: h.Redis, Names: b.Senses, Group: b.Group, Consumer: "brain"}
	if err := streams.Ensure(ctx); err != nil {
		return Listed{}, false, err
	}
	if old != nil {
		old.cancel()
		<-old.done
		h.Log.Info("host: a brain made anew", "brain", name)
	}
	x := h.start(name, b, streams)
	x.spec, x.policy, x.zone = spec, policy, zone
	h.brains[name] = x
	if old == nil {
		h.Log.Info("host: a brain made", "brain", name, "subject", b.Cfg.Self.String(), "senses", b.Senses,
			"body", b.BodyMCP, "policy", b.Policy != nil)
	}
	return h.listed(name, x, false), old == nil, nil
}

func (h *Host) start(name string, b Built, streams Streams) *hostedBrain {
	log := h.Log.With("brain", name)
	client := &http.Client{Timeout: 30 * time.Second}
	counts := &Counts{}
	x := &hostedBrain{counts: counts, streams: streams, done: make(chan struct{})}
	// Made (again) under this name: its own stream lives as long as it does
	// (a retention set when one of the name was let go is taken off).
	if h.Redis != nil {
		pctx, cancel := context.WithTimeout(h.ctx, 2*time.Second)
		if err := h.Redis.Persist(pctx, StreamFor(name)).Err(); err != nil {
			log.Warn("host: the brain's stream kept with its retention", "stream", StreamFor(name), "err", err.Error())
		}
		cancel()
	}
	// An act may take as long as the body takes to do it: the act's own
	// timeout bounds it, not the client's.
	if b.BodyMCP != "" {
		x.body = &Body{URL: b.BodyMCP, HTTP: &http.Client{}}
	}
	memory := &Memory{URL: h.Cfg.ThreadsURL, Client: client, Self: b.Cfg.Self, Thread: b.Thread}
	x.mind = &Mind{Cfg: b.Cfg, Store: Store{URL: h.Cfg.ArtifactURL, Client: client}, Memory: memory,
		Body: x.body, Counts: counts, Log: log}
	ledger := NewLedger(streams.Client, streams.Group, log)
	streams.Ledger, x.mind.Acks = ledger, ledger
	if h.Redis != nil {
		x.mind.Events = Outbox{Client: h.Redis, Stream: StreamFor(name), Source: SourceFor(name)}
	}
	x.mind.SetZone(b.Zone)
	x.mind.SetPolicy(b.Policy)
	ctx, cancel := context.WithCancel(h.ctx)
	x.cancel = cancel
	events := make(chan Event, 64)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if id, opened, err := memory.Resolve(ctx); err != nil {
			log.Warn("memory: no thread yet, trying again at each thought", "err", err.Error())
		} else {
			log.Info("memory: thread", "thread", id, "opened", opened)
		}
		streams.Run(ctx, events, counts, log)
	}()
	go func() { defer wg.Done(); x.mind.Run(ctx, events) }()
	acking, acked := context.WithCancel(context.Background())
	go ledger.Run(acking)
	go func() {
		wg.Wait()
		acked()
		if err := ledger.flushSoon(acking); err != nil {
			log.Warn("streams: not all acknowledged, what was done with comes again", "err", err.Error())
		}
		if x.body != nil {
			x.body.Close()
		}
		close(x.done)
	}()
	return x
}

// SetPolicy changes the brain's policy alone; nil: nobody answers. false:
// there is no such brain.
func (h *Host) SetPolicy(ctx context.Context, name string, p *PolicySpec) (Listed, bool, error) {
	policy, err := BuildPolicy(p)
	if err != nil {
		return Listed{}, true, err
	}
	h.mu.Lock()
	known := h.brains[name]
	h.mu.Unlock()
	if known == nil {
		return Listed{}, false, nil
	}
	if policy != nil && policy.ActsInRow != nil {
		if err := rowFits(*policy.ActsInRow, known.mind.Cfg.Window()); err != nil {
			return Listed{}, true, fmt.Errorf("policy: %w", err)
		}
	}
	ResolveImages(ctx, policy, h.Log.With("brain", name))
	h.mu.Lock()
	defer h.mu.Unlock()
	x := h.brains[name]
	if x == nil {
		return Listed{}, false, nil
	}
	x.mind.SetPolicy(policy)
	x.policy = p
	h.Log.Info("host: policy changed", "brain", name, "model", modelOf(p))
	return h.listed(name, x, false), true, nil
}

// SetZone changes the brain's time zone alone, an IANA name; "": UTC. false:
// there is no such brain.
func (h *Host) SetZone(name, zone string) (Listed, bool, error) {
	loc, err := LoadZone(zone)
	if err != nil {
		return Listed{}, true, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	x := h.brains[name]
	if x == nil {
		return Listed{}, false, nil
	}
	x.setZone(zone, loc)
	h.Log.Info("host: time zone changed", "brain", name, "timezone", zone)
	return h.listed(name, x, false), true, nil
}

func (x *hostedBrain) setZone(name string, loc *time.Location) {
	x.zone = name
	x.mind.SetZone(loc)
}

func modelOf(p *PolicySpec) string {
	if p == nil {
		return ""
	}
	return p.Model
}

// Delete lets the brain go: its reading stops, its thought in flight ends,
// its consumer group is destroyed on each stream it read (nobody else reads
// through it), and its own stream expires after StreamRetention — a judge or
// a replay reads it after the brain is gone. The env's brain keeps both: it
// is made again from the env at the next start and resumes. false: there
// was none.
func (h *Host) Delete(ctx context.Context, name string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	x := h.brains[name]
	delete(h.brains, name)
	if x == nil {
		return false
	}
	x.cancel()
	<-x.done
	if name == h.Default || h.Redis == nil {
		h.Log.Info("host: a brain let go", "brain", name)
		return true
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var destroyed []string
	for _, stream := range x.streams.Names {
		if err := h.Redis.XGroupDestroy(ctx, stream, x.streams.Group).Err(); err != nil {
			h.Log.Warn("host: a let-go brain's group not destroyed", "brain", name, "stream", stream,
				"group", x.streams.Group, "err", err.Error())
			continue
		}
		destroyed = append(destroyed, stream)
	}
	own, retention := StreamFor(name), "forever"
	if h.Cfg.StreamRetention > 0 {
		retention = h.Cfg.StreamRetention.String()
		if err := h.Redis.PExpire(ctx, own, h.Cfg.StreamRetention).Err(); err != nil {
			h.Log.Warn("host: a let-go brain's stream kept for ever", "brain", name, "stream", own, "err", err.Error())
			retention = "forever"
		}
	}
	h.Log.Info("host: a brain let go", "brain", name, "groups_destroyed", destroyed, "group", x.streams.Group,
		"stream", own, "retention", retention)
	return true
}

// Mind is the brain called name here, or nil.
func (h *Host) Mind(name string) *Mind {
	h.mu.Lock()
	defer h.mu.Unlock()
	if x := h.brains[name]; x != nil {
		return x.mind
	}
	return nil
}

// List is every brain here, by name; full adds each one's counts.
func (h *Host) List(full bool) []Listed {
	h.mu.Lock()
	out := make([]Listed, 0, len(h.brains))
	for name, x := range h.brains {
		out = append(out, h.listed(name, x, full))
	}
	h.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// view is a policy as answered: its key left out, images as the policy in
// place has them.
func view(p *PolicySpec, pol *Policy) *PolicyView {
	if p == nil {
		return nil
	}
	v := &PolicyView{PolicySpec: *p}
	v.Key = ""
	if pol != nil {
		images := pol.Images
		v.Images, v.ImagesBy = &images, pol.ImagesBy
	}
	return v
}

func (h *Host) listed(name string, x *hostedBrain, full bool) Listed {
	l := Listed{Name: name, Subject: x.mind.Cfg.Self.String(), Spec: x.spec, Policy: view(x.policy, x.mind.Policy()), Buffered: x.mind.Buffered()}
	l.Spec.Timezone = x.zone
	if full {
		l.Counts = x.counts.Snapshot()
	}
	return l
}

// Handler serves the host's walls (CONTRACT §2.7): the brains' API and GET
// /health.
func (h *Host) Handler(version string) *http.ServeMux {
	mux := http.NewServeMux()
	writeJSON := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	notHere := func(w http.ResponseWriter) { http.Error(w, "not_found: no such brain here", http.StatusNotFound) }
	decode := func(w http.ResponseWriter, r *http.Request, v any) bool {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err := dec.Decode(v); err != nil {
			http.Error(w, "bad_spec: "+err.Error(), http.StatusBadRequest)
			return false
		}
		return true
	}
	answer := func(w http.ResponseWriter, l Listed, ok bool, err error, okCode int) {
		switch {
		case errors.Is(err, ErrSpec):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case err != nil:
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
		case !ok:
			notHere(w)
		default:
			writeJSON(w, okCode, l)
		}
	}

	mux.HandleFunc("PUT /brains/{name}", func(w http.ResponseWriter, r *http.Request) {
		var spec Spec
		if !decode(w, r, &spec) {
			return
		}
		l, created, err := h.Put(r.Context(), r.PathValue("name"), spec)
		code := http.StatusOK
		if created {
			code = http.StatusCreated
		}
		answer(w, l, true, err, code)
	})
	mux.HandleFunc("PUT /brains/{name}/policy", func(w http.ResponseWriter, r *http.Request) {
		var p *PolicySpec // JSON null: nobody answers
		if !decode(w, r, &p) {
			return
		}
		l, ok, err := h.SetPolicy(r.Context(), r.PathValue("name"), p)
		answer(w, l, ok, err, http.StatusOK)
	})
	mux.HandleFunc("PUT /brains/{name}/timezone", func(w http.ResponseWriter, r *http.Request) {
		var zone string // JSON null leaves it empty: UTC
		if !decode(w, r, &zone) {
			return
		}
		l, ok, err := h.SetZone(r.PathValue("name"), zone)
		answer(w, l, ok, err, http.StatusOK)
	})
	mux.HandleFunc("GET /brains", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, h.List(false)) })
	mux.HandleFunc("GET /brains/{name}", func(w http.ResponseWriter, r *http.Request) {
		for _, l := range h.List(true) {
			if l.Name == r.PathValue("name") {
				writeJSON(w, http.StatusOK, l)
				return
			}
		}
		notHere(w)
	})
	mux.HandleFunc("GET /brains/{name}/policy", func(w http.ResponseWriter, r *http.Request) {
		for _, l := range h.List(false) {
			if l.Name == r.PathValue("name") {
				writeJSON(w, http.StatusOK, l.Policy)
				return
			}
		}
		notHere(w)
	})
	mux.HandleFunc("DELETE /brains/{name}", func(w http.ResponseWriter, r *http.Request) {
		if h.Delete(r.Context(), r.PathValue("name")) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		notHere(w)
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		brains := map[string]any{}
		out := map[string]any{"status": "ok", "version": version, "brains": brains}
		for _, l := range h.List(true) {
			brains[l.Name] = map[string]any{"buffered": l.Buffered, "counts": l.Counts}
			if l.Name == h.Default {
				out["buffered"], out["counts"] = l.Buffered, l.Counts
			}
		}
		writeJSON(w, http.StatusOK, out)
	})
	return mux
}
