package body

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Ear is the body's ear (§2.7): RTP sound to audio_in, words already heard
// (SenML) to hearing_in. Its address stays while hearing's sessions come
// and go; sense says whether one is attached now, open whether the ear lets
// anything through.
type Ear struct {
	AudioIn   string `json:"audio_in"`
	HearingIn string `json:"hearing_in,omitempty"`
	Open      bool   `json:"open"`
	Sense     bool   `json:"sense"`
	Session   string `json:"session,omitempty"` // the hearing session behind it (UNIT-223)
	// Taps are who listens to it beside the sense (taps.go); none: absent.
	Taps map[string]TapView `json:"taps,omitempty"`
}

// Eye is the body's eye: RTP video to video_in (RTCP to the port above),
// worded observations and single frames (SenML) to sight_in.
type Eye struct {
	VideoIn string `json:"video_in"`
	SightIn string `json:"sight_in,omitempty"`
	Open    bool   `json:"open"`
	Sense   bool   `json:"sense"`
	Session string `json:"session,omitempty"` // the sight session behind it (UNIT-223)
	// Taps are who looks through it beside the sense; none: absent.
	Taps map[string]TapView `json:"taps,omitempty"`
}

// Mouth is the body's mouth as an observer may know it: open, and the
// targets it is paired with (id → host:port, empty when one takes no sound);
// Words, those of them told in words (id → URL), absent when none is.
type Mouth struct {
	Open    bool              `json:"open"`
	Targets map[string]string `json:"targets"`
	Words   map[string]string `json:"words,omitempty"`
}

// Self is what GET /body and the resource body://self answer: who this body
// is, what an observer perceives of it, and where its senses take input.
type Self struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Appearance is OpenAI content parts; none: absent.
	Appearance json.RawMessage `json:"appearance,omitempty"`
	Ears       []Ear           `json:"ears"`
	Eyes       []Eye           `json:"eyes"`
	Mouth      *Mouth          `json:"mouth,omitempty"`
	// State is what it is doing now (§2.9); nothing said: absent.
	State *State `json:"state,omitempty"`
	// Held is what is in its hands (§2.8), by id, never its headers; null
	// when nobody says.
	Held []Held `json:"held"`
	// Hands is how many things they can hold; 0: no bound.
	Hands int `json:"hands"`
}

// Counts are what GET /health reports.
type Counts struct {
	Relayed  atomic.Int64 // percepts of its own sessions republished
	Unlisted atomic.Int64 // its own sessions' events of a type its manifest does not name, republished all the same
	// SleptThrough: percepts that came while it slept and did not wake it.
	SleptThrough atomic.Int64
	Opened       atomic.Int64 // sense sessions opened (reopened included)
	OpenErrs     atomic.Int64
	Lost         atomic.Int64 // sense sessions found gone without a word: the sense restarted (UNIT-285)
	Acts         atomic.Int64
	ActErrs      atomic.Int64
	Errors       atomic.Int64 // reads, publishes, acks that failed
	BargeIns     atomic.Int64 // phrases cut by its ear hearing another (barge_in_occurred sent), or not begun over another
}

// Snapshot is the counts as JSON.
func (c *Counts) Snapshot() map[string]int64 {
	return map[string]int64{
		"relayed": c.Relayed.Load(), "unlisted": c.Unlisted.Load(),
		"opened": c.Opened.Load(), "open_errors": c.OpenErrs.Load(), "lost": c.Lost.Load(),
		"acts": c.Acts.Load(), "act_errors": c.ActErrs.Load(), "errors": c.Errors.Load(),
		"barge_ins": c.BargeIns.Load(), "slept_through": c.SleptThrough.Load(),
	}
}

