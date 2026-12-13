// Package mcpserver offers phone's tools over MCP (phone/CONTRACT.md §2).
// Each returns at once; what follows comes as events.
package mcpserver

import (
	"context"
	"errors"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/call"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/device"
)

type DialIn struct {
	To           string `json:"to" jsonschema:"the number to call: E.164 (+ and digits) through the trunk; with host, the Request-URI's user as given, 0-9 * # with an optional + in front"`
	From         string `json:"from,omitempty" jsonschema:"caller ID, passed on as given; the trunk's own if left out"`
	RingTimeoutS int    `json:"ring_timeout_s,omitempty" jsonschema:"how long to let it ring, seconds; the server's default if left out, capped by its maximum"`
	Route        string `json:"route,omitempty" jsonschema:"a route the phone knows by name: its digits go in front of the number; the phone's default prefix if left out. Not with host"`
	Host         string `json:"host,omitempty" jsonschema:"the IP address (IPv4 or IPv6, no name) the call goes to instead of the trunk: to as given, no prefix, no trunk credentials; left out: route, else the trunk"`
	Port         int    `json:"port,omitempty" jsonschema:"host's SIP port; 5060 if left out. Only with host"`
	Transport    string `json:"transport,omitempty" jsonschema:"udp, the only one in this revision; udp if left out. Only with host"`
	Label        string `json:"label,omitempty" jsonschema:"a name for the call (a leg: tested, alt), on every event of the call: 1 to 32 of A-Z a-z 0-9 _ -"`
}

type DialOut struct {
	CallID string `json:"call_id"`
}

type CallIn struct {
	CallID string `json:"call_id"`
}

type HangupOut struct {
	OK bool `json:"ok"`
}

type ListenIn struct {
	CallID string `json:"call_id"`
	To     string `json:"to" jsonschema:"where to send the far end's audio: host:port over UDP; empty stops it"`
}

type ListenOut struct {
	OK bool `json:"ok"`
}

type PressIn struct {
	CallID     string `json:"call_id"`
	Digits     string `json:"digits" jsonschema:"the keys to press, in order: 0-9 * # A-D, 1 to 32 of them"`
	DurationMs int    `json:"duration_ms,omitempty" jsonschema:"how long each digit is held, ms, 40 to 1000; 100 if left out"`
}

type SetRouteIn struct {
	Name   string `json:"name" jsonschema:"the route's name, what dial's route names: 1 to 32 of A-Z a-z 0-9 _ -"`
	Digits string `json:"digits" jsonschema:"what goes in front of the number when dial names this route: 0-9 * #"`
	Host   string `json:"host,omitempty" jsonschema:"the IP address (IPv4 or IPv6, no name) this route's calls go to, on the trunk's port, instead of the trunk; must be in the phone's pool (SIP_ROUTE_HOSTS); left out: the trunk"`
}

type SetRouteOut struct {
	OK       bool `json:"ok"`
	Replaced bool `json:"replaced"`
}

type RemoveRouteIn struct {
	Name string `json:"name" jsonschema:"the name a set_route gave"`
}

type RemoveRouteOut struct {
	OK      bool `json:"ok"`
	Removed bool `json:"removed"`
}

