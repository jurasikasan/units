// Package mcpserver offers the resident far end's tool over MCP: load, the
// recorded leg the next INVITE is played.
package mcpserver

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/player"
	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/record"
)

// LoadIn names the leg: exactly one of pcap and url.
type LoadIn struct {
	Pcap string `json:"pcap,omitempty" jsonschema:"the recorded leg, a classic pcap, by its path inside the far end (a mounted volume)"`
	URL  string `json:"url,omitempty" jsonschema:"the recorded leg, a classic pcap, by an http(s) URL the far end GETs (artifact_store's read URL is one)"`
}

// Loader is what the tool drives: a player.
type Loader interface {
	Load(ctx context.Context, src player.Source) (*record.Record, error)
}

// New makes the far end's MCP server.
func New(l Loader, version string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "far_end", Version: version}, nil)
	mcp.AddTool(s, &mcp.Tool{
		Name: "load",
		Description: "Load the recorded leg the next INVITE is played: its 18x, early media, answer or final code " +
			"and hangup at the recorded times, its audio byte for byte. Returns once the far end listens, with what " +
			"was read from the leg (record.json: responses with at_ms, final, cancel_ms, hangup_by/_ms, media, audio_ms, audio_packets). " +
			"One call per load: a leg loaded while the previous one was not yet called replaces it; after the call " +
			"nothing answers until the next load; a second INVITE during the call gets no answer. " +
			"Refusals, the error text starting with the code: busy (a call is playing), bad_source (not exactly one " +
			"of pcap and url, or it cannot be read), bad_record (not a call leg this far end reads), not_started (SIPp did not come up).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in LoadIn) (*mcp.CallToolResult, record.Record, error) {
		rec, err := l.Load(ctx, player.Source{Pcap: in.Pcap, URL: in.URL})
		var refused *player.Error
		if errors.As(err, &refused) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: refused.Error()}}}, record.Record{}, nil
		}
		if err != nil {
			return nil, record.Record{}, err
		}
		return nil, *rec, nil
	})
	return s
}
