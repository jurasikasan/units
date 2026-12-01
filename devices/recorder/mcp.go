package recorder

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// NewMCPServer builds the MCP server with open, relay and close (CONTRACT §2).
func NewMCPServer(svc *Service) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "recorder", Version: "0.1.0"}, nil)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "open",
		Description: "Start a recording: one RTP/UDP address (\"host:port\") per leg, PCMU (0), PCMA (8) or L16 48 kHz (96). " +
			"legs: leg names, default [\"far\", \"near\"]. name: the files' stem in artifact_store (default the session id); " +
			"space: its space. relay: {leg: \"host:port\"}, where a leg's packets go on to, byte for byte, as they came. " +
			"max_duration_ms, idle_timeout_ms (0 never) the session's own instead of the deployment's. " +
			"The recording ends with close, the idle timeout or the longest; then recorder.record-complete names its files.",
	}, openTool(svc))
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "relay",
		Description: "Send a leg's packets on to another host:port, byte for byte, from now on; to \"\" stops it.",
	}, relayTool(svc))
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "close",
		Description: "End a recording: the legs stop taking packets, each leg's track and the mix are stored as WAV, and the record is answered — the same that recorder.record-complete carries.",
	}, closeTool(svc))
	return srv
}

type openIn struct {
	Legs          []string          `json:"legs,omitempty"`
	Name          string            `json:"name,omitempty"`
	Space         string            `json:"space,omitempty"`
	Relay         map[string]string `json:"relay,omitempty"`
	MaxDurationMS int               `json:"max_duration_ms,omitempty"`
	IdleTimeoutMS *int              `json:"idle_timeout_ms,omitempty"`
}

type openOut struct {
	SessionID string `json:"session_id"`
	Legs      []Leg  `json:"legs"`
}

type relayIn struct {
	SessionID string `json:"session_id"`
	Leg       string `json:"leg"`
	To        string `json:"to"`
}

type okOut struct {
	OK bool `json:"ok"`
}

type closeIn struct {
	SessionID string `json:"session_id"`
}

func openTool(svc *Service) mcp.ToolHandlerFor[openIn, openOut] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in openIn) (*mcp.CallToolResult, openOut, error) {
		o := Options{Legs: in.Legs, Name: in.Name, Space: in.Space, Relay: in.Relay,
			MaxDuration: time.Duration(in.MaxDurationMS) * time.Millisecond}
		if in.IdleTimeoutMS != nil {
			d := time.Duration(*in.IdleTimeoutMS) * time.Millisecond
			o.IdleTimeout = &d
		}
		id, legs, err := svc.Open(ctx, o, traceparent(req))
		if err != nil {
			return nil, openOut{}, err
		}
		return nil, openOut{SessionID: id, Legs: legs}, nil
	}
}

func relayTool(svc *Service) mcp.ToolHandlerFor[relayIn, okOut] {
	return func(_ context.Context, _ *mcp.CallToolRequest, in relayIn) (*mcp.CallToolResult, okOut, error) {
		if err := svc.Relay(in.SessionID, in.Leg, in.To); err != nil {
			return nil, okOut{}, err
		}
		return nil, okOut{OK: true}, nil
	}
}

func closeTool(svc *Service) mcp.ToolHandlerFor[closeIn, Record] {
	return func(_ context.Context, _ *mcp.CallToolRequest, in closeIn) (*mcp.CallToolResult, Record, error) {
		rec, err := svc.Close(in.SessionID)
		if err != nil {
			return nil, Record{}, err
		}
		return nil, rec, nil
	}
}

// traceparent is the W3C traceparent in the MCP call's _meta (contracts/events.md).
func traceparent(req *mcp.CallToolRequest) string {
	if req == nil || req.Params == nil {
		return ""
	}
	tp, _ := req.Params.Meta["traceparent"].(string)
	return tp
}
