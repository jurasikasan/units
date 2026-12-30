// Package hearing is the sense of hearing (contract C5): it opens audio
// sessions that receive RTP sound and runs on it the recognizers each
// session asked for — speech (voice activity detection and speech-to-text on
// the utterances), dtmf (in-band DTMF keys) — and reports what was heard on
// the hearing_events stream.
package hearing

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/jurasikasan/units/senses/hearing/internal/dtmf"
	"github.com/jurasikasan/units/senses/hearing/internal/rtpin"
	"github.com/jurasikasan/units/senses/hearing/internal/stt"
	"github.com/jurasikasan/units/senses/hearing/internal/tones"
	"github.com/jurasikasan/units/senses/hearing/internal/vad"
)

// Defaults per C5 section 5.
const (
	// DefaultSTTURL is an OpenAI-shaped audio base: a router such as
	// LiteLLM, its key in STTKey, or one engine with none.
	DefaultSTTURL          = "http://litellm:4000/v1"
	DefaultSTTModel        = "stt"
	DefaultVADURL          = "http://vad:8096"
	DefaultVADKind         = "silero"
	DefaultEnergyThreshold = 500
	DefaultOnset           = 200 * time.Millisecond
	DefaultMergeWindow     = 400 * time.Millisecond
	DefaultPreRoll         = 300 * time.Millisecond
	DefaultMaxUtterance    = 25 * time.Second
	DefaultWordsTimeout    = 2 * time.Minute
	DefaultMaxSessions     = 4
	DefaultMaxSources      = 8
	DefaultIdleTimeout     = 2 * time.Minute
	DefaultAudioInHost     = "hearing"
	DefaultPortMin         = 44000
	DefaultPortMax         = 44199
	DefaultPort            = 8080
	DefaultInURL           = "http://hearing:8080"
)

// DefaultSTTTimeout is HEARING_STT_TIMEOUT: how long one transcription may
// take before it is given up as a recognizer-error (C5 §5).
const DefaultSTTTimeout = 15 * time.Second

// What becomes of a burst of speech shorter than HEARING_ONSET (C5 §3, Short).
const (
	// ShortTranscribe sends it to STT once the merge window closes it, and
	// reports it only when words come back: start-of-input and
	// recognition-complete together, after the word.
	ShortTranscribe = "transcribe"
	// ShortDrop treats it as no speech (a cough, a click), as before UNIT-6.
	ShortDrop = "drop"
	// DefaultShortWords is HEARING_SHORT's default.
	DefaultShortWords = ShortTranscribe
)

// shortLettersPerSecond caps the text a burst under HEARING_ONSET may come
// back with: at most this many letters per second of the onset, 10 at the
// default 200 ms (UNIT-13). Whisper large-v3, local and groq's, answers some
// ~0.85 s clips of one short word with a sentence from its subtitle training
// («Субтитры сделал DimaTorzok», «С вами был Игорь Негода.»: 19–22 letters);
// those segments are no less confident than the real words (no_speech_prob
// 0.06–0.57, avg_logprob -0.30 to -0.49, against up to 0.68 and down to -0.86
// for real ones), so STT's own numbers cannot tell them apart. Their length
// can: the fastest piper phrase measured is 20 letters per second of speech,
// 4 letters in 200 ms, and real short-burst transcripts were 1 word of at
// most 6 letters. The cap is 2.5 times that rate, and half the shortest
// hallucination seen.
const shortLettersPerSecond = 50

// plausibleShort says whether text can be what was said in a burst under
// onset: a few letters, not a sentence.
func plausibleShort(text string, onset time.Duration) bool {
	letters := 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return float64(letters) <= shortLettersPerSecond*onset.Seconds()
}

// The recognizers a session may ask for in recognize (C5 §2.1, §8).
const (
	// RecognizerSpeech hears speech and has it transcribed: speechrecog.*.
	RecognizerSpeech = "speech"
	// RecognizerDTMF hears in-band DTMF digits: dtmfrecog.*.
	RecognizerDTMF = "dtmf"
	// RecognizerTones hears the tones of a tone plan: tonerecog.*.
	RecognizerTones = "tones"
)

// DefaultDTMFInterDigit is HEARING_DTMF_INTERDIGIT: how long after a digit's
// tone ends with no next digit the run of digits is complete (C5 §3).
const DefaultDTMFInterDigit = 2 * time.Second

// windowSamples is one VAD window: 32 ms at 16 kHz.
const windowSamples = 512

// guessAfter is the pause after which the utterance so far goes to
// STT in case the pause ends it, so the transcription runs during
// HEARING_MERGE_WINDOW instead of after it. Speech after the pause voids
// the guess. 192 ms is the silence an earlier VAD waited before it sent a
// segment to STT on real calls.
const guessAfter = 192 * time.Millisecond