func New(d *device.Device, version string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "phone", Version: version}, nil)

	mcp.AddTool(s, &mcp.Tool{
		Name: "dial",
		Description: "Start a phone call and return its call_id before anyone answers. " +
			"What happens next comes as events on phone_events: ringing (and progress, when early media " +
			"comes up later), answered (with the audio_in socket to feed its audio), ended with a reason. " +
			"route names one of the phone's routes (SIP_ROUTES, or one set with set_route): its digits go in front of the number instead of the default " +
			"prefix, and every event of the call carries the route's name. host (with port, transport) sends the call to that address instead: " +
			"to goes into the Request-URI as given, the trunk's prefix and credentials do not; its events carry direct: true, never the address. " +
			"label, any call: a name for it on every event. Refusals include unknown_route, bad_destination (host with route, " +
			"a name for host, a transport other than udp…), bad_label, invalid_number: nothing is dialled.",
	}, func(_ context.Context, req *mcp.CallToolRequest, in DialIn) (*mcp.CallToolResult, DialOut, error) {
		id, err := d.Dial(call.DialRequest{
			To: in.To, From: in.From, RingTimeout: time.Duration(in.RingTimeoutS) * time.Second, Route: in.Route,
			Host: in.Host, Port: in.Port, Transport: in.Transport, Label: in.Label,
			Traceparent: traceparent(req),
		})
		if r := refusal(err); r != nil {
			return r, DialOut{}, nil
		}
		return nil, DialOut{CallID: id}, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "answer",
		Description: "Take a ringing inbound call: phone answers it (200 OK) and its audio flows on the call as on an outbound one. " +
			"Refusals: unknown_call (no such call_id), not_ringing (the call is outbound, already answered, or already ended).",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in CallIn) (*mcp.CallToolResult, HangupOut, error) {
		if r := refusal(d.Answer(in.CallID)); r != nil {
			return r, HangupOut{}, nil
		}
		return nil, HangupOut{OK: true}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "listen",
		Description: "Start sending the far end's audio of a call to to (host:port, UDP) as RTP, from the answer " +
			"or, when the far end plays before answering (180/183 with SDP: early media), from then on, " +
			"continuing across the answer on the same stream: " +
			"its G.711 (PCMU or PCMA, as it arrives from the trunk, no transcoding), 20 ms packets, the " +
			"call's own sequence, timestamp and one SSRC per call. One destination per call: a second " +
			"listen moves the stream to the new address; to:\"\" stops it. Sending stops with the call. " +
			"Refusals: unknown_call, not_answered (before answered, with no early media), bad_target (to not a resolvable host:port).",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in ListenIn) (*mcp.CallToolResult, ListenOut, error) {
		if r := refusal(d.Listen(in.CallID, in.To)); r != nil {
			return r, ListenOut{}, nil
		}
		return nil, ListenOut{OK: true}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "press",
		Description: "Press DTMF digits on an answered call, in order, each held duration_ms (default 100) with 100 ms between them. " +
			"Returns at once; each digit, once over, comes as phone.call.pressed with digit, method, pressed_at and duration_ms. " +
			"Sent as RFC 4733 telephone-events when the call's SDP agreed telephone-event (method rfc4733), else as the digit's two tones " +
			"in the call's G.711 (method inband); the call's own audio is held back while a digit is on the line. Presses on one call " +
			"queue and go one after another. Refusals: unknown_call, not_answered (not answered yet, early media included), " +
			"bad_digits, bad_duration, busy (8 presses already waiting).",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in PressIn) (*mcp.CallToolResult, HangupOut, error) {
		if r := refusal(d.Press(in.CallID, in.Digits, time.Duration(in.DurationMs)*time.Millisecond)); r != nil {
			return r, HangupOut{}, nil
		}
		return nil, HangupOut{OK: true}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "hangup",
		Description: "End a call: cancel it while it rings, hang up once answered. A call that already ended is not an error.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in CallIn) (*mcp.CallToolResult, HangupOut, error) {
		d.Hangup(in.CallID)
		return nil, HangupOut{OK: true}, nil
	})
	mcp.AddTool(s, &mcp.Tool{
		Name: "set_route",
		Description: "Set a route dial can name: name (1 to 32 of A-Z a-z 0-9 _ -) and digits (0-9 * #) that go in front of " +
			"the number instead of the default prefix. host, when given, is the IP its calls go to instead of the phone's trunk, " +
			"on the trunk's port; it must be in the pool the phone's configuration allows (SIP_ROUTE_HOSTS), else nothing is set. " +
			"Left out, calls go to the trunk. Setting a name again replaces its digits and its host (replaced: true); calls already dialled keep theirs. The digits are never echoed: not in this answer, " +
			"not on any event or log, which carry the name only. The phone forgets these routes when it restarts: set the route " +
			"again before dialling it. Refusals: bad_route (name or digits outside the rules, or host not an IP address), " +
			"host_not_allowed (host outside the pool; with no pool, any host), fixed_route (a route of the " +
			"phone's own configuration, SIP_ROUTES, which cannot be replaced).",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in SetRouteIn) (*mcp.CallToolResult, SetRouteOut, error) {
		replaced, err := d.SetRoute(in.Name, in.Digits, in.Host)
		if r := refusal(err); r != nil {
			return r, SetRouteOut{}, nil
		}
		return nil, SetRouteOut{OK: true, Replaced: replaced}, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "remove_route",
		Description: "Remove a route set_route set: dial naming it fails unknown_route from now on, and nothing is dialled. " +
			"A call already dialled through it goes on. Removing a name that is not set is not an error (removed: false). " +
			"Refusals: fixed_route (a route of the phone's own configuration, SIP_ROUTES, which cannot be removed).",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in RemoveRouteIn) (*mcp.CallToolResult, RemoveRouteOut, error) {
		removed, err := d.RemoveRoute(in.Name)
		if r := refusal(err); r != nil {
			return r, RemoveRouteOut{}, nil
		}
		return nil, RemoveRouteOut{OK: true, Removed: removed}, err
	})
	return s
}

// refusal turns a contract error into a tool error whose text starts with its
// code (CONTRACT.md §2.5). Anything else stays a Go error.
func refusal(err error) *mcp.CallToolResult {
	var e *call.Error
	if !errors.As(err, &e) {
		return nil
	}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: e.Error()}}}
}

func traceparent(req *mcp.CallToolRequest) string {
	if req == nil || req.Params == nil {
		return ""
	}
	tp, _ := req.Params.Meta["traceparent"].(string)
	return tp
}
