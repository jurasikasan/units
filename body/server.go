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

type stateIn struct {
	Text string `json:"text" jsonschema:"what you are doing, as somebody looking at you would put it: 'sitting at a desk, writing in a notebook'; empty: nothing in particular any more"`
}

type sleepIn struct {
	Text string `json:"text,omitempty" jsonschema:"how you sleep, as somebody looking at you would put it: 'her head on the desk'; that you are asleep is said without it"`
}

type lookIn struct {
	Organs []string `json:"organs,omitempty" jsonschema:"which senses to take in anew through: ear, eye; none named, all you have"`
}

// MCPServer is what a head sees of the body: its acts as tools — the list is
// the body's to declare, so a head lists them — and itself as a resource.
// speak_aloud is offered only by a body with a mouth, look_around by one
// with an ear or an eye, pick_up, drop, give and go by one with a space to
// ask. A held thing's tools come and go on it (hands.go).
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
			res, err := b.act(ctx, "look_around", lookIn{Organs: asked}, traceparent(req), func() (any, error) { return Looked{Asked: asked}, nil })
			l, _ := res.(Looked)
			return nil, l, err
		})
	}
	if b.Cfg.SpaceURL != "" {
		b.offerHands(srv)
		b.offerGo(srv)
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name: "set_state",
		Description: "Say what you are doing from now on, for others to see beside your looks: \"sitting at a desk, writing in a notebook\". " +
			"It goes on until you set another, clear it with an empty text, or go through an exit: change it when you stop doing it. Not for what is done at once.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in stateIn) (*mcp.CallToolResult, Doing, error) {
		text, err := CheckState(in.Text)
		if err != nil {
			return nil, Doing{}, err
		}
		res, err := b.act(ctx, "set_state", in, traceparent(req), func() (any, error) {
			s, err := b.SetState(ctx, text)
			return Doing{State: s}, err
		})
		d, _ := res.(Doing)
		return nil, d, err
	})
	mcp.AddTool(srv, &mcp.Tool{
		Name: "fall_asleep",
		Description: "Go to sleep where you are. Others see you asleep. Until you wake you perceive nothing, remember nothing of what goes on, and can do nothing but wake_up. " +
			"Your name said aloud wakes you, and so does a thing given to you or taken from you, and whatever a thing in your hands shows.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in sleepIn) (*mcp.CallToolResult, Doing, error) {
		text, err := CheckSleep(in.Text)
		if err != nil {
			return nil, Doing{}, err
		}
		res, err := b.act(ctx, "fall_asleep", in, traceparent(req), func() (any, error) { return Doing{State: b.FallAsleep(ctx, text, byItself)}, nil })
		d, _ := res.(Doing)
		return nil, d, err
	})
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "wake_up",
		Description: "Wake up now, by yourself. You are asleep: left alone you sleep on until something wakes you.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in skipIn) (*mcp.CallToolResult, Doing, error) {
		if !b.asleep() { // something else woke it first
			return nil, Doing{State: b.State()}, nil
		}
		_, err := b.act(ctx, wakeUp, in, traceparent(req), func() (any, error) {
			b.Wake(ctx, waking{by: byItself})
			return Doing{}, nil
		})
		return nil, Doing{}, err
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
		URI: NowURI, Name: "now", MIMEType: "application/json",
		Description: "What this body's senses say is so now, each in words: for the head to have before it at each thought, and not to remember.",
	}, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		raw, err := json.Marshal(b.Now(ctx))
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: NowURI, MIMEType: "application/json", Text: string(raw)}}}, nil
	})
	return srv
}

// offerHands offers what the body does with its hands, each answered when it
// is done, or with why it was not.
func (b *Body) offerHands(srv *mcp.Server) {
	hands := func(tool *mcp.Tool, do func(ctx context.Context, thing, tp string) error) {
		mcp.AddTool(srv, tool, func(ctx context.Context, req *mcp.CallToolRequest, in thingIn) (*mcp.CallToolResult, Handed, error) {
			if err := CheckThing(in.Thing); err != nil {
				return nil, Handed{}, fmt.Errorf("bad_argument: %v", err)
			}
			tp := traceparent(req)
			res, err := b.act(ctx, tool.Name, in, tp, func() (any, error) { return Handed{Thing: in.Thing}, do(ctx, in.Thing, tp) })
			h, _ := res.(Handed)
			return nil, h, err
		})
	}
	hands(&mcp.Tool{
		Name: "pick_up",
		Description: "Pick up a thing you perceive around you. Answers once it is in your hands, or with why it is not. " +
			"The tools of a thing that has some appear among yours as <thing>__<tool>, and what it shows comes to your eyes.",
	}, b.PickUp)
	hands(&mcp.Tool{
		Name:        "drop",
		Description: "Put down a thing you hold, where you are. Answers once it is down; its tools are gone from yours.",
	}, b.Drop)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "give",
		Description: "Give a thing you hold to another body where you are. Answers once they have it, or with why they do not take it.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in giveIn) (*mcp.CallToolResult, Handed, error) {
		if err := CheckThing(in.Thing); err != nil {
			return nil, Handed{}, fmt.Errorf("bad_argument: %v", err)
		}
		if err := CheckName(in.To); err != nil {
			return nil, Handed{}, fmt.Errorf("bad_argument: to: %v", err)
		}
		tp := traceparent(req)
		res, err := b.act(ctx, "give", in, tp, func() (any, error) { return Handed(in), b.Give(ctx, in.Thing, in.To, tp) })
		h, _ := res.(Handed)
		return nil, h, err
	})
}

// offerGo offers going through an exit, answered when the body is through it,
// or with why it is not. Where it is made is asked before it waits its turn: a
// body moved elsewhere meanwhile does not go by an exit of that name there.
func (b *Body) offerGo(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "go",
		Description: "Go through an exit you perceive around you, to the place it leads to, with what you hold. " +
			"Answers once you are through, or with why you are not; the place you come to you perceive. " +
			"Once through, what you were doing (set_state) is over.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in goIn) (*mcp.CallToolResult, Going, error) {
		if err := CheckExit(in.Exit); err != nil {
			return nil, Going{}, fmt.Errorf("bad_argument: exit: %v", err)
		}
		tp := traceparent(req)
		from, err := b.whereabouts(ctx, tp)
		if err != nil {
			return nil, Going{}, err
		}
		res, err := b.act(ctx, "go", in, tp, func() (any, error) { return Going(in), b.Go(ctx, from, in.Exit, tp) })
		g, _ := res.(Going)
		return nil, g, err
	})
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
