// Command proprioception runs the sense a body has of itself: MCP tools
// open/close over streamable HTTP (stateless), packs in on
// proprioception_in, events on Redis.
package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jurasikasan/units/senses/proprioception"
	"github.com/jurasikasan/units/shared/events"
	sharedredis "github.com/jurasikasan/units/shared/redis"
)

// version is stamped at build time (-ldflags "-X main.version=$VERSION").
var version = "dev"

func main() {
	svc := &proprioception.Service{
		// Redis first: an outage fails the service fast.
		Pub: events.Redis{Client: sharedredis.GetRedisClient(context.Background()),
			Stream: proprioception.EventStream, Source: proprioception.EventSource},
		InURL:       envStr("PROPRIOCEPTION_IN_URL", proprioception.DefaultInURL),
		MaxSessions: envInt("PROPRIOCEPTION_MAX_SESSIONS", proprioception.DefaultMaxSessions),
		IdleTimeout: envDur("PROPRIOCEPTION_IDLE_TIMEOUT", proprioception.DefaultIdleTimeout),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "version": version, "sessions": svc.Count()})
	})
	srv := proprioception.NewMCPServer(svc, version)
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	mux.Handle("POST /in/{session_id}", svc.InputHandler())

	addr := ":" + strconv.Itoa(envInt("PORT", proprioception.DefaultPort))
	log.Printf("proprioception: listening on %s", addr)
	hs := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatalf("proprioception: %v", hs.ListenAndServe())
}

func envStr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// envInt and envDur refuse a value they cannot read.
func envInt(name string, def int) int {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		log.Fatalf("proprioception: %s=%q is not a positive number", name, v)
	}
	return n
}

func envDur(name string, def time.Duration) time.Duration {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		log.Fatalf("proprioception: %s=%q is not a duration, 0 or more", name, v)
	}
	return d
}
