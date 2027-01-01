package proprioception

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type openIn struct {
	IdleTimeoutMS *int `json:"idle_timeout_ms,omitempty" jsonschema:"how long without a pack closes the session; 0 is never"`
}

type openOut struct {
	SessionID        string `json:"session_id"`
	ProprioceptionIn string `json:"proprioception_in"`
}

type closeIn struct {
	SessionID string `json:"session_id"`
}

type closeOut struct {
	OK bool `json:"ok"`
}

// NewMCPServer offers open and close (CONTRACT §1).
func NewMCPServer(svc *Service, version string) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "proprioception", Version: version}, nil)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "open",
		Description: "Open a session, one to a body, and get its proprioception_in URL: POST SenML packs (RFC 8428, application/senml+json) there, " +
			"all the hands hold in one pack each time it changes (a hands record, its v how many; a held record of each thing), " +
			"what somebody else did to them (put, taken), and what is felt in words already (description).",
	}, func(_ context.Context, req *mcp.CallToolRequest, in openIn) (*mcp.CallToolResult, openOut, error) {
		var idle *time.Duration
		if in.IdleTimeoutMS != nil {
			d := time.Duration(*in.IdleTimeoutMS) * time.Millisecond
			idle = &d
		}
		tp := ""
		if req != nil && req.Params != nil {
			tp, _ = req.Params.Meta["traceparent"].(string)
		}
		id, url, err := svc.Open(idle, tp)
		return nil, openOut{SessionID: id, ProprioceptionIn: url}, err
	})
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "close",
		Description: "Close a session: proprioception_in takes no more, then session-closed.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in closeIn) (*mcp.CallToolResult, closeOut, error) {
		err := svc.Close(in.SessionID)
		return nil, closeOut{OK: err == nil}, err
	})
	return srv
}
