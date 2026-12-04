package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/player"
	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/record"
)

type fakeLoader struct {
	got player.Source
	err error
}

func (f *fakeLoader) Load(_ context.Context, src player.Source) (*record.Record, error) {
	f.got = src
	if f.err != nil {
		return nil, f.err
	}
	return &record.Record{Final: &record.Response{AtMs: 900, Status: 503, Phrase: "Service Unavailable"}}, nil
}

func connect(t *testing.T, l Loader) *mcp.ClientSession {
	t.Helper()
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := New(l, "test").Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestLoadReturnsTheRecord(t *testing.T) {
	l := &fakeLoader{}
	cs := connect(t, l)
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "load", Arguments: map[string]any{"url": "http://store/leg.pcap"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("refused: %+v", res.Content)
	}
	if l.got.URL != "http://store/leg.pcap" || l.got.Pcap != "" {
		t.Fatalf("source passed on: %+v", l.got)
	}
	out, _ := res.StructuredContent.(map[string]any)
	final, _ := out["final"].(map[string]any)
	if final["status"] != float64(503) || final["at_ms"] != float64(900) {
		t.Fatalf("structured content: %v", res.StructuredContent)
	}
}

func TestLoadRefusalIsAToolError(t *testing.T) {
	cs := connect(t, &fakeLoader{err: &player.Error{Code: player.CodeBusy, Msg: "a call is playing"}})
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "load", Arguments: map[string]any{"pcap": "/rec/x.pcap"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || len(res.Content) == 0 {
		t.Fatalf("not a tool error: %+v", res)
	}
	if text := res.Content[0].(*mcp.TextContent).Text; !strings.HasPrefix(text, "busy:") {
		t.Fatalf("refusal text %q does not start with its code", text)
	}
}
