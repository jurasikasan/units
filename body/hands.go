package body

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Hands (CONTRACT §2.8): what the body holds, and how much fits. A thing may
// be an MCP server over streamable HTTP — a phone, a chat, a ready-made
// server with only tools: the body keeps one MCP client per such thing,
// offers its tools on its own /mcp under the thing's prefix (<thing>__<tool>),
// records every call as its act, and carries what the thing shows — its
// resources, as they are updated — to its eye, the thing named as the source
// (urn:thing:<id>:). Where a thing is and who has it is space's: the body asks
// it what it holds (reach.go). On a host with no space, whoever runs it is the one
// who knows, and tells the body (Put, Take, PutAll, Untell).

// DefaultThingCheck is how often a held thing is asked for its tools: how
// soon one gone silent is noticed, and a changed list seen without a word.
const DefaultThingCheck = 10 * time.Second

// cutGrace is what the word of a call cut short has to reach the thing in.
const cutGrace = time.Second

// thingSep joins a thing's id and its tool's name on the body's /mcp.
const thingSep = "__"

// thingPattern is a thing's id, named as a location is: 2–32 of a-z0-9_-, a
// letter first. toolPattern is a function name as OpenAI and LiteLLM take it,
// the thing's prefix included.
var (
	thingPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)
	toolPattern  = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
)

// CheckThing: a thing's id is 2–32 of lower-case letters, digits, '_' and
// '-', a letter first.
func CheckThing(id string) error {
	if !thingPattern.MatchString(id) {
		return fmt.Errorf("%q: a thing is 2–32 of lower-case letters, digits, '_' and '-', a letter first", id)
	}
	return nil
}

// CheckExit: an exit is named as a thing is.
func CheckExit(name string) error {
	if !thingPattern.MatchString(name) {
		return fmt.Errorf("%q: an exit is 2–32 of lower-case letters, digits, '_' and '-', a letter first", name)
	}
	return nil
}

// ThingURN is a thing's identity as a source: the same space uses for the
// thing lying in a location.
func ThingURN(id string) string { return "urn:thing:" + id + ":" }

