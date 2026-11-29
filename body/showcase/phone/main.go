// Command phone stands in for a third party's thing in the showcase
// (hands.yaml): an MCP server over streamable HTTP that knows nothing of
// bodies or organs — a phone with tools and a screen. dial puts the number on
// the screen, and the screen, a subscribable resource, tells whoever
// subscribed that it changed. It takes only requests that carry its token.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const screenURI = "screen://main"

type dialIn struct {
	Number string `json:"number" jsonschema:"the number to call"`
}

type dialOut struct {
	Calling string `json:"calling"`
}

func main() {
	token := os.Getenv("PHONE_TOKEN")
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	var mu sync.Mutex
	screen := "no calls"
	srv := mcp.NewServer(&mcp.Implementation{Name: "phone", Version: "0"}, &mcp.ServerOptions{
		SubscribeHandler: func(_ context.Context, r *mcp.SubscribeRequest) error {
			log.Printf("phone: subscribed to %s", r.Params.URI)
			return nil
		},
		UnsubscribeHandler: func(context.Context, *mcp.UnsubscribeRequest) error { return nil },
	})
	srv.AddResource(&mcp.Resource{URI: screenURI, Name: "screen", MIMEType: "text/plain", Description: "What the phone's screen shows."},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			mu.Lock()
			defer mu.Unlock()
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: screenURI, MIMEType: "text/plain", Text: screen}}}, nil
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "dial", Description: "Call a number."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in dialIn) (*mcp.CallToolResult, dialOut, error) {
			mu.Lock()
			screen = "The phone's screen reads: calling " + in.Number + "."
			mu.Unlock()
			log.Printf("phone: dialling %s", in.Number)
			// Told after the answer: a subscriber reads the screen as it is then.
			go func() {
				_ = srv.ResourceUpdated(context.Background(), &mcp.ResourceUpdatedNotificationParams{URI: screenURI})
			}()
			return nil, dialOut{Calling: in.Number}, nil
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "hang_up", Description: "End the call."},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, struct{}, error) {
			mu.Lock()
			screen = "no calls"
			mu.Unlock()
			go func() {
				_ = srv.ResourceUpdated(context.Background(), &mcp.ResourceUpdatedNotificationParams{URI: screenURI})
			}()
			return nil, struct{}{}, nil
		})
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil)
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if token != "" && r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
	log.Fatal((&http.Server{Addr: ":" + port, Handler: mux, ReadHeaderTimeout: 5 * time.Second}).ListenAndServe())
}
