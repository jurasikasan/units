// Command book is the showcase's thing with acts that last (lasting.yaml): an
// MCP server that knows nothing of bodies or brains. read lasts as long as a
// page does, and says of itself that it gives way; broken off, the book keeps
// how much was read, and the next read lasts the rest. search lasts as long and
// says nothing of itself.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// What an act that gives way is marked with (brain CONTRACT §3.3).
var givesWay = mcp.Meta{"io.github.jurasikasan.units/gives-way": true}

func main() {
	page, err := time.ParseDuration(os.Getenv("PAGE"))
	if err != nil {
		page = 10 * time.Second
	}
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	var mu sync.Mutex
	var read time.Duration // of the page, so far
	srv := mcp.NewServer(&mcp.Implementation{Name: "book", Version: "0"}, nil)
	words := func(s string) *mcp.CallToolResult {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
	}
	mcp.AddTool(srv, &mcp.Tool{Name: "read", Meta: givesWay,
		Description: "Read the page you are at. It takes a while; its words come when you have read it. If you stop in the middle, read again to go on from there."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
			mu.Lock()
			from := read
			mu.Unlock()
			began := time.Now()
			select {
			case <-ctx.Done(): // broken off: nobody hears an answer any more
				mu.Lock()
				read = from + time.Since(began)
				log.Printf("book: broken off at %d%%", 100*read/page)
				mu.Unlock()
				return nil, nil, ctx.Err()
			case <-time.After(page - from):
			}
			mu.Lock()
			read = 0
			mu.Unlock()
			return words(fmt.Sprintf("You went on from %d%% of the page and read it to its end: “The lighthouse keeper counted the ships, and one was missing.”", 100*from/page)), nil, nil
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "search", Description: "Look a word up in the whole book. It takes a while."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in struct {
			Word string `json:"word"`
		}) (*mcp.CallToolResult, any, error) {
			select {
			case <-ctx.Done():
				log.Print("book: a search broken off")
				return nil, nil, ctx.Err()
			case <-time.After(page):
			}
			return words("“" + in.Word + "” is on pages 3 and 41."), nil, nil
		})
	// Without sessions it is MCP 2026-07-28, where a call is cancelled by closing
	// its request: the SDK passes that on to the tool only with
	// PropagateRequestCancellation.
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, PropagateRequestCancellation: true})
	log.Fatal((&http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}).ListenAndServe())
}