// Body is one running body: one subject.
type Body struct {
	Cfg    Config
	Redis  *redis.Client
	HTTP   *http.Client // for the ready buses: what goes to hearing_in and sight_in
	Log    *slog.Logger
	Counts *Counts

	hearing, sight *sense
	within         *sense // proprioception: told by the body itself (within.go)
	speaking       *Door
	organs         organs

	mu      sync.Mutex
	mine    map[string]*sense              // a sense session id → its sense
	voice   string                         // the speaking session aimed at the mouth; empty while there is none
	spoken  map[string]chan map[string]any // a speaking session id → its speak-completes, while an act waits
	playing string                         // the speaking session whose phrase speak_aloud waits for; empty while none
	cut     bool                           // barge_in_occurred already sent for that phrase
	talking map[string]openInput           // with barge_in: another's speech inputs open on its ear, by request_id (UNIT-231)
	turned  chan struct{}                  // closed when one of them opens or ends; nil while nobody waits (UNIT-295)
	actLock sync.Mutex                     // one act at a time: one body, one mouth
	phrases map[string]*phrase             // phrases that grow, by their _meta.phrase id, while open and a while after (UNIT-242)
	words   phraseWords                    // the phrase told in words, and to whom (UNIT-291)
	ready   chan struct{}

	tools   atomic.Pointer[ToolFilter] // which acts it has now (UNIT-255)
	srv     *mcp.Server                // what a head sees; a held thing's tools come and go on it
	lifeCtx context.Context
	handsMu sync.Mutex
	held    map[string]*thing // what is in its hands, by id, as space answered last, or was told
	told    bool              // it knows what they hold
	own     string            // the thing an act of its own is moving; empty: none
	space   *http.Client      // for asking space
	askLock sync.Mutex        // one asking of what the hands hold at a time
	// askAgain: ask it before it is time to.
	askAgain chan struct{}

	state     *State     // what it is doing now, under handsMu; nil: nothing said
	stateLock sync.Mutex // one change of it at a time, its event included

	changedAt time.Time     // when what they hold, or what it is doing, last changed
	changes   []change      // what of it was not its own doing, not yet told to its sense
	feel      chan struct{} // there is something to tell its sense
}

// New builds a body from its config; Run brings it to life.
func New(cfg Config, rdb *redis.Client, client *http.Client, log *slog.Logger) *Body {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	if cfg.Retry <= 0 {
		cfg.Retry = DefaultRetry
	}
	if cfg.SpeakTimeout <= 0 {
		cfg.SpeakTimeout = DefaultSpeakTimeout
	}
	if cfg.PhraseIdle <= 0 {
		cfg.PhraseIdle = DefaultPhraseIdle
	}
	if cfg.SenseCheck <= 0 {
		cfg.SenseCheck = DefaultSenseCheck
	}
	if cfg.ThingCheck <= 0 {
		cfg.ThingCheck = DefaultThingCheck
	}
	b := &Body{Cfg: cfg, Redis: rdb, HTTP: client, Log: log, Counts: &Counts{},
		mine: map[string]*sense{}, spoken: map[string]chan map[string]any{},
		ready: make(chan struct{}), held: map[string]*thing{},
		space: &http.Client{}, askAgain: make(chan struct{}, 1), feel: make(chan struct{}, 1), changedAt: time.Now().UTC().Truncate(time.Millisecond)}
	b.tools.Store(&cfg.Tools)
	// A sense's session may wait on a door for as long as an act does.
	doorClient := &http.Client{Timeout: cfg.SpeakTimeout + 10*time.Second}
	if cfg.HearingURL != "" {
		b.hearing = &sense{channel: "hearing", stream: HearingStream, closed: "speechrecog.session-closed",
			input: "audio_in", ready: "hearing_in",
			door: &Door{Name: "hearing", URL: cfg.HearingURL, HTTP: doorClient}}
		// An ear in the air is always there: silence is heard, so the
		// session never idles out and the ear keeps its address (UNIT-131).
		// The rest of open's arguments are the spec's, passed as given
		// (UNIT-216); idle_timeout_ms stays the body's.
		b.hearing.args = map[string]any{}
		for k, v := range cfg.HearingArgs {
			b.hearing.args[k] = v
		}
		b.hearing.args["idle_timeout_ms"] = 0
		if _, set := b.hearing.args["speech_language"]; !set && cfg.Language != "" {
			b.hearing.args["speech_language"] = cfg.Language
		}
	}
	if cfg.SightURL != "" {
		b.sight = &sense{channel: "sight", stream: SightStream, closed: "sightrecog.session-closed",
			input: "video_in", ready: "sight_in",
			door: &Door{Name: "sight", URL: cfg.SightURL, HTTP: doorClient}}
		// An eye that sees nothing is still an eye: it never idles out
		// either, and keeps its address.
		b.sight.args = map[string]any{"idle_timeout_ms": 0}
		if cfg.Language != "" {
			b.sight.args["language"] = cfg.Language
		}
	}
	if cfg.ProprioceptionURL != "" {
		b.within = &sense{channel: "proprioception", stream: ProprioceptionStream, closed: "propriorecog.session-closed",
			ready: "proprioception_in", args: map[string]any{"idle_timeout_ms": 0},
			door: &Door{Name: "proprioception", URL: cfg.ProprioceptionURL, HTTP: doorClient}}
	}
	if cfg.SpeakingURL != "" {
		b.speaking = &Door{Name: "speaking", URL: cfg.SpeakingURL, HTTP: doorClient}
	}
	return b
}

