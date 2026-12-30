package hearing

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// NewMCPServer builds the MCP server exposing the open, set_params and close tools
// (C5 section 2).
func NewMCPServer(svc *Service) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "hearing", Version: "0.1.0"}, nil)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "open",
		Description: "Open a hearing session and get its audio_in address (\"host:port\", RTP/UDP), and its hearing_in URL: POST SenML packs (RFC 8428, application/senml+json) there of words already heard, records named speech (vs: the words) with the sender in bn and the time in t; a record start-of-input (vs: speech) before them says the sender began, and its next speech record ends that. Optional argument recognize: what to recognise in the sound ([] is nothing: only hearing_in is heard), a list of \"speech\" (speechrecog.* events: utterances transcribed; the default) and \"dtmf\" (dtmfrecog.* events: in-band DTMF keys, digits in runs), e.g. [\"speech\",\"dtmf\"]. Optional speech_language: the session's language (ISO 639-1, e.g. \"ru\", MRCP Speech-Language), a hint passed to STT with every utterance; empty lets STT guess. Optional, the session's own instead of the deployment's: stt_model (OpenAI's model, e.g. the router's group), stt_prompt (OpenAI's prompt), stt_timeout_ms (how long one transcription may take, above zero), onset_ms, merge_window_ms, preroll_ms (0 is none), idle_timeout_ms (how long without a packet closes the session; 0 is never). With dtmf only: dtmf_interdigit_ms (a pause this long after a key completes the run of keys), dtmf_term_char (a key, e.g. \"#\", that completes the run at once). \"level\" in recognize: levelrecog.* events, silence (start-of-input once it lasted the minimum, recognition-complete when sound is back) and the line's level in dBFS every interval; with level only: level_silence_dbfs (below it is silent), level_silence_ms (the least silence reported), level_interval_ms (how often the level is reported). \"quality\" in recognize: qualityrecog.recognition-complete per source, RTP packets received, expected, lost, late, reordered, duplicated and the interarrival jitter in ms, every quality_interval_ms while packets come and a final one when the source leaves or the session ends. recognize may also hold \"tones\" (tonerecog.* events: call-progress tones — ringback, busy, SIT, a beep, fax — by their frequencies and cadence); with tones only: tones_plan, the tones to know: a shipped plan's name (\"eu\", \"na\") or a plan object {\"hz_tolerance\": 15, \"tones\": [{\"name\": \"busy\", \"cadence\": [{\"hz\": [425], \"on_ms\": [350, 650], \"off_ms\": [350, 650]}]}]}. recognize may also hold \"voice\", only beside \"speech\": voicerecog.recognition-complete per utterance speech reports, under the utterance's request_id and times, with a speaker embedding of its audio (embedding, its model and dim) — utterances under a second are no-match, unmeasured. Comparing voices is the caller's. \"sound\" in recognize: soundrecog.* events, the kinds of sound heard (AudioSet's classes: Speech, Music, Dog, Traffic noise, Beep…) in spans — start-of-input naming the class (sound) once a window of it is classified, recognition-complete when a window comes without it, with its mean score, peak_score and windows; with sound only: sound_window_ms (the windows classified, default 2000), sound_min_score (0..1, the least score that counts, default 0.3).",
	}, openTool(svc))
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "set_params",
		Description: "Change a live session's speech_language (ISO 639-1, e.g. \"en\"; \"\" clears it and lets STT guess) without reopening it: the session_id, audio_in, hearing_in and the events stay. It holds from the next utterance on; one that has begun keeps the language it began with.",
	}, setParamsTool(svc))
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "close",
		Description: "Close a hearing session: it stops listening, ends any in-progress utterance and frees audio_in; hearing_in stops taking packs.",
	}, closeTool(svc))
	return srv
}

type openIn struct {
	Recognize      []string `json:"recognize,omitempty"`
	SpeechLanguage string   `json:"speech_language,omitempty"`
	STTModel       string   `json:"stt_model,omitempty"`
	STTPrompt      string   `json:"stt_prompt,omitempty"`
	STTTimeoutMS   *int     `json:"stt_timeout_ms,omitempty"`
	OnsetMS        int      `json:"onset_ms,omitempty"`
	MergeWindowMS  int      `json:"merge_window_ms,omitempty"`
	PrerollMS      *int     `json:"preroll_ms,omitempty"`
	IdleTimeoutMS  *int     `json:"idle_timeout_ms,omitempty"`
	// The dtmf recognizer's own, named after MRCP's Dtmf-Interdigit-Timeout
	// and Dtmf-Term-Char.
	DTMFInterDigitMS int    `json:"dtmf_interdigit_ms,omitempty"`
	DTMFTermChar     string `json:"dtmf_term_char,omitempty"`
	// The level recognizer's own.
	LevelSilenceDBFS float64 `json:"level_silence_dbfs,omitempty"`
	LevelSilenceMS   int     `json:"level_silence_ms,omitempty"`
	LevelIntervalMS  int     `json:"level_interval_ms,omitempty"`
	// The quality recognizer's own.
	QualityIntervalMS int `json:"quality_interval_ms,omitempty"`
	// The tones recognizer's own: a shipped plan's name, or a plan.
	TonesPlan any `json:"tones_plan,omitempty"`
	// The sound recognizer's own.
	SoundWindowMS int     `json:"sound_window_ms,omitempty"`
	SoundMinScore float64 `json:"sound_min_score,omitempty"`
}

