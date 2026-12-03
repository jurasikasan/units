package hearing

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// NewMCPServer builds the MCP server exposing the open and close tools
// (C5 section 2).
func NewMCPServer(svc *Service) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "hearing", Version: "0.1.0"}, nil)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "open",
		Description: "Open a hearing session and get its audio_in address (\"host:port\", RTP/UDP), and its hearing_in URL: POST SenML packs (RFC 8428, application/senml+json) there of words already heard, records named speech (vs: the words) with the sender in bn and the time in t. Optional argument recognize: what to recognise, a list of \"speech\" (speechrecog.* events: utterances transcribed; the default) and \"dtmf\" (dtmfrecog.* events: in-band DTMF keys, digits in runs), e.g. [\"speech\",\"dtmf\"]. Optional speech_language: the session's language (ISO 639-1, e.g. \"ru\", MRCP Speech-Language), a hint passed to STT with every utterance; empty lets STT guess. Optional, the session's own instead of the deployment's: stt_model (OpenAI's model, e.g. the router's group), stt_prompt (OpenAI's prompt), onset_ms, merge_window_ms, preroll_ms (0 is none), idle_timeout_ms (how long without a packet closes the session; 0 is never). With dtmf only: dtmf_interdigit_ms (a pause this long after a key completes the run of keys), dtmf_term_char (a key, e.g. \"#\", that completes the run at once). recognize may also hold \"tones\" (tonerecog.* events: call-progress tones — ringback, busy, SIT, a beep, fax — by their frequencies and cadence); with tones only: tones_plan, the tones to know: a shipped plan's name (\"eu\", \"na\") or a plan object {\"hz_tolerance\": 15, \"tones\": [{\"name\": \"busy\", \"cadence\": [{\"hz\": [425], \"on_ms\": [350, 650], \"off_ms\": [350, 650]}]}]}.",
	}, openTool(svc))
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
	OnsetMS        int      `json:"onset_ms,omitempty"`
	MergeWindowMS  int      `json:"merge_window_ms,omitempty"`
	PrerollMS      *int     `json:"preroll_ms,omitempty"`
	IdleTimeoutMS  *int     `json:"idle_timeout_ms,omitempty"`
	// The dtmf recognizer's own, named after MRCP's Dtmf-Interdigit-Timeout
	// and Dtmf-Term-Char.
	DTMFInterDigitMS int    `json:"dtmf_interdigit_ms,omitempty"`
	DTMFTermChar     string `json:"dtmf_term_char,omitempty"`
	// The tones recognizer's own: a shipped plan's name, or a plan.
	TonesPlan any `json:"tones_plan,omitempty"`
}

type openOut struct {
	SessionID string `json:"session_id"`
	AudioIn   string `json:"audio_in"`
	HearingIn string `json:"hearing_in"`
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
			DTMFInterDigit: ms(in.DTMFInterDigitMS), DTMFTermChar: in.DTMFTermChar}
		if in.TonesPlan != nil {
			raw, err := json.Marshal(in.TonesPlan)
			if err != nil {
				return nil, openOut{}, fmt.Errorf("bad_argument: tones_plan: %v", err)
			}
			o.TonesPlan = raw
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

func closeTool(svc *Service) mcp.ToolHandlerFor[closeIn, closeOut] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in closeIn) (*mcp.CallToolResult, closeOut, error) {
		if err := svc.Close(in.SessionID); err != nil {
			return nil, closeOut{}, err
		}
		return nil, closeOut{OK: true}, nil
	}
}