// Config holds the runtime configuration (C5 section 5).
type Config struct {
	Sink            Sink
	STTURL          string
	STTKey          string // the router's bearer; empty for an engine
	STTModel        string // OpenAI's model: the router's group, or the engine's name
	VADKind         string // "silero" or "energy"
	VADURL          string
	EnergyThreshold float64
	Onset           time.Duration
	MergeWindow     time.Duration
	PreRoll         time.Duration // audio before the first speech window that goes to STT; 0 is none
	ShortWords      string        // ShortTranscribe or ShortDrop: a burst under the onset
	MaxUtterance    time.Duration
	WordsTimeout    time.Duration // how long a sender on hearing_in that began may take to give its words (C5 §4.2)
	MaxSessions     int
	MaxSources      int // senders heard at once in one session (C5 §4)
	IdleTimeout     time.Duration
	AudioInHost     string
	PortMin         int
	PortMax         int
	InURL           string        // the base senders reach hearing by; hearing_in is {InURL}/in/{session_id}
	DTMFInterDigit  time.Duration // a pause this long after a digit completes the run (C5 §3)
	// The level recognizer's (C5 §3, Level): below LevelSilenceDBFS is
	// silent, silence shorter than LevelSilence is not reported, the level
	// is reported every LevelInterval.
	LevelSilenceDBFS float64
	LevelSilence     time.Duration
	LevelInterval    time.Duration
	// The quality recognizer's: a source's figures every QualityInterval.
	QualityInterval time.Duration
	TonesPlan       string // the shipped tone plan a session with tones and no tones_plan gets; "" none
	// The voice recognizer's engine (C5 §3, Voice), as STT's; an utterance
	// shorter than VoiceMin is not measured.
	VoiceURL   string
	VoiceKey   string
	VoiceModel string
	VoiceMin   time.Duration
	// VoiceJoinedMin is how much speech the shorter ones must make together
	// to be measured as one.
	VoiceJoinedMin time.Duration
	// The sound recognizer's engine (C5 §3, Sound), and its windows and
	// threshold.
	SoundURL      string
	SoundKey      string
	SoundModel    string
	SoundWindow   time.Duration
	SoundMinScore float64
	// STTTimeout is one transcription's deadline, set on each call's
	// context; a session's own instead (C5 §2.1).
	STTTimeout time.Duration
	HTTPClient *http.Client
}

// Service runs hearing sessions.
type Service struct {
	cfg      Config
	mu       sync.Mutex
	sessions map[string]*session
	active   int

	// sttClient is HTTPClient without its Timeout: a transcription's
	// deadline is the session's STTTimeout, set on each call's context.
	sttClient *http.Client
}

// NewService applies the C5 defaults to cfg and returns a Service.
func NewService(cfg Config) *Service {
	if cfg.Sink == nil {
		cfg.Sink = &InMemorySink{}
	}
	if cfg.STTURL == "" {
		cfg.STTURL = DefaultSTTURL
	}
	if cfg.STTModel == "" {
		cfg.STTModel = DefaultSTTModel
	}
	if cfg.VADKind == "" {
		cfg.VADKind = DefaultVADKind
	}
	if cfg.VADURL == "" {
		cfg.VADURL = DefaultVADURL
	}
	if cfg.EnergyThreshold == 0 {
		cfg.EnergyThreshold = DefaultEnergyThreshold
	}
	if cfg.Onset <= 0 {
		cfg.Onset = DefaultOnset
	}
	if cfg.MergeWindow <= 0 {
		cfg.MergeWindow = DefaultMergeWindow
	}
	if cfg.ShortWords != ShortTranscribe && cfg.ShortWords != ShortDrop {
		cfg.ShortWords = DefaultShortWords
	}
	if cfg.MaxUtterance <= 0 {
		cfg.MaxUtterance = DefaultMaxUtterance
	}
	if cfg.WordsTimeout <= 0 {
		cfg.WordsTimeout = DefaultWordsTimeout
	}
	if cfg.MaxSessions <= 0 {
		cfg.MaxSessions = DefaultMaxSessions
	}
	if cfg.MaxSources <= 0 {
		cfg.MaxSources = DefaultMaxSources
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = DefaultIdleTimeout
	}
	if cfg.AudioInHost == "" {
		cfg.AudioInHost = DefaultAudioInHost
	}
	if cfg.PortMin == 0 {
		cfg.PortMin = DefaultPortMin
	}
	if cfg.PortMax == 0 {
		cfg.PortMax = DefaultPortMax
	}
	if cfg.InURL == "" {
		cfg.InURL = DefaultInURL
	}
	if cfg.DTMFInterDigit <= 0 {
		cfg.DTMFInterDigit = DefaultDTMFInterDigit
	}
	if cfg.LevelSilenceDBFS >= 0 { // 0 dBFS and above: everything would be silence
		cfg.LevelSilenceDBFS = DefaultLevelSilenceDBFS
	}
	if cfg.LevelSilence <= 0 {
		cfg.LevelSilence = DefaultLevelSilence
	}
	if cfg.LevelInterval <= 0 {
		cfg.LevelInterval = DefaultLevelInterval
	}
	if cfg.QualityInterval <= 0 {
		cfg.QualityInterval = DefaultQualityInterval
	}
	if cfg.VoiceURL == "" {
		cfg.VoiceURL = DefaultVoiceURL
	}
	if cfg.VoiceModel == "" {
		cfg.VoiceModel = DefaultVoiceModel
	}
	if cfg.VoiceMin <= 0 {
		cfg.VoiceMin = DefaultVoiceMin
	}
	if cfg.VoiceJoinedMin <= 0 {
		cfg.VoiceJoinedMin = DefaultVoiceJoinedMin
	}
	if cfg.SoundURL == "" {
		cfg.SoundURL = DefaultSoundURL
	}
	if cfg.SoundModel == "" {
		cfg.SoundModel = DefaultSoundModel
	}
	if cfg.SoundWindow <= 0 {
		cfg.SoundWindow = DefaultSoundWindow
	}
	if cfg.SoundMinScore <= 0 || cfg.SoundMinScore > 1 {
		cfg.SoundMinScore = DefaultSoundMinScore
	}
	if cfg.STTTimeout <= 0 {
		cfg.STTTimeout = DefaultSTTTimeout
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}
	sttClient := *cfg.HTTPClient
	sttClient.Timeout = 0
	return &Service{cfg: cfg, sessions: map[string]*session{}, sttClient: &sttClient}
}

