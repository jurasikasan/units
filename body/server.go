package body

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// SelfURI is the resource a head reads the body's own description from.
const SelfURI = "body://self"

type speakIn struct {
	Text string `json:"text" jsonschema:"the words to say aloud, as they are to be said"`
}

type skipIn struct{}

type thingIn struct {
	Thing string `json:"thing" jsonschema:"the thing, by its id: what space calls it, the part of urn:thing:<id>: you perceived it by"`
}

type giveIn struct {
	Thing string `json:"thing" jsonschema:"the thing, by its id"`
	To    string `json:"to" jsonschema:"whom to give it to: another body, by its name"`
}

type goIn struct {
	Exit string `json:"exit" jsonschema:"the exit, by its name: what space calls it, the last part of urn:space:<place>:<exit>: you perceived it by"`
}

type lookIn struct {
	Organs []string `json:"organs,omitempty" jsonschema:"which senses to take in anew through: ear, eye; none named, all you have"`
}

// MCPServer is what a head sees of the body: its acts as tools — the list is
// the body's to declare, so a head lists them — and itself as a resource.
// speak_aloud is offered only by a body with a mouth, look_around by one
// with an ear or an eye. A held thing's tools come and go on it (hands.go).
// What of all these the head sees and may call is the filter's (tools.go).
func (b *Body) MCPServer() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "body", Title: "Body " + b.Cfg.Name, Version: Version}, nil)
	srv.AddReceivingMiddleware(b.filterTools)
	if b.speaking != nil {
		mcp.AddTool(srv, &mcp.Tool{
			Name: "speak_aloud",
			Description: "Say something aloud. Whoever is within earshot hears it, as sound. " +
				"Answers once it has been said: spoken is what went out, listeners how many ears it reached (0: nobody was there to hear). " +
				"Text with no letter or digit (\"?\", \"...\") is not said: an error, nothing to say aloud.",
		}, func(ctx context.Context, req *mcp.CallToolRequest, in speakIn) (*mcp.CallToolResult, Spoken, error) {
			tp := traceparent(req)
			if m, ok := metaPhrase(req.Params.Meta); ok && (m.More || m.Stop || b.hasPhrase(m.ID)) {
				s, err := b.speakPhrase(ctx, m, in.Text, tp)
				return nil, s, err
			}
			res, err := b.act(ctx, "speak_aloud", in, tp, func() (any, error) { return b.SpeakAloud(ctx, in.Text, tp) })
			s, _ := res.(Spoken)
			return nil, s, err
		})
	}
	if b.organs.ear != nil || b.organs.eye != nil {
		mcp.AddTool(srv, &mcp.Tool{
			Name: "look_around",
			Description: "Take in anew what is around you, through your senses (ear, eye; all of them when none named): " +
				"whatever is there comes to you as what you perceive next, on its own time. Answers at once with the senses asked.",
		}, func(ctx context.Context, req *mcp.CallToolRequest, in lookIn) (*mcp.CallToolResult, Looked, error) {
			asked, err := b.perceiving(in.Organs)
			if err != nil {
				return nil, Looked{}, err
			}
			res, err := b.act(ctx, "look_around", lookIn{Organs: asked}, traceparent(req), func() (any, error) { return Looked{Asked: asked, Hands: b.inHands()}, nil })
			l, _ := res.(Looked)
			return nil, l, err
		})
	}
	hands := func(tool *mcp.Tool) {
		mcp.AddTool(srv, tool, func(ctx context.Context, req *mcp.CallToolRequest, in thingIn) (*mcp.CallToolResult, Handed, error) {
			if err := CheckThing(in.Thing); err != nil {
				return nil, Handed{}, fmt.Errorf("bad_argument: %v", err)
			}
			res, err := b.act(ctx, tool.Name, in, traceparent(req), func() (any, error) { return Handed{Thing: in.Thing}, nil })
			h, _ := res.(Handed)
			return nil, h, err
		})
	}
	hands(&mcp.Tool{
		Name: "pick_up",
		Description: "Pick up a thing you perceive around you. Whether it comes to your hands is the world's: " +
			"when it does, its tools appear among yours as <thing>__<tool>, and what it shows comes to your eyes. Answers at once.",
	})
	hands(&mcp.Tool{
		Name:        "drop",
		Description: "Put down a thing you hold. When it leaves your hands, its tools are gone from yours. Answers at once.",
	})
	mcp.AddTool(srv, &mcp.Tool{
		Name: "give",
		Description: "Give a thing you hold to another body. Whether they take it is the world's: " +
			"when it leaves your hands, its tools are gone from yours. Answers at once.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in giveIn) (*mcp.CallToolResult, Handed, error) {
		if err := CheckThing(in.Thing); err != nil {
			return nil, Handed{}, fmt.Errorf("bad_argument: %v", err)
		}
		if err := CheckName(in.To); err != nil {
			return nil, Handed{}, fmt.Errorf("bad_argument: to: %v", err)
		}
		res, err := b.act(ctx, "give", in, traceparent(req), func() (any, error) { return Handed(in), nil })
		h, _ := res.(Handed)
		return nil, h, err
	})
	mcp.AddTool(srv, &mcp.Tool{
		Name: "go",
		Description: "Go through an exit you perceive around you, to the place it leads to, with what you hold. " +
			"Whether it leads anywhere is the world's: when it does, you perceive that place next. Answers at once.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in goIn) (*mcp.CallToolResult, Going, error) {
		if err := CheckExit(in.Exit); err != nil {
			return nil, Going{}, fmt.Errorf("bad_argument: exit: %v", err)
		}
		res, err := b.act(ctx, "go", in, traceparent(req), func() (any, error) { return Going(in), nil })
		g, _ := res.(Going)
		return nil, g, err
	})
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "skip_turn",
		Description: "Do nothing this turn, on purpose: wait for what comes next.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in skipIn) (*mcp.CallToolResult, Skipped, error) {
		_, err := b.act(ctx, "skip_turn", in, traceparent(req), func() (any, error) { return Skipped{Skipped: true}, nil })
		return nil, Skipped{Skipped: true}, err
	})
	srv.AddResource(&mcp.Resource{
		URI: SelfURI, Name: "self", MIMEType: "application/json",
		Description: "This body as an observer perceives it, and where its senses take input.",
	}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		raw, err := json.Marshal(b.Self())
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: SelfURI, MIMEType: "application/json", Text: string(raw)}}}, nil
	})
	srv.AddResource(&mcp.Resource{
		URI: HandsURI, Name: "hands", MIMEType: "application/json",
		Description: "What this body's hands hold now, each thing by the id drop and give take; null when nobody tells it.",
	}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		raw, err := json.Marshal(b.hands.Load())
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: HandsURI, MIMEType: "application/json", Text: string(raw)}}}, nil
	})
	return srv
}

// mcpHandler serves the body's MCP: streamable HTTP, stateless, JSON
// responses. Its server is the body's one: a held thing's tools are put on it
// and taken off. A call's handler is cancelled when its caller cancels it:
// on MCP 2026-07-28 the POST is the request's whole life, so its caller
// closing it is the cancel (UNIT-232).
func (b *Body) mcpHandler() http.Handler {
	srv := b.MCPServer()
	b.srv = srv
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, PropagateRequestCancellation: true})
}

// traceparent reads the W3C traceparent of an MCP call from its _meta.
func traceparent(req *mcp.CallToolRequest) string {
	if req == nil || req.Params == nil {
		return ""
	}
	tp, _ := req.Params.Meta["traceparent"].(string)
	return tp
}