// Self is the body as GET /body tells it: its organs' addresses, which
// stay put while the senses' sessions come and go.
func (b *Body) Self() Self {
	s := Self{ID: b.Cfg.ID.String(), Name: b.Cfg.Name, Appearance: b.Cfg.Appearance, Ears: []Ear{}, Eyes: []Eye{},
		State: b.State(), Held: b.HeldThings(), Hands: b.Cfg.Hands}
	if o := b.organs.ear; o != nil {
		v := o.view()
		s.Ears = append(s.Ears, Ear{AudioIn: v.Address, HearingIn: b.readyURL("ear"), Open: v.Open, Sense: v.Sense, Session: v.Session, Taps: v.Taps})
	}
	if o := b.organs.eye; o != nil {
		v := o.view()
		s.Eyes = append(s.Eyes, Eye{VideoIn: v.Address, SightIn: b.readyURL("eye"), Open: v.Open, Sense: v.Sense, Session: v.Session, Taps: v.Taps})
	}
	if o := b.organs.mouth; o != nil {
		v := o.view()
		s.Mouth = &Mouth{Open: v.Open, Targets: v.Targets, Words: v.Words}
	}
	return s
}

// senses are those the body has.
func (b *Body) senses() []*sense {
	return slices.DeleteFunc([]*sense{b.hearing, b.sight, b.within}, func(s *sense) bool { return s == nil })
}

// readyURL is where an organ's ready bus is reached from outside: empty
// when the host was given no URL of its own.
func (b *Body) readyURL(kind string) string {
	if b.Cfg.URL == "" {
		return ""
	}
	return b.Cfg.URL + "/bodies/" + b.Cfg.Name + "/" + kind + "/in"
}

// Ready is closed once the body is alive in its host, whose reader is
// already reading: what its senses report from then on is its.
func (b *Body) Ready() <-chan struct{} { return b.ready }

// live keeps the senses open until ctx ends, then closes its sessions and
// its mouths. The host reads the streams and hands the body what is its.
func (b *Body) live(ctx context.Context) {
	b.handsMu.Lock()
	b.lifeCtx = ctx
	b.handsMu.Unlock()
	close(b.ready)
	var wg sync.WaitGroup
	if b.within != nil {
		wg.Add(1)
		go func() { defer wg.Done(); b.feeling(ctx) }()
	}
	if b.Cfg.SpaceURL != "" {
		wg.Add(1)
		go func() { defer wg.Done(); b.keepHands(ctx) }()
	}
	for _, s := range b.senses() {
		wg.Add(1)
		go func(s *sense) { defer wg.Done(); b.keep(ctx, s) }(s)
	}
	<-ctx.Done()
	b.dropAll()
	b.wordsOver()
	b.closeVoice()
	wg.Wait()
	b.closeOrgans()
}

// owns reports whether an entry of stream about subject (a session) is this
// body's: one of its sense sessions, or one of its speaking sessions.
func (b *Body) owns(stream, subject string) bool {
	if stream == SpeechStream {
		b.mu.Lock()
		defer b.mu.Unlock()
		if _, ok := b.spoken[subject]; ok {
			return true
		}
		return b.voice != "" && b.voice == subject
	}
	return b.senseOf(subject) != nil
}