// Open opens a new session with the requested recognizers (nil:
// ["speech"]; empty: none, only hearing_in is heard) and returns its id and the "host:port" audio_in address.
// traceparent is the W3C traceparent of the MCP open call (from its
// _meta, contracts/events.md); every event of the session carries exactly that value
// in ce_traceparent, and an empty value means none at all.
// Open starts a session (C5 §2.1). language is the session's Speech-Language
// (RFC 6787 §9.4.24, ISO 639-1): a hint STT gets with every utterance; empty
// leaves STT to guess. What goes in it is the opener's business.
func (s *Service) Open(ctx context.Context, recognize []string, language, traceparent string) (string, string, error) {
	return s.OpenWith(ctx, Options{Recognize: recognize, Language: language}, traceparent)
}

// Options is what an open may ask for beyond the deployment's config: the
// language, the ear (STT model and prompt), the turn timings and the idle
// timeout. Zero values keep the deployment's; PreRoll and IdleTimeout are
// pointers, since 0 is a value of their own (no pre-roll; never idle out).
type Options struct {
	Recognize   []string
	Language    string
	STTModel    string
	STTPrompt   string
	Onset       time.Duration
	MergeWindow time.Duration
	PreRoll     *time.Duration
	IdleTimeout *time.Duration
	// STTTimeout is this session's HEARING_STT_TIMEOUT; 0 keeps the
	// deployment's, below zero is bad_argument.
	STTTimeout time.Duration

	// The dtmf recognizer's own (C5 §2.1): given without "dtmf" in Recognize
	// they are bad_argument.
	DTMFInterDigit time.Duration // the session's HEARING_DTMF_INTERDIGIT; 0 keeps the deployment's
	DTMFTermChar   string        // a key that completes the run at once; "" none

	// The level recognizer's own (C5 §2.1); 0 keeps the deployment's.
	LevelSilenceDBFS float64       // the session's HEARING_LEVEL_SILENCE_DBFS
	LevelSilence     time.Duration // the session's HEARING_LEVEL_SILENCE
	LevelInterval    time.Duration // the session's HEARING_LEVEL_INTERVAL

	// The quality recognizer's own; 0 keeps the deployment's.
	QualityInterval time.Duration // the session's HEARING_QUALITY_INTERVAL
	// The tones recognizer's own: a shipped plan's name as a JSON string, or
	// a plan as a JSON object (C5 §2.1); empty takes HEARING_TONES_PLAN.
	TonesPlan json.RawMessage

	// The sound recognizer's own; 0 keeps the deployment's.
	SoundWindow   time.Duration // the session's HEARING_SOUND_WINDOW
	SoundMinScore float64       // the session's HEARING_SOUND_MIN_SCORE
}

// OpenWith is Open with the session's own ear and timings (C5 §2.1).
func (s *Service) OpenWith(ctx context.Context, o Options, traceparent string) (string, string, error) {
	recognize, language := o.Recognize, o.Language
	if o.STTTimeout < 0 || o.Onset < 0 || o.MergeWindow < 0 || o.PreRoll != nil && *o.PreRoll < 0 || o.IdleTimeout != nil && *o.IdleTimeout < 0 {
		return "", "", fmt.Errorf("bad_argument: a timing below zero")
	}
	cfg := s.cfg
	if o.STTModel != "" {
		cfg.STTModel = o.STTModel
	}
	if o.STTTimeout > 0 {
		cfg.STTTimeout = o.STTTimeout
	}
	if o.Onset > 0 {
		cfg.Onset = o.Onset
	}
	if o.MergeWindow > 0 {
		cfg.MergeWindow = o.MergeWindow
	}
	if o.PreRoll != nil {
		cfg.PreRoll = *o.PreRoll
	}
	if o.IdleTimeout != nil {
		cfg.IdleTimeout = *o.IdleTimeout // 0: the session never idles out
	}
	// An empty list, unlike none given, is a choice: nothing in the sound.
	if recognize == nil {
		recognize = []string{RecognizerSpeech}
	}
	var want recognizers
	for _, r := range recognize {
		switch r {
		case RecognizerSpeech:
			want.speech = true
		case RecognizerDTMF:
			want.dtmf = true
		case RecognizerLevel:
			want.level = true
		case RecognizerQuality:
			want.quality = true
		case RecognizerTones:
			want.tones = true
		case RecognizerVoice:
			want.voice = true
		case RecognizerSound:
			want.sound = true
		default:
			return "", "", fmt.Errorf("unsupported_recognizer: %q is not a recognizer hearing has (%s, %s, %s, %s, %s, %s, %s)",
				r, RecognizerSpeech, RecognizerDTMF, RecognizerTones, RecognizerLevel, RecognizerQuality, RecognizerVoice, RecognizerSound)
		}
	}
	if err := voiceOptions(want); err != nil {
		return "", "", err
	}
	if err := want.planTones(o.TonesPlan, s.cfg.TonesPlan); err != nil {
		return "", "", err
	}
	if !want.dtmf && (o.DTMFInterDigit != 0 || o.DTMFTermChar != "") {
		return "", "", fmt.Errorf("bad_argument: dtmf_* given, but recognize does not ask for dtmf")
	}
	if o.DTMFInterDigit < 0 {
		return "", "", fmt.Errorf("bad_argument: a timing below zero")
	}
	if o.DTMFInterDigit > 0 {
		cfg.DTMFInterDigit = o.DTMFInterDigit
	}
	if o.DTMFTermChar != "" {
		if _, _, ok := dtmf.Freqs(o.DTMFTermChar[0]); len(o.DTMFTermChar) != 1 || !ok {
			return "", "", fmt.Errorf("bad_argument: dtmf_term_char %q is not one key of 0-9 * # A-D", o.DTMFTermChar)
		}
		want.dtmfTerm = o.DTMFTermChar[0]
	}
	if err := levelOptions(o, want.level, &cfg); err != nil {
		return "", "", err
	}
	if err := qualityOptions(o, want.quality, &cfg); err != nil {
		return "", "", err
	}
	if err := soundOptions(o, want.sound, &cfg); err != nil {
		return "", "", err
	}
	s.mu.Lock()
	if s.active >= s.cfg.MaxSessions {
		s.mu.Unlock()
		return "", "", fmt.Errorf("capacity: %d sessions already open (limit %d)", s.active, s.cfg.MaxSessions)
	}
	s.active++
	s.mu.Unlock()

	in, err := s.allocateIn()
	if err != nil {
		s.mu.Lock()
		s.active--
		s.mu.Unlock()
		return "", "", err
	}
	if want.quality {
		in.Observe() // the quality recognizer taps rtpin, not the samples (C5 §8)
	}

	id := newID("hr")
	se := &session{
		id:          id,
		svc:         s,
		in:          in,
		sources:     map[uint32]*source{},
		begun:       map[string]begun{},
		created:     time.Now(),
		cfg:         cfg,
		want:        want,
		prompt:      o.STTPrompt,
		language:    language,
		traceparent: traceparent,
	}
	s.mu.Lock()
	s.sessions[id] = se
	s.mu.Unlock()
	// The session outlives the open call, whose context ends when it answers.
	go se.worker(context.WithoutCancel(ctx))
	return id, net.JoinHostPort(s.cfg.AudioInHost, strconv.Itoa(in.Port())), nil
}

