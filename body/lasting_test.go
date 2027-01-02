package body

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// UNIT-324: a held thing's tool that lasts, and is broken off.

// slowThing has one tool that lasts until it is cancelled, marked in its _meta.
type slowThing struct {
	http    *httptest.Server
	begun   chan struct{}
	stopped chan struct{}
}

func newSlowThing(t *testing.T, opts *mcp.StreamableHTTPOptions) *slowThing {
	f := &slowThing{begun: make(chan struct{}, 8), stopped: make(chan struct{}, 8)}
	srv := mcp.NewServer(&mcp.Implementation{Name: "book", Version: "0"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "read", Meta: mcp.Meta{"example.com/gives-way": true}},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
			f.begun <- struct{}{}
			select {
			case <-ctx.Done():
				f.stopped <- struct{}{}
			case <-time.After(20 * time.Second):
			}
			return nil, nil, ctx.Err()
		})
	f.http = httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, opts))
	t.Cleanup(f.http.CloseClientConnections)
	return f
}

func within(t *testing.T, what string, ch <-chan struct{}, d time.Duration) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(d):
		t.Fatalf("not within %s: %s", d, what)
	}
}

// The thing's _meta is on the body's listing; a call its caller cancels is
// cancelled at the thing, whose tools stay; the next act does not wait.
func TestALastingActIsCancelledAtTheThing(t *testing.T) {
	t.Parallel()
	for name, opts := range map[string]*mcp.StreamableHTTPOptions{
		"with sessions": {PropagateRequestCancellation: true},
		"stateless":     {Stateless: true, PropagateRequestCancellation: true},
		"json":          {Stateless: true, JSONResponse: true, PropagateRequestCancellation: true},
	} {
		t.Run(name, func(t *testing.T) {
			rdb := testRedis(t)
			a := startBody(t, rdb, Config{Name: "a"})
			book := newSlowThing(t, opts)
			head := client(t, a.srv.URL)
			do(t, http.MethodPut, a.srv.URL+"/bodies/a/held/book", map[string]any{"mcp": book.http.URL})
			eventually(t, "the book's tool", func() bool { return has(toolNames(t, head), "book__read") })
			res, err := head.ListTools(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, tool := range res.Tools {
				if marked := tool.Meta["example.com/gives-way"] == true; marked != (tool.Name == "book__read") {
					t.Fatalf("%s: _meta %v", tool.Name, tool.Meta)
				}
			}

			ctx, cancel := context.WithCancel(context.Background())
			go func() { _, _ = head.CallTool(ctx, &mcp.CallToolParams{Name: "book__read"}) }()
			within(t, "begun", book.begun, 5*time.Second)
			cancel()
			within(t, "stopped at the thing", book.stopped, 2*time.Second)
			act := lastAct(t, rdb, "body_a_events", 1)
			if msg, _ := act["error"].(string); act["is_error"] != true || !strings.HasPrefix(msg, "cancelled: ") {
				t.Fatalf("act: %v", act)
			}
			for range 10 {
				if !has(toolNames(t, head), "book__read") {
					t.Fatal("the book was taken for silent")
				}
				time.Sleep(20 * time.Millisecond)
			}
			if h := heldOf(t, a.srv.URL); h[0].Counts["lost"] != 0 || h[0].Counts["connects"] != 1 {
				t.Fatalf("held: %+v", h)
			}
		})
	}
}

// Taken from the hand in the middle of an act, a thing ends the act, and whoever
// takes it does not wait.
func TestAThingTakenInTheMiddleOfAnAct(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	a := startBody(t, rdb, Config{Name: "a"})
	book := newSlowThing(t, &mcp.StreamableHTTPOptions{PropagateRequestCancellation: true})
	head := client(t, a.srv.URL)
	do(t, http.MethodPut, a.srv.URL+"/bodies/a/held/book", map[string]any{"mcp": book.http.URL})
	eventually(t, "the book's tool", func() bool { return has(toolNames(t, head), "book__read") })
	answer := make(chan string, 1)
	go func() {
		res, err := head.CallTool(context.Background(), &mcp.CallToolParams{Name: "book__read"})
		if err != nil {
			answer <- err.Error()
			return
		}
		answer <- text(res)
	}()
	within(t, "begun", book.begun, 5*time.Second)
	began := time.Now()
	if code, raw := do(t, http.MethodDelete, a.srv.URL+"/bodies/a/held/book", nil); code != http.StatusNoContent {
		t.Fatalf("taken: %d %s", code, raw)
	}
	if d := time.Since(began); d > 2*time.Second {
		t.Fatalf("taking it waited %s", d)
	}
	select {
	case got := <-answer:
		if got != "thing: you do not hold the book any more" {
			t.Fatalf("the act answered %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the act goes on without its thing")
	}
	within(t, "stopped at the thing", book.stopped, 2*time.Second)
}
