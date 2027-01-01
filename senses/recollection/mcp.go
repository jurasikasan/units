package recollection

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type openIn struct {
	Name   string   `json:"name" jsonschema:"the character: a-z, 0-9, _ and -; its body's name by default names the stream followed"`
	Owner  string   `json:"owner" jsonschema:"whose memory is asked: the owner's uuid in memory"`
	Senses []string `json:"senses,omitempty" jsonschema:"the streams of what it perceives; default body_<name>_events"`
}

type openOut struct {
	Events string `json:"events"`
}

type closeIn struct {
	Name string `json:"name"`
}

type closeOut struct {
	OK bool `json:"ok"`
}

// NewMCPServer exposes open and close (CONTRACT §2).
func NewMCPServer(svc *Service, version string) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: Channel, Version: version}, nil)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "open",
		Description: "Have a character recollect: what its other senses tell brings up what its memory holds of it, " +
			"told on the stream answered in events. Opening the same again changes nothing, so it may be repeated.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in openIn) (*mcp.CallToolResult, openOut, error) {
		stream, err := svc.Open(ctx, in.Name, in.Owner, in.Senses)
		return nil, openOut{Events: stream}, err
	})
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "close",
		Description: "Have a character recollect no more.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in closeIn) (*mcp.CallToolResult, closeOut, error) {
		err := svc.Close(ctx, in.Name)
		return nil, closeOut{OK: err == nil}, err
	})
	return srv
}