// Close closes a session: it stops listening, ends any in-progress
// utterance (its recognition-complete goes out before
// speechrecog.session-closed) and releases audio_in. Closing an already
// closed session is a no-op with no second event.
func (s *Service) Close(sessionID string) error {
	s.mu.Lock()
	se, ok := s.sessions[sessionID]
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("unknown_session: no such session %q", sessionID)
	}
	se.beginClose("closed")
	return nil
}

// SetLanguage changes the Speech-Language of a live session, "" to let STT
// guess (C5 §2.4). It holds from the next utterance: one that has begun keeps
// the language it began with. The session, its audio_in and its events are as
// they were.
func (s *Service) SetLanguage(sessionID, language string) error {
	s.mu.Lock()
	se, ok := s.sessions[sessionID]
	s.mu.Unlock()
	if ok {
		se.closeMu.Lock()
		ok = !se.closing
		se.closeMu.Unlock()
	}
	if !ok {
		return fmt.Errorf("unknown_session: no open session %q", sessionID)
	}
	se.langMu.Lock()
	se.language = language
	se.langMu.Unlock()
	return nil
}

func (se *session) speechLanguage() string {
	se.langMu.Lock()
	defer se.langMu.Unlock()
	return se.language
}

// allocateIn binds the first free UDP port of the audio_in range
// (or an ephemeral port when PortMin is negative, as in the tests).
func (s *Service) allocateIn() (*rtpin.In, error) {
	var lastErr error
	if s.cfg.PortMin < 0 {
		in, err := rtpin.New(0, s.cfg.MaxSources)
		if err != nil {
			return nil, fmt.Errorf("capacity: cannot bind audio_in: %w", err)
		}
		return in, nil
	}
	for p := s.cfg.PortMin; p <= s.cfg.PortMax; p++ {
		in, err := rtpin.New(p, s.cfg.MaxSources)
		if err == nil {
			return in, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("capacity: no free audio_in port in %d-%d (last: %v)", s.cfg.PortMin, s.cfg.PortMax, lastErr)
}

// newDetector makes one source's voice activity detector; id names its
// state on the VAD engine.
func (s *Service) newDetector(id string) vad.Detector {
	switch s.cfg.VADKind {
	case "energy":
		return &vad.Energy{Threshold: s.cfg.EnergyThreshold}
	default:
		return vad.NewSilero(s.cfg.VADURL, id, s.cfg.HTTPClient)
	}
}

// session is one open hearing session. After creation it is driven by
// one worker goroutine, which is the only place events are queued. Each
// sender heard on audio_in is a source of its own (C5 §4), with a recognizer
// of its own for each the session asked for, and each recognizer has its own
// emitter: it sends that recognizer's events in the order queued, so the
// order per source and resource is total, and a transcription in flight holds
// back only that source's speech events after it — never the audio, another
// source's events, or another recognizer's.
type session struct {
	id      string
	svc     *Service
	in      *rtpin.In
	created time.Time

	// traceparent of the open call that made this session; every event
	// of the session carries it in ce_traceparent (contracts/events.md).
	traceparent string

	// language is the session's Speech-Language, passed to STT; "" = guess.
	// SetLanguage changes it while the worker hears, so it is read once per
	// utterance, when the utterance begins.
	langMu   sync.Mutex
	language string
	// cfg is the service's config with what the open asked for: the ear
	// and the turn timings are the session's own.
	cfg Config
	// prompt is passed to STT with every utterance; "" = none.
	prompt string
	// want is what the open asked to recognise; a recognizer not in it is
	// never made.
	want recognizers

	closeMu     sync.Mutex
	closing     bool
	closeReason string

	// sources are the senders heard now, by SSRC. The worker adds and
	// removes them; srcMu lets a close reach their detectors.
	srcMu    sync.Mutex
	sources  map[uint32]*source
	emitters sync.WaitGroup

	// inMu keeps hearing_in's packs whole and in order (§4.2); lastPack is
	// when the last one came, in Unix nanoseconds, input as a packet is.
	// begun are the inputs its senders began there, by sender, until their
	// words come.
	inMu     sync.Mutex
	lastPack atomic.Int64
	begun    map[string]begun
}

// recognizers is what a session recognises (C5 §2.1, recognize).
type recognizers struct {
	speech, dtmf, tones bool
	dtmfTerm            byte        // dtmf_term_char; 0 none
	tonesPlan           *tones.Plan // tones_plan, or HEARING_TONES_PLAN
	level               bool
	quality             bool
	voice               bool // with speech: an embedding per utterance
	sound               bool
}

// recognizer hears one source's sound for one resource (C5 §8). It gets the
// source's 16 kHz samples as they are decoded, and queues its events on an
// emitter of its own, so its events are in order and never wait for another
// recognizer's (a transcription in flight holds back speech, not digits).
type recognizer interface {
	// hear takes the next samples of the source, the first one at first
	// on the RTP timeline.
	hear(ctx context.Context, pcm []int16, first time.Time)
	// quiet says the source has sent nothing for silent and nothing of it
	// is left to hear: a sender that suppresses silence gives no audio to
	// measure a pause by.
	quiet(ctx context.Context, silent time.Duration)
	// end reports what is open with what there is and stops the emitter;
	// nothing is heard after it.
	end(ctx context.Context)
	// release frees what the recognizer holds outside hearing (the VAD
	// engine's state). It may be called from another goroutine than hear.
	release()
}

// source is one sender on the session's audio_in: one RTP SSRC, heard as a
// stream of its own (C5 §4), by each recognizer the session asked for.
type source struct {
	se *session
	// name is the events' "source": who the sender says it is (its CNAME,
	// C5 §4.1), else its SSRC as 8 hex digits.
	name string
	recs []recognizer
}

func (src *source) hear(ctx context.Context, pcm []int16, first time.Time) {
	for _, r := range src.recs {
		r.hear(ctx, pcm, first)
	}
}

// packets hands the packets of the source, as they came, to the recognizers
// that measure the way rather than the sound (packetTap).
func (src *source) packets(ctx context.Context, ps []rtpin.Packet) {
	for _, r := range src.recs {
		if t, ok := r.(packetTap); ok {
			t.packets(ctx, ps)
		}
	}
}

func (src *source) quiet(ctx context.Context, silent time.Duration) {
	for _, r := range src.recs {
		r.quiet(ctx, silent)
	}
}

// end finishes a source: each recognizer reports what is open, and its
// emitter stops once it has sent everything queued.
func (src *source) end(ctx context.Context) {
	for _, r := range src.recs {
		r.end(ctx)
	}
}

func (src *source) release() {
	for _, r := range src.recs {
		r.release()
	}
}

// speechRecog is the speech recognizer of one source (resource speechrecog):
// its detector, its utterances and its transcriptions.
type speechRecog struct {
	se   *session
	name string
	det  vad.Detector

	// worker-owned state
	win  []int16 // the VAD window being filled
	cand *utterance
	// preroll is the latest audio heard while no candidate was open, at
	// most PreRoll long; a new candidate starts with it (C5 §3, Pre-roll).
	preroll []int16

	out chan func() // the recognizer's events in order, sent by its emitter

	// voice, when the session asked for it, measures each utterance this
	// recognizer reports (C5 §3, Voice); nil otherwise.
	voice *voiceRecog

	// vadFailed counts the windows in a row the detector could not judge:
	// each counts as silence, so a failing detector would otherwise look
	// exactly like nobody speaking (UNIT-194). The first and the recovery
	// are logged, not every window.
	vadFailed int
}

type utterance struct {
	id            string
	language      string // the session's when it began (C5 §2.4)
	started       bool
	start         time.Time
	lastSpeechEnd time.Time
	audio         []int16
	preroll       int            // the samples of audio before start
	guess         *transcription // started in a pause; nil once speech resumed
}

// speech is the audio from the utterance's start to its last speech, without
// the pre-roll and the pause that ended it.
func (u *utterance) speech() []int16 {
	n := int(u.lastSpeechEnd.Sub(u.start) / (time.Second / 16000))
	return u.audio[u.preroll:min(u.preroll+n, len(u.audio))]
}

// transcription is one STT call running beside the worker.
type transcription struct {
	cancel context.CancelFunc
	done   chan struct{}
	res    stt.Result
	err    error
}

func (se *session) transcribe(ctx context.Context, audio []int16, language string) *transcription {
	// Each call has the session's own deadline: one hearing may serve a
	// line that cannot wait and a bench that can (C5 §2.1, stt_timeout_ms).
	ctx, cancel := context.WithTimeout(ctx, se.cfg.STTTimeout)
	tr := &transcription{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(tr.done)
		defer cancel()
		tr.res, tr.err = stt.Transcribe(ctx, stt.Door{URL: se.cfg.STTURL, Key: se.cfg.STTKey,
			Model: se.cfg.STTModel, Prompt: se.prompt}, se.svc.sttClient, audio, language)
	}()
	return tr
}

// sourceOf is the source of ssrc, made when it is first heard, with a
// recognizer for each the session asked for and none other. called is who its
// sender says it is, "" when it does not. One that says another name is
// another source: what is open is reported under the name it was said by.
func (se *session) sourceOf(ctx context.Context, ssrc uint32, called string) *source {
	id := fmt.Sprintf("%08x", ssrc)
	name := id
	if called != "" {
		name = called
	}
	if src := se.sources[ssrc]; src != nil {
		if src.name == name {
			return src
		}
		se.dropSource(ctx, ssrc)
	}
	src := &source{se: se, name: name}
	if se.want.speech {
		sr := &speechRecog{se: se, name: name,
			det: se.svc.newDetector(se.id + "-" + id), out: se.emitter()}
		if se.want.voice {
			sr.voice = newVoiceRecog(se, name)
		}
		src.recs = append(src.recs, sr)
	}
	if se.want.dtmf {
		src.recs = append(src.recs, newDTMFRecog(se, name))
	}
	if se.want.level {
		src.recs = append(src.recs, newLevelRecog(se, name))
	}
	if se.want.quality {
		src.recs = append(src.recs, newQualityRecog(se, name))
	}
	if se.want.tones {
		src.recs = append(src.recs, newTonesRecog(se, name))
	}
	if se.want.sound {
		src.recs = append(src.recs, newSoundRecog(se, name))
	}
	se.srcMu.Lock()
	se.sources[ssrc] = src
	se.srcMu.Unlock()
	return src
}

// emitter starts a goroutine that runs the functions sent to it in order,
// one recognizer's of one source; closing the channel ends it once it has
// run them all. The session's close waits for every emitter.
func (se *session) emitter() chan func() {
	out := make(chan func(), 64)
	se.emitters.Add(1)
	go func() {
		defer se.emitters.Done()
		for send := range out {
			send()
		}
	}()
	return out
}

func (src *speechRecog) hear(ctx context.Context, pcm []int16, first time.Time) {
	for i, s := range pcm {
		src.win = append(src.win, s)
		if len(src.win) == windowSamples {
			winEnd := first.Add(time.Duration(i+1) * (time.Second / 16000))
			// A window is exactly windowSamples at 16 kHz long.
			winStart := winEnd.Add(-time.Duration(windowSamples) * (time.Second / 16000))
			src.processWindow(ctx, src.win, winStart, winEnd)
			src.win = src.win[:0]
		}
	}
}

// quiet: no audio at all from the sender for the merge window ends an open
// utterance as a silence gap would; its times stay the RTP timeline's.
func (src *speechRecog) quiet(ctx context.Context, silent time.Duration) {
	if src.cand == nil || silent < src.se.cfg.MergeWindow {
		return
	}
	if src.cand.started {
		src.emitHeard(ctx, src.cand, false)
	} else {
		src.closeShort(ctx, src.cand)
	}
	src.cand = nil
}

// end: a started utterance is reported with what there is.
func (src *speechRecog) end(ctx context.Context) {
	if src.vadFailed > 0 {
		src.logDetectorBack("the source ended")
	}
	if src.cand != nil && src.cand.started {
		src.emitHeard(ctx, src.cand, false)
	}
	src.cand = nil
	close(src.out)
	if src.voice != nil {
		src.voice.end()
	}
}

func (src *speechRecog) release() { src.det.Forget(context.Background()) }

// noteDetector logs when the detector starts failing and when it is back:
// windows it cannot judge are heard as silence, and without this a session
// whose VAD engine failed throughout reads as one where nobody spoke.
func (src *speechRecog) noteDetector(err error) {
	if err == nil {
		if src.vadFailed > 0 {
			src.logDetectorBack("it answers again")
		}
		return
	}
	if src.vadFailed == 0 && !errors.Is(err, context.Canceled) {
		log.Printf("hearing: session %s source %s: voice activity detector failing, its windows are heard as silence until it answers: %v",
			src.se.id, src.name, err)
	}
	src.vadFailed++
}

func (src *speechRecog) logDetectorBack(why string) {
	heard := time.Duration(src.vadFailed*windowSamples) * (time.Second / 16000)
	log.Printf("hearing: session %s source %s: voice activity detector failed %d windows in a row (%s heard as silence); %s",
		src.se.id, src.name, src.vadFailed, heard, why)
	src.vadFailed = 0
}

// dropSource lets a sender that has been silent for long leave the session
// (rtpin already forgot it): its place is free for another.
func (se *session) dropSource(ctx context.Context, ssrc uint32) {
	src := se.sources[ssrc]
	if src == nil {
		return
	}
	src.end(ctx)
	se.srcMu.Lock()
	delete(se.sources, ssrc)
	se.srcMu.Unlock()
	src.release()
}

func (se *session) beginClose(reason string) bool {
	se.closeMu.Lock()
	if se.closing {
		se.closeMu.Unlock()
		return false
	}
	se.closing = true
	se.closeReason = reason
	se.closeMu.Unlock()
	// Every way a session closes (the tool, the idle timeout) gives its
	// place back; an idle close once kept it, and the limit filled up.
	se.svc.mu.Lock()
	se.svc.active--
	se.svc.mu.Unlock()
	se.srcMu.Lock()
	for _, src := range se.sources {
		src.release()
	}
	se.srcMu.Unlock()
	se.in.Stop()
	return true
}

// worker consumes the decoded 16 kHz streams in 32 ms windows and drives
// each source's utterance state machine. It ends by finalizing every
// started utterance and, once every source's events are out, emitting the
// single speechrecog.session-closed.
func (se *session) worker(ctx context.Context) {
	frames := se.in.Out()
	idle := time.NewTicker(200 * time.Millisecond)
	defer idle.Stop()
	for {
		select {
		case f, ok := <-frames:
			if !ok {
				for _, src := range se.sources {
					src.end(ctx)
				}
				se.emitters.Wait()
				se.endLost(ctx, true)
				se.cfg.Sink.Emit(ctx, Event{Type: TypeSessionClosed, Subject: se.id, Traceparent: se.traceparent,
					Data: map[string]any{"session_id": se.id, "reason": se.closeReason}})
				return
			}
			src := se.sourceOf(ctx, f.Source, f.Name)
			if len(f.Packets) > 0 {
				src.packets(ctx, f.Packets)
			}
			if len(f.Pcm) > 0 {
				src.hear(ctx, f.Pcm, f.FirstTime)
			}
		case <-idle.C:
			se.endLost(ctx, false)
			ref := se.created
			if lp := se.in.LastPacket(); lp.After(ref) {
				ref = lp
			}
			if n := se.lastPack.Load(); n != 0 && time.Unix(0, n).After(ref) {
				ref = time.Unix(0, n)
			}
			if se.cfg.IdleTimeout > 0 && time.Since(ref) >= se.cfg.IdleTimeout {
				se.beginClose("idle")
			}
			// A sender that stops sending after it spoke (silence suppressed,
			// a mouth that is quiet between phrases) closes no silence window,
			// so what it said would wait for the next packet. Each recognizer
			// is told how long the sender has been silent, once nothing of it
			// is left to process, and ends what that silence ends.
			if len(frames) == 0 {
				heard := se.in.Sources()
				for ssrc, src := range se.sources {
					silent := time.Duration(1<<63 - 1) // gone from rtpin: silent for good
					if lp, live := heard[ssrc]; live {
						silent = time.Since(lp)
					}
					src.quiet(ctx, silent)
				}
			}
			// A sender silent for HEARING_IDLE_TIMEOUT leaves the session's
			// set; if it speaks again it is heard anew. That is the
			// deployment's timeout even for a session that never idles out:
			// silence is heard, a gone mouth's place is freed.
			for _, ssrc := range se.in.DropIdle(time.Now().Add(-se.svc.cfg.IdleTimeout)) {
				se.dropSource(ctx, ssrc)
			}
		}
	}
}

// processWindow advances the utterance state machine with one 32 ms
// window of 16 kHz samples.
func (src *speechRecog) processWindow(ctx context.Context, win []int16, winStart, winEnd time.Time) {
	se := src.se
	speech, err := src.det.Speech(ctx, win)
	src.noteDetector(err)
	if err != nil {
		speech = false
	}
	cfg := se.cfg
	if speech {
		if src.cand != nil &&
			!winStart.Before(src.cand.lastSpeechEnd.Add(cfg.MergeWindow)) {
			// A gap of at least HEARING_MERGE_WINDOW with no audio at all
			// (the sender suppressed silence, so no silence window ever
			// closed the utterance): the same split as a silence gap.
			if src.cand.started {
				src.emitHeard(ctx, src.cand, false)
			} else {
				src.closeShort(ctx, src.cand)
			}
			src.cand = nil
		}
		if src.cand != nil && src.cand.guess != nil {
			src.cand.guess.cancel()
			src.cand.guess = nil
		}
		if src.cand == nil {
			preroll := src.takePreroll()
			src.cand = &utterance{id: newID("utt"), language: se.speechLanguage(), start: winStart, lastSpeechEnd: winEnd,
				audio: preroll, preroll: len(preroll)}
		} else {
			src.cand.lastSpeechEnd = winEnd
		}
		if !src.cand.started {
			// The burst is shorter than HEARING_ONSET: no speech at all
			// (the candidate, with its audio, is dropped on the next
			// silence window).
			if winEnd.Before(src.cand.start.Add(cfg.Onset)) {
				src.cand.audio = append(src.cand.audio, win...)
				return
			}
			src.cand.started = true
			src.emit(ctx, TypeStartOfInput, map[string]any{
				"session_id": se.id,
				"request_id": src.cand.id,
				"input_type": "speech",
				"started_at": stamp(src.cand.start),
			})
		}
		// HEARING_MAX_UTTERANCE: close the utterance there and start a
		// new one at once if the speech continues.
		cut := src.cand.start.Add(cfg.MaxUtterance)
		if !winEnd.Before(cut) {
			src.cutAt(ctx, cut, win, winStart, winEnd)
			return
		}
		src.cand.audio = append(src.cand.audio, win...)
	} else {
		switch {
		case src.cand == nil:
			// silence before any speech: kept as the next one's pre-roll
			src.keepPreroll(win)
		case !src.cand.started && !winStart.Before(src.cand.lastSpeechEnd.Add(cfg.MergeWindow)):
			// the candidate never reached the onset: a cough, a click, or a
			// word too short for the onset (C5 §3, Short)
			src.closeShort(ctx, src.cand)
			src.keepPreroll(win)
			src.cand = nil
		case !src.cand.started:
			// a pause inside the merge window does not end it before the
			// onset either (C5 §3): keep the silence with the audio
			src.cand.audio = append(src.cand.audio, win...)
		case !winStart.Before(src.cand.lastSpeechEnd.Add(cfg.MergeWindow)):
			// the speaker stopped for HEARING_MERGE_WINDOW
			src.emitHeard(ctx, src.cand, false)
			src.cand = nil
			src.keepPreroll(win)
		default:
			// still inside the merge window: keep the utterance open and
			// record the trailing silence
			src.cand.audio = append(src.cand.audio, win...)
			if src.cand.guess == nil && !winEnd.Before(src.cand.lastSpeechEnd.Add(guessAfter)) {
				src.cand.guess = se.transcribe(ctx, slices.Clone(src.cand.audio), src.cand.language)
			}
		}
	}
}

// closeShort ends a candidate that never reached the onset. Under
// ShortTranscribe its audio goes to STT and, if words come back, it is
// reported as an utterance of its own: start-of-input and
// recognition-complete together, after the word — too late to build barge-in
// on, which is what the onset is for. Empty text or a failed transcription
// reports nothing: it may have been a cough. Under ShortDrop, nothing; its
// audio is kept as the next candidate's pre-roll.
func (src *speechRecog) closeShort(ctx context.Context, u *utterance) {
	se := src.se
	if se.cfg.ShortWords != ShortTranscribe {
		src.keepPreroll(u.audio)
		return
	}
	tr := se.transcribe(ctx, u.audio, u.language)
	heard := func() bool {
		<-tr.done
		return tr.err == nil && strings.TrimSpace(tr.res.Text) != "" && plausibleShort(tr.res.Text, se.cfg.Onset)
	}
	if src.voice != nil {
		src.voice.measure(ctx, u, heard)
	}
	src.out <- func() {
		<-tr.done
		if tr.err != nil || strings.TrimSpace(tr.res.Text) == "" {
			return
		}
		if !plausibleShort(tr.res.Text, se.cfg.Onset) {
			log.Printf("hearing: session %s source %s: a burst under the onset came back as %q, too long to be what was said; dropped",
				se.id, src.name, tr.res.Text)
			return
		}
		emit := func(typ string, data map[string]any) {
			data["session_id"] = se.id
			data["source"] = src.name
			se.cfg.Sink.Emit(ctx, Event{Type: typ, Subject: se.id, Data: data, Traceparent: se.traceparent})
		}
		emit(TypeStartOfInput, map[string]any{
			"request_id": u.id,
			"input_type": "speech",
			"started_at": stamp(u.start),
		})
		emit(TypeRecognitionComplete, map[string]any{
			"request_id":       u.id,
			"completion_cause": CauseSuccess,
			"input_type":       "speech",
			"text":             tr.res.Text,
			"language":         tr.res.Language,
			"started_at":       stamp(u.start),
			"ended_at":         stamp(u.lastSpeechEnd),
		})
	}
}

// keepPreroll appends samples to the pre-roll and keeps its last PreRoll.
func (src *speechRecog) keepPreroll(samples []int16) {
	se := src.se
	limit := int(se.cfg.PreRoll / (time.Second / 16000))
	if limit <= 0 {
		return
	}
	src.preroll = append(src.preroll, samples...)
	if over := len(src.preroll) - limit; over > 0 {
		src.preroll = append(src.preroll[:0], src.preroll[over:]...)
	}
}

// takePreroll hands the pre-roll to a new candidate and starts a new one.
func (src *speechRecog) takePreroll() []int16 {
	audio := src.preroll
	src.preroll = nil
	return audio
}

// cutAt finalizes the current utterance at cut and opens the next one
// at the same instant (which is reported started at once).
func (src *speechRecog) cutAt(ctx context.Context, cut time.Time, win []int16, winStart, winEnd time.Time) {
	se := src.se
	old := src.cand
	idx := int(cut.Sub(winStart) / (time.Second / 16000))
	if idx < 0 {
		idx = 0
	}
	if idx > len(win) {
		idx = len(win)
	}
	old.audio = append(old.audio, win[:idx]...)
	old.lastSpeechEnd = cut
	src.emitHeard(ctx, old, true)
	tail := make([]int16, len(win)-idx)
	copy(tail, win[idx:])
	src.cand = &utterance{
		id:            newID("utt"),
		language:      se.speechLanguage(),
		started:       true,
		start:         cut,
		lastSpeechEnd: winEnd,
		audio:         tail,
	}
	src.emit(ctx, TypeStartOfInput, map[string]any{
		"session_id": se.id,
		"request_id": src.cand.id,
		"input_type": "speech",
		"started_at": stamp(cut),
	})
}

// emitHeard reports speechrecog.recognition-complete for u once its
// transcription is back: the guess started in the pause, or a new one when
// there is none. The completion cause is MRCP's (RFC 6787 §9.4.11): success,
// success-maxtime for an utterance cut at HEARING_MAX_UTTERANCE, no-match when
// the words came back empty, recognizer-error (with an empty text) when
// transcription failed, with error (what failed, one line) and model (the
// model asked for). model names who transcribed (stt.Result.Model).
func (src *speechRecog) emitHeard(ctx context.Context, u *utterance, maxtime bool) {
	se := src.se
	tr := u.guess
	if tr == nil {
		tr = se.transcribe(ctx, u.audio, u.language)
	}
	if src.voice != nil {
		src.voice.measure(ctx, u, nil)
	}
	data := map[string]any{
		"session_id":       se.id,
		"request_id":       u.id,
		"completion_cause": CauseRecognizerError,
		"input_type":       "speech",
		"text":             "",
		"language":         "",
		"started_at":       stamp(u.start),
		"ended_at":         stamp(u.lastSpeechEnd),
	}
	src.queue(ctx, TypeRecognitionComplete, data, func() {
		<-tr.done
		if tr.err != nil {
			data["error"] = errorLine(tr.err, se.cfg.STTKey)
			data["model"] = se.cfg.STTModel
			return
		}
		data["text"] = tr.res.Text
		data["language"] = tr.res.Language
		data["model"] = tr.res.Model
		switch {
		case strings.TrimSpace(tr.res.Text) == "":
			data["completion_cause"] = CauseNoMatch
		case maxtime:
			data["completion_cause"] = CauseSuccessMaxtime
		default:
			data["completion_cause"] = CauseSuccess
		}
	})
}

func (src *speechRecog) emit(ctx context.Context, typ string, data map[string]any) {
	src.queue(ctx, typ, data, nil)
}

// queue hands an event to the emitter; before, if set, runs there first.
func (src *speechRecog) queue(ctx context.Context, typ string, data map[string]any, before func()) {
	se := src.se
	data["session_id"] = se.id
	data["source"] = src.name
	src.out <- func() {
		if before != nil {
			before()
		}
		se.cfg.Sink.Emit(ctx, Event{Type: typ, Subject: se.id, Data: data, Traceparent: se.traceparent})
	}
}

// stamp formats a time as RFC 3339 UTC with millisecond precision, on
// hearing's clock.
func stamp(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

func newID(prefix string) string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return prefix + "-00000000"
	}
	return prefix + "-" + hex.EncodeToString(b)
}