type openOut struct {
	SessionID string `json:"session_id"`
	AudioIn   string `json:"audio_in"`
	HearingIn string `json:"hearing_in"`
}

type setParamsIn struct {
	SessionID string `json:"session_id"`
	// A pointer: "" clears the language, absent asks for nothing.
	SpeechLanguage *string `json:"speech_language,omitempty"`
}

type setParamsOut struct {
	OK bool `json:"ok"`
}

type closeIn struct {
	SessionID string `json:"session_id"`
}

type closeOut struct {
	OK bool `json:"ok"`
}

func openTool(svc *Service) mcp.ToolHandlerFor[openIn, openOut] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in openIn) (*mcp.CallToolResult, openOut, error) {
		o := Options{Recognize: in.Recognize, Language: in.SpeechLanguage, STTModel: in.STTModel, STTPrompt: in.STTPrompt,
			Onset: ms(in.OnsetMS), MergeWindow: ms(in.MergeWindowMS),
			DTMFInterDigit: ms(in.DTMFInterDigitMS), DTMFTermChar: in.DTMFTermChar,
			LevelSilenceDBFS: in.LevelSilenceDBFS, LevelSilence: ms(in.LevelSilenceMS), LevelInterval: ms(in.LevelIntervalMS),
			QualityInterval: ms(in.QualityIntervalMS),
			SoundWindow:     ms(in.SoundWindowMS), SoundMinScore: in.SoundMinScore}
		if in.TonesPlan != nil {
			raw, err := json.Marshal(in.TonesPlan)
			if err != nil {
				return nil, openOut{}, fmt.Errorf("bad_argument: tones_plan: %v", err)
			}
			o.TonesPlan = raw
		}
		if in.STTTimeoutMS != nil {
			// Not positive is refused, not taken for the deployment's: a
			// transcription with no time at all is no ear.
			if *in.STTTimeoutMS <= 0 {
				return nil, openOut{}, fmt.Errorf("bad_argument: stt_timeout_ms must be above zero")
			}
			o.STTTimeout = ms(*in.STTTimeoutMS)
		}
		if in.PrerollMS != nil {
			p := ms(*in.PrerollMS)
			o.PreRoll = &p
		}
		if in.IdleTimeoutMS != nil {
			d := ms(*in.IdleTimeoutMS)
			o.IdleTimeout = &d
		}
		sessionID, audioIn, err := svc.OpenWith(ctx, o, traceparent(req))
		if err != nil {
			return nil, openOut{}, err
		}
		return nil, openOut{SessionID: sessionID, AudioIn: audioIn, HearingIn: svc.HearingIn(sessionID)}, nil
	}
}

func ms(n int) time.Duration { return time.Duration(n) * time.Millisecond }

// traceparent reads the W3C traceparent of the MCP call from its _meta
// (contracts/events.md); an absent or non-string value is an empty string.
func traceparent(req *mcp.CallToolRequest) string {
	if req == nil || req.Params == nil {
		return ""
	}
	tp, _ := req.Params.Meta["traceparent"].(string)
	return tp
}

func setParamsTool(svc *Service) mcp.ToolHandlerFor[setParamsIn, setParamsOut] {
	return func(_ context.Context, _ *mcp.CallToolRequest, in setParamsIn) (*mcp.CallToolResult, setParamsOut, error) {
		if in.SpeechLanguage == nil {
			return nil, setParamsOut{}, fmt.Errorf("bad_argument: set_params without speech_language changes nothing; \"\" clears it")
		}
		if err := svc.SetLanguage(in.SessionID, *in.SpeechLanguage); err != nil {
			return nil, setParamsOut{}, err
		}
		return nil, setParamsOut{OK: true}, nil
	}
}

func closeTool(svc *Service) mcp.ToolHandlerFor[closeIn, closeOut] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in closeIn) (*mcp.CallToolResult, closeOut, error) {
		if err := svc.Close(in.SessionID); err != nil {
			return nil, closeOut{}, err
		}
		return nil, closeOut{OK: true}, nil
	}
}