// Given is a thing as its holder is told it: what it
// looks like in words and, when it can be used, where its MCP is and the
// headers it is reached with (kept in memory only, never told). By is who
// gave it; empty, nobody did.
type Given struct {
	ID          string            `json:"id,omitempty"`
	Description string            `json:"description,omitempty"`
	MCP         string            `json:"mcp,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	By          string            `json:"by,omitempty"`
}

// Held is a thing as GET /bodies/{name} tells it: never its headers.
type Held struct {
	ID          string `json:"id"`
	Description string `json:"description,omitempty"`
	// MCP is where it is reached; empty: a thing with no tools now.
	MCP string `json:"mcp,omitempty"`
	// Answers: its client is connected and its tools are on the body's /mcp.
	Answers bool `json:"answers"`
	// Tools are its tools as the head sees them: <thing>__<tool>.
	Tools  []string         `json:"tools"`
	Counts map[string]int64 `json:"counts,omitempty"`
}

type thingCounts struct {
	Connects atomic.Int64 // its client connected (again)
	Lost     atomic.Int64 // it stopped answering
	LeftOut  atomic.Int64 // tools of its last list left out: name too long or not a function name, or a schema the body cannot offer
	Updates  atomic.Int64 // notifications/resources/updated
	Posted   atomic.Int64 // records passed on to an organ's ready bus
	Dropped  atomic.Int64 // contents not passed on: of another type, or the organ closed or missing
	Errors   atomic.Int64 // subscribe and read failures
}

func (c *thingCounts) snapshot() map[string]int64 {
	return map[string]int64{"connects": c.Connects.Load(), "lost": c.Lost.Load(), "tools_left_out": c.LeftOut.Load(),
		"updates": c.Updates.Load(), "posted": c.Posted.Load(), "dropped": c.Dropped.Load(), "errors": c.Errors.Load()}
}

// thing is one held thing and its client.
type thing struct {
	id      string
	mcp     string
	headers map[string]string
	n       thingCounts

	gone   context.Context // ends when it is let go
	cancel context.CancelFunc
	done   chan struct{}
	calls  atomic.Int64  // calls of its tools under way
	cut    atomic.Bool   // one was cut short by its being let go
	lost   chan struct{} // a call failed below the tool: connect again
	look   chan struct{} // tools/list_changed or resources/list_changed came

	mu      sync.Mutex
	looks   string    // its description
	since   time.Time // in the hands since then, as space has it
	cs      *mcp.ClientSession
	listed  string   // the last tool list mounted, as JSON: unchanged, nothing is redone
	mounted []string // its tools on the body's /mcp
}

func (t *thing) session() *mcp.ClientSession {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cs
}

func (t *thing) view() Held {
	t.mu.Lock()
	defer t.mu.Unlock()
	tools := append([]string{}, t.mounted...)
	sort.Strings(tools)
	h := Held{ID: t.id, Description: t.looks, MCP: t.mcp, Answers: t.cs != nil, Tools: tools}
	if t.mcp != "" {
		h.Counts = t.n.snapshot()
	}
	return h
}

func (t *thing) described() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.looks
}

func poke(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// check holds a thing told to its shape.
func (g *Given) check() error {
	if err := CheckThing(g.ID); err != nil {
		return fmt.Errorf("bad_argument: thing: %v", err)
	}
	g.Description = strings.Join(strings.Fields(g.Description), " ")
	if g.MCP == "" {
		if len(g.Headers) > 0 {
			return errors.New("bad_argument: headers without an mcp")
		}
		return nil
	}
	u, err := url.Parse(g.MCP)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("bad_argument: mcp %q is not an http(s) URL", g.MCP)
	}
	for k := range g.Headers {
		if k == "" || strings.ContainsAny(k, " :\r\n") {
			return fmt.Errorf("bad_argument: header %q", k)
		}
	}
	return nil
}

// ErrFull is a gift the hands have no room for.
var ErrFull = errors.New("full")

// full: the hands take no more of what one is given. Under handsMu, as the
// three after it.
func (b *Body) full() bool { return b.Cfg.Hands > 0 && len(b.held) >= b.Cfg.Hands }

func (b *Body) heldIDs() []string { return slices.Sorted(maps.Keys(b.held)) }

// have puts a thing into the hands, its client connected on its own time and
// its tools offered once it answers; one held already is described anew, and
// reached anew when it is reached otherwise. fresh: it was not held.
func (b *Body) have(g Given) (fresh bool, err error) {
	if b.lifeCtx == nil || b.lifeCtx.Err() != nil {
		return false, errors.New("the body is not alive")
	}
	b.told = true
	old := b.held[g.ID]
	if old != nil {
		if old.mcp == g.MCP && maps.Equal(old.headers, g.Headers) {
			old.mu.Lock()
			old.looks = g.Description
			old.mu.Unlock()
			return false, nil
		}
		b.release(old)
	}
	ctx, cancel := context.WithCancel(b.lifeCtx)
	t := &thing{id: g.ID, mcp: g.MCP, headers: g.Headers, looks: g.Description, gone: ctx, cancel: cancel, done: make(chan struct{}),
		lost: make(chan struct{}, 1), look: make(chan struct{}, 1)}
	b.held[g.ID] = t
	if t.mcp == "" {
		close(t.done)
	} else {
		go func() { defer close(t.done); b.carry(ctx, t) }()
	}
	b.Log.Info("hands: holds", "thing", g.ID, "description", g.Description, "mcp", g.MCP)
	return old == nil, nil
}

// holds is what the hands hold, whole, as space answered: what they had beside it
// goes, what they lacked comes. What came or went since its last answer, but by
// the body's own act, happened to the body: its sense is told, and it wakes one
// who sleeps. The first answer is how things are.
func (b *Body) holds(hs []holding) error {
	want := map[string]bool{}
	for i := range hs {
		if err := hs[i].check(); err != nil {
			return fmt.Errorf("space: %v", err)
		}
		want[hs[i].ID] = true
	}
	told := func(context.Context) {}
	b.stateLock.Lock()
	defer b.stateLock.Unlock()
	defer func() { told(context.Background()) }()
	b.handsMu.Lock()
	defer b.handsMu.Unlock()
	first, was := !b.told, b.inHands()
	var news []change
	var why []waking
	for _, id := range b.heldIDs() {
		if want[id] {
			continue
		}
		t := b.held[id]
		if id != b.own {
			news, why = append(news, change{What: "taken", Thing: inHand{ID: id, Description: t.described()}}), append(why, wasTaken(id))
		}
		b.release(t)
		b.Log.Info("hands: gone", "thing", id)
	}
	for _, h := range hs {
		old := b.held[h.ID]
		if _, err := b.have(h.Given); err != nil {
			return err
		}
		came := old == nil || !old.since.Equal(h.Since) // out of the hands and back is come too
		b.held[h.ID].since = h.Since
		if came && (h.ID != b.own || h.By != "") {
			news, why = append(news, change{What: "put", Thing: inHand{ID: h.ID, Description: h.Description}, By: h.By}), append(why, wasPut(h.Given))
		}
	}
	b.told = true
	if first {
		news = nil
	}
	if len(news) > 0 {
		if t := b.wakes(why[0]); t != nil {
			told = t
		}
	}
	if first || len(news) > 0 || !slices.Equal(was, b.inHands()) {
		b.changed(news...)
	}
	return nil
}

// wasPut and wasTaken are what wakes one whose hands were touched.
func wasPut(g Given) waking {
	if g.By != "" {
		return waking{by: byHand, source: "urn:body:" + g.By + ":", why: g.By + " gave you the " + g.ID}
	}
	return waking{by: byHand, why: "the " + g.ID + " was put in your hand"}
}

func wasTaken(id string) waking {
	return waking{by: byHand, why: "the " + id + " was taken from your hand"}
}

// Put is a thing come to the body's hands by somebody else's doing: given by
// another (By), and refused when they are full (ErrFull), or put there by the
// world, whose word is never refused. One held already is told anew. One put
// into a sleeper's hands wakes it.
func (b *Body) Put(g Given) (fresh bool, err error) {
	if err := g.check(); err != nil {
		return false, err
	}
	told := func(context.Context) {}
	b.stateLock.Lock() // it may wake the body, and what it was told of it goes in one
	defer b.stateLock.Unlock()
	defer func() { told(context.Background()) }()
	b.handsMu.Lock()
	defer b.handsMu.Unlock()
	was := b.held[g.ID]
	if g.By != "" && was == nil && b.full() {
		return false, ErrFull
	}
	if was != nil && was.described() == g.Description && was.mcp == g.MCP && maps.Equal(was.headers, g.Headers) {
		return false, nil
	}
	if fresh, err = b.have(g); err != nil {
		return false, err
	}
	if fresh {
		if t := b.wakes(wasPut(g)); t != nil {
			told = t
		}
		b.changed(change{What: "put", Thing: inHand{ID: g.ID, Description: g.Description}, By: g.By})
	} else {
		b.changed()
	}
	return fresh, nil
}

// Take is a thing gone from the body's hands by nobody's act of its own: its
// tools off /mcp, its client closed. false: it held none of that id.
func (b *Body) Take(id string) bool {
	told := func(context.Context) {}
	b.stateLock.Lock()
	defer b.stateLock.Unlock()
	defer func() { told(context.Background()) }()
	b.handsMu.Lock()
	defer b.handsMu.Unlock()
	t := b.held[id]
	if t == nil {
		return false
	}
	looks := t.described()
	b.release(t)
	b.Log.Info("hands: taken", "thing", id)
	if t := b.wakes(wasTaken(id)); t != nil {
		told = t
	}
	b.changed(change{What: "taken", Thing: inHand{ID: id, Description: looks}})
	return true
}

// PutAll is all the body holds, told whole: what it has beside it goes, what
// it lacks comes. It is how things are, not something that happened.
func (b *Body) PutAll(gs []Given) error {
	if gs == nil {
		return errors.New("bad_argument: things is all the body holds, [] when nothing")
	}
	want := map[string]bool{}
	for i := range gs {
		if err := gs[i].check(); err != nil {
			return err
		}
		if want[gs[i].ID] {
			return fmt.Errorf("bad_argument: %s is told twice", gs[i].ID)
		}
		want[gs[i].ID] = true
	}
	b.handsMu.Lock()
	defer b.handsMu.Unlock()
	told, was := b.told, b.inHands()
	for id, t := range b.held {
		if !want[id] {
			b.release(t)
		}
	}
	for _, g := range gs {
		if _, err := b.have(g); err != nil {
			return err
		}
	}
	b.told = true
	if !told || !slices.Equal(was, b.inHands()) {
		b.Log.Info("hands: told all they hold", "things", b.heldIDs())
		b.changed()
	}
	return nil
}

// Untell: the body is in no world now; what it holds is nobody's to say.
func (b *Body) Untell() {
	b.handsMu.Lock()
	defer b.handsMu.Unlock()
	if !b.told {
		return
	}
	for _, t := range b.held {
		b.release(t)
	}
	b.told = false
	b.Log.Info("hands: nobody tells what they hold")
	b.changed()
}

// release stops a thing's client and forgets it; under handsMu.
func (b *Body) release(t *thing) {
	delete(b.held, t.id)
	t.cancel()
	<-t.done
}

// dropAll lets every thing go: the body is going.
func (b *Body) dropAll() {
	b.handsMu.Lock()
	defer b.handsMu.Unlock()
	for _, t := range b.held {
		b.release(t)
	}
}

// HeldThings is what the body holds, by id; nil when nobody says.
func (b *Body) HeldThings() []Held {
	b.handsMu.Lock()
	defer b.handsMu.Unlock()
	if !b.told {
		return nil
	}
	out := []Held{}
	for _, id := range b.heldIDs() {
		out = append(out, b.held[id].view())
	}
	return out
}

// carry keeps a thing's client until ctx ends: connected, its tools mounted,
// its resources subscribed; when it stops answering, its tools come off and
// it is asked again every Retry.
func (b *Body) carry(ctx context.Context, t *thing) {
	for {
		answered, err := b.carryOnce(ctx, t)
		b.unmount(t)
		if ctx.Err() != nil {
			return
		}
		if answered {
			t.n.Lost.Add(1)
			b.Log.Warn("hands: a thing stopped answering, its tools put away", "thing", t.id, "err", errText(err))
		} else {
			b.Log.Warn("hands: a thing does not answer", "thing", t.id, "err", errText(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(b.Cfg.Retry):
		}
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// headerTransport adds a thing's headers to every request to it.
type headerTransport struct {
	headers map[string]string
	next    http.RoundTripper
}

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h.headers {
		r.Header.Set(k, v)
	}
	return h.next.RoundTrip(r)
}

// carryOnce connects to the thing and keeps it until it fails or ctx ends.
// answered: it was connected and its tools listed.
func (b *Body) carryOnce(ctx context.Context, t *thing) (bool, error) {
	updates := make(chan string, 64)
	client := mcp.NewClient(&mcp.Implementation{Name: "body", Title: "Body " + b.Cfg.Name, Version: Version}, &mcp.ClientOptions{
		ToolListChangedHandler:     func(context.Context, *mcp.ToolListChangedRequest) { poke(t.look) },
		ResourceListChangedHandler: func(context.Context, *mcp.ResourceListChangedRequest) { poke(t.look) },
		ResourceUpdatedHandler: func(_ context.Context, req *mcp.ResourceUpdatedNotificationRequest) {
			if req.Params == nil {
				return
			}
			t.n.Updates.Add(1)
			select {
			case updates <- req.Params.URI:
			default:
				t.n.Dropped.Add(1) // the body is behind: this one is not read
			}
		},
	})
	hc := &http.Client{Transport: headerTransport{headers: t.headers, next: http.DefaultTransport}}
	cctx, cancel := context.WithTimeout(ctx, b.Cfg.ThingCheck)
	cs, err := client.Connect(cctx, &mcp.StreamableClientTransport{Endpoint: t.mcp, HTTPClient: hc, MaxRetries: -1}, nil)
	cancel()
	if err != nil {
		return false, err
	}
	// Closing waits for what is under way, so whoever takes the thing out of the
	// hand does not wait for it. A call cut short goes first: the SDK tells the
	// thing of it on its own time, and no more once the client is closing.
	defer func() {
		go func() {
			if t.calls.Load() > 0 || t.cut.Load() {
				time.Sleep(cutGrace)
			}
			_ = cs.Close()
		}()
	}()
	if err := b.mount(ctx, t, cs); err != nil {
		return false, err
	}
	t.mu.Lock()
	t.cs = cs
	t.mu.Unlock()
	t.n.Connects.Add(1)
	b.Log.Info("hands: a thing answers, its tools offered", "thing", t.id, "tools", t.view().Tools)
	subscribed := map[string]bool{}
	b.subscribe(ctx, t, cs, subscribed)

	tick := time.NewTicker(b.Cfg.ThingCheck)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return true, nil
		case <-t.lost:
			return true, errors.New("a call failed below the tool")
		case <-t.look:
			if err := b.mount(ctx, t, cs); err != nil {
				return true, err
			}
			b.subscribe(ctx, t, cs, subscribed)
		case <-tick.C:
			// Asked for its tools: whether it still answers, and what it
			// offers now, even without a word from it.
			if err := b.mount(ctx, t, cs); err != nil {
				return true, err
			}
		case uri := <-updates:
			b.shown(ctx, t, cs, uri)
		}
	}
}

// mount lists the thing's tools and puts them on the body's /mcp as
// <thing>__<tool>; those it no longer has come off. A name the head's world
// cannot call (more than 64 characters with the prefix, or not a function
// name), or a tool whose input is no object, is left out and counted.
func (b *Body) mount(ctx context.Context, t *thing, cs *mcp.ClientSession) error {
	lctx, cancel := context.WithTimeout(ctx, b.Cfg.ThingCheck)
	defer cancel()
	var tools []*mcp.Tool
	for tool, err := range cs.Tools(lctx, nil) {
		if err != nil {
			return err
		}
		tools = append(tools, tool)
	}
	raw, _ := json.Marshal(tools)
	t.mu.Lock()
	same := t.listed == string(raw)
	t.mu.Unlock()
	if same {
		return nil
	}
	var names []string
	var leftOut int64
	for _, tool := range tools {
		full := t.id + thingSep + tool.Name
		if !toolPattern.MatchString(full) {
			leftOut++
			b.Log.Warn("hands: a tool left out: its name is no function name, or longer than 64 with the prefix", "thing", t.id, "tool", tool.Name)
			continue
		}
		if err := b.offer(t, full, tool); err != nil {
			leftOut++
			b.Log.Warn("hands: a tool left out", "thing", t.id, "tool", tool.Name, "err", err.Error())
			continue
		}
		names = append(names, full)
	}
	t.mu.Lock()
	gone := without(t.mounted, names)
	t.mounted, t.listed = names, string(raw)
	t.mu.Unlock()
	if len(gone) > 0 {
		b.srv.RemoveTools(gone...)
	}
	t.n.LeftOut.Store(leftOut)
	return nil
}

func without(all, keep []string) []string {
	k := map[string]bool{}
	for _, n := range keep {
		k[n] = true
	}
	var out []string
	for _, n := range all {
		if !k[n] {
			out = append(out, n)
		}
	}
	return out
}

// offer puts one of a thing's tools on the body's server. The SDK refuses a
// schema it cannot offer by panicking; that is a tool left out.
func (b *Body) offer(t *thing, full string, tool *mcp.Tool) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	if tool.InputSchema == nil {
		return errors.New("no input schema")
	}
	// _meta goes on whole: what a thing says of its tool there is between it and
	// the head.
	b.srv.AddTool(&mcp.Tool{Meta: tool.Meta, Name: full, Title: tool.Title, Description: tool.Description,
		InputSchema: tool.InputSchema, OutputSchema: tool.OutputSchema, Annotations: tool.Annotations},
		b.thingTool(t, tool.Name))
	return nil
}

// unmount takes a thing's tools off the body's /mcp: it does not answer, or
// it was let go.
func (b *Body) unmount(t *thing) {
	t.mu.Lock()
	gone := t.mounted
	t.mounted, t.listed, t.cs = nil, "", nil
	t.mu.Unlock()
	if len(gone) > 0 {
		b.srv.RemoveTools(gone...)
	}
}

// thingTool is a thing's tool as the head calls it through the body: an act,
// recorded with the thing beside the tool's own name, its answer the thing's.
func (b *Body) thingTool(t *thing, name string) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args any
		if req.Params != nil && len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return toolError("bad_argument: " + err.Error()), nil
			}
		}
		tp := traceparent(req)
		var out *mcp.CallToolResult
		_, err := b.actOn(ctx, t.id, name, args, tp, func() (any, error) {
			res, err := b.callThing(ctx, t, name, args, tp)
			if err != nil {
				return nil, err
			}
			out = res
			if res.IsError {
				return nil, errors.New(text(res))
			}
			if res.StructuredContent != nil {
				return res.StructuredContent, nil
			}
			return map[string]any{"content": res.Content}, nil
		})
		if out != nil {
			return out, nil
		}
		return toolError(err.Error()), nil
	}
}

func toolError(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}
}

// callThing calls the thing's own tool. One that fails below the tool is
// taken for silent: its client is connected again. A call its caller cancels is
// cancelled at the thing, which is none the worse for it.
func (b *Body) callThing(ctx context.Context, t *thing, name string, args any, tp string) (*mcp.CallToolResult, error) {
	cs := t.session()
	if cs == nil {
		return nil, fmt.Errorf("thing: %s does not answer", t.id)
	}
	ctx, cancel := detached(ctx)
	defer cancel()
	t.calls.Add(1)
	defer t.calls.Add(-1)
	stop := context.AfterFunc(t.gone, cancel) // or closing its client would wait for the answer
	defer stop()
	params := &mcp.CallToolParams{Name: name, Arguments: args}
	if tp != "" {
		params.Meta = mcp.Meta{"traceparent": tp}
	}
	res, err := cs.CallTool(ctx, params)
	switch {
	case err != nil && t.gone.Err() != nil:
		t.cut.Store(true)
		return nil, fmt.Errorf("thing: you do not hold the %s any more", t.id)
	case err != nil && ctx.Err() != nil:
		return nil, fmt.Errorf("cancelled: %s was broken off by who called it", name)
	case err != nil:
		poke(t.lost)
		return nil, fmt.Errorf("thing: %s: %v", t.id, err)
	}
	return res, nil
}

// subscribe asks the thing for updates of each resource it lists, once
// each. A thing that has none, or cannot subscribe, is held all the same.
func (b *Body) subscribe(ctx context.Context, t *thing, cs *mcp.ClientSession, done map[string]bool) {
	init := cs.InitializeResult()
	if init == nil || init.Capabilities == nil || init.Capabilities.Resources == nil {
		return
	}
	lctx, cancel := context.WithTimeout(ctx, b.Cfg.ThingCheck)
	defer cancel()
	for r, err := range cs.Resources(lctx, nil) {
		if err != nil {
			t.n.Errors.Add(1)
			b.Log.Warn("hands: resources not listed", "thing", t.id, "err", err.Error())
			return
		}
		if done[r.URI] {
			continue
		}
		if err := cs.Subscribe(lctx, &mcp.SubscribeParams{URI: r.URI}); err != nil {
			t.n.Errors.Add(1)
			b.Log.Warn("hands: not subscribed", "thing", t.id, "resource", r.URI, "err", err.Error())
			continue
		}
		done[r.URI] = true
		b.Log.Info("hands: subscribed", "thing", t.id, "resource", r.URI)
	}
}

// shown reads an updated resource and passes what it shows to the eye, as a
// SenML pack named for the thing: text as a description, a JPEG or PNG as a
// frame. Anything else (audio: hearing takes words only), or an eye closed
// or missing, is dropped and counted.
func (b *Body) shown(ctx context.Context, t *thing, cs *mcp.ClientSession, uri string) {
	rctx, cancel := context.WithTimeout(ctx, b.Cfg.ThingCheck)
	defer cancel()
	res, err := cs.ReadResource(rctx, &mcp.ReadResourceParams{URI: uri})
	if err != nil {
		t.n.Errors.Add(1)
		b.Log.Warn("hands: an updated resource not read", "thing", t.id, "resource", uri, "err", err.Error())
		return
	}
	at := float64(time.Now().UnixMilli()) / 1000
	var recs []map[string]any
	for _, c := range res.Contents {
		mt, _, _ := mime.ParseMediaType(c.MIMEType)
		switch {
		case c.Blob == nil && (mt == "" || strings.HasPrefix(mt, "text/")) && strings.TrimSpace(c.Text) != "":
			recs = append(recs, map[string]any{"n": "description", "vs": c.Text})
		case (mt == "image/jpeg" || mt == "image/png") && len(c.Blob) > 0:
			recs = append(recs, map[string]any{"n": "frame", "vd": base64.RawURLEncoding.EncodeToString(c.Blob)})
		default:
			t.n.Dropped.Add(1)
			b.Log.Info("hands: dropped, no organ takes it", "thing", t.id, "resource", uri, "mime", c.MIMEType)
		}
	}
	if len(recs) == 0 {
		return
	}
	recs[0]["bn"], recs[0]["bt"] = ThingURN(t.id), at
	for _, r := range recs {
		// What a resource holds when read is what is there: an update that
		// changed nothing on the screen shows nothing new (UNIT-258).
		r["is_state"] = true
	}
	raw, _ := json.Marshal(recs)
	code, out, err := b.ReadyIn(ctx, "eye", "application/senml+json", raw)
	if err != nil || code >= 300 {
		t.n.Dropped.Add(int64(len(recs)))
		b.Log.Info("hands: dropped at the eye", "thing", t.id, "resource", uri, "status", code,
			"answer", string(bytes.TrimSpace(out)), "err", errText(err))
		return
	}
	t.n.Posted.Add(int64(len(recs)))
}
