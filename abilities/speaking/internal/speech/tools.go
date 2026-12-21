package speech

import (
	"context"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type openArgs struct {
	To        string  `json:"to"`
	VoiceName string  `json:"voice_name"`
	Codec     *string `json:"codec,omitempty"`
}

type openResult struct {
	SessionID string `json:"session_id"`
}

type speakArgs struct {
	SessionID string `json:"session_id"`
	Text      string `json:"text"`
	// SynthesisTimeoutMS is how long the line may wait for a piece of this
	// phrase's audio before the phrase fails (C4 §2.2); absent, the session's.
	SynthesisTimeoutMS *int `json:"synthesis_timeout_ms,omitempty"`
	// KillOnBargeIn false keeps the phrase playing through barge_in_occurred
	// (MRCP's Kill-On-Barge-In, C4 §2.2); absent, true.
	KillOnBargeIn *bool `json:"kill_on_barge_in,omitempty"`
	// VoiceName is this phrase's voice, overriding the session's for this
	// request only (MRCP Voice-Name per SPEAK, RFC 6787 §8.4.6; C4 §2.2).
	VoiceName *string `json:"voice_name,omitempty"`
	// More leaves the utterance open for append (C4 §2.2); absent, false.
	More bool `json:"more,omitempty"`
}

type appendArgs struct {
	SessionID string `json:"session_id"`
	RequestID string `json:"request_id"`
	Text      string `json:"text"`
	// More keeps the utterance open for another append; absent or false
	// closes it.
	More bool `json:"more,omitempty"`
}

type speakResult struct {
	RequestID string `json:"request_id"`
}

type sessionArgs struct {
	SessionID string `json:"session_id"`
}

type okResult struct {
	OK bool `json:"ok"`
}

// Server builds the mcp.Server with the open / speak / append / stop /
// barge_in_occurred / close tools (C4 §1–2; MRCPv2's synthesizer verbs, RFC 6787 §8).
// A tool error is an MCP tool error (isError: true) whose text starts with
// the code from C4 §2.5.
func Server(sp *Speech) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "speech",
		Title:   "Speech",
		Version: Version,
	}, nil)

	mcp.AddTool[openArgs, openResult](srv, &mcp.Tool{
		Name: "open",
		Description: "Open a speaking session: from now on, audio is sent to to " +
			"(UDP host:port) in voice_name (MRCP Voice-Name). Codec is optional; L16 (48 kHz PCM) is the only one.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in openArgs) (*mcp.CallToolResult, openResult, error) {
		codec := ""
		if in.Codec != nil {
			codec = *in.Codec
		}
		id, err := sp.Open(ctx, in.To, in.VoiceName, codec, traceparent(req))
		if err != nil {
			return nil, openResult{}, err
		}
		return nil, openResult{SessionID: id}, nil
	})

	mcp.AddTool[speakArgs, speakResult](srv, &mcp.Tool{
		Name: "speak",
		Description: "SPEAK: speak text on an open session. Requests play in the order they were made; every request gets exactly one speak-complete event. " +
			"Text with no letter or digit (\"?\", \"...\", \"\") is refused, nothing_to_say: there is nothing to say aloud. " +
			"synthesis_timeout_ms (optional) is how long the line may wait for a piece of this phrase's audio: past it the phrase ends, cause error, and the next one plays. " +
			"kill_on_barge_in (optional, default true): false keeps this phrase playing through barge_in_occurred. " +
			"voice_name (optional, <engine>_<voice>, MRCP Voice-Name) is this phrase's voice only: the session's voice stays for the next speak without one, and the audio goes on in the same RTP stream; not that shape is unknown_voice. " +
			"more (optional, default false): the phrase stays open and grows by append; its sentences play as each is complete, the rest at the close; one speak-complete for the whole.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in speakArgs) (*mcp.CallToolResult, speakResult, error) {
		var opt SpeakOptions
		if in.SynthesisTimeoutMS != nil {
			if *in.SynthesisTimeoutMS <= 0 {
				return nil, speakResult{}, fmt.Errorf("bad_argument: synthesis_timeout_ms must be positive, got %d", *in.SynthesisTimeoutMS)
			}
			opt.SynthesisTimeout = time.Duration(*in.SynthesisTimeoutMS) * time.Millisecond
		}
		opt.KeepOnBargeIn = in.KillOnBargeIn != nil && !*in.KillOnBargeIn
		if in.VoiceName != nil {
			if *in.VoiceName == "" {
				return nil, speakResult{}, fmt.Errorf("unknown_voice: \"\" is not <engine>_<voice>")
			}
			opt.Voice = *in.VoiceName
		}
		opt.More = in.More
		rid, err := sp.SpeakWith(in.SessionID, in.Text, opt)
		if err != nil {
			return nil, speakResult{}, err
		}
		return nil, speakResult{RequestID: rid}, nil
	})

	mcp.AddTool[appendArgs, okResult](srv, &mcp.Tool{
		Name: "append",
		Description: "Add text to a phrase a speak with more left open: any text, half a word too; a sentence plays once its end and the space after it have come. " +
			"more true keeps it open; absent or false closes it, and the rest plays. A phrase closed, cut (barge_in_occurred, stop), over, or left without an append past the append timeout is not_open: nothing of this text is played.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appendArgs) (*mcp.CallToolResult, okResult, error) {
		if err := sp.Append(in.SessionID, in.RequestID, in.Text, in.More); err != nil {
			return nil, okResult{}, err
		}
		return nil, okResult{OK: true}, nil
	})

	mcp.AddTool[sessionArgs, okResult](srv, &mcp.Tool{
		Name:        "stop",
		Description: "STOP: what is playing is cut, what is queued is dropped, the session stays. Each affected request gets its speak-complete (cause cancelled) before this returns.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in sessionArgs) (*mcp.CallToolResult, okResult, error) {
		if err := sp.Stop(in.SessionID); err != nil {
			return nil, okResult{}, err
		}
		return nil, okResult{OK: true}, nil
	})

	mcp.AddTool[sessionArgs, okResult](srv, &mcp.Tool{
		Name:        "barge_in_occurred",
		Description: "BARGE-IN-OCCURRED: the other side started talking. The same cut as stop, cause barge-in, of every request whose speak did not set kill_on_barge_in false; those play on.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in sessionArgs) (*mcp.CallToolResult, okResult, error) {
		if err := sp.BargeInOccurred(in.SessionID); err != nil {
			return nil, okResult{}, err
		}
		return nil, okResult{OK: true}, nil
	})

	mcp.AddTool[sessionArgs, okResult](srv, &mcp.Tool{
		Name:        "close",
		Description: "End an open session: what is playing is cut, what is queued is dropped. Closing a closed session is ok.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in sessionArgs) (*mcp.CallToolResult, okResult, error) {
		if err := sp.Close(in.SessionID); err != nil {
			return nil, okResult{}, err
		}
		return nil, okResult{OK: true}, nil
	})

	return srv
}

// traceparent is the W3C traceparent of the open call, from the MCP call's
// metadata (C0 §5). Empty when the call carries none: then the session's
// events have no ce_traceparent at all, never a made-up value.
func traceparent(req *mcp.CallToolRequest) string {
	if req == nil || req.Params == nil {
		return ""
	}
	tp, _ := req.Params.Meta["traceparent"].(string)
	return tp
}
