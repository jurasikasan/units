// Command recorder runs the call recorder: MCP tools open/relay/close over
// streamable HTTP, RTP/UDP legs in, WAV files to artifact_store, events on Redis.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jurasikasan/units/devices/recorder"
)

func main() {
	port := envInt("PORT", recorder.DefaultPort)
	cfg := recorder.Config{
		Host:        envStr("RECORDER_HOST", recorder.DefaultHost),
		PortMin:     envInt("RECORDER_PORT_MIN", recorder.DefaultPortMin),
		PortMax:     envInt("RECORDER_PORT_MAX", recorder.DefaultPortMax),
		MaxSessions: envInt("RECORDER_MAX_SESSIONS", recorder.DefaultMaxSessions),
		MaxDuration: envDur("RECORDER_MAX_DURATION", recorder.DefaultMaxDuration),
		IdleTimeout: envDur("RECORDER_IDLE_TIMEOUT", recorder.DefaultIdleTimeout),
		Space:       envStr("RECORDER_SPACE", recorder.DefaultSpace),
		Store:       recorder.ArtifactStore{Base: envStr("ARTIFACT_URL", recorder.DefaultArtifactURL)},
	}
	// The sink first: a Redis outage fails the start fast.
	cfg.Sink = recorder.NewRedisSink(context.Background())
	svc := recorder.NewService(cfg)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"status":"ok"}`)
	})
	srv := recorder.NewMCPServer(svc)
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))

	addr := ":" + strconv.Itoa(port)
	log.Printf("recorder: listening on %s (MCP on /mcp, health on GET /health), legs on %d-%d/udp",
		addr, cfg.PortMin, cfg.PortMax)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("recorder: %v", err)
	}
}

func envStr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func envInt(name string, def int) int {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		log.Fatalf("recorder: bad %s=%q", name, v)
	}
	return n
}

func envDur(name string, def time.Duration) time.Duration {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		log.Fatalf("recorder: bad %s=%q", name, v)
	}
	return d
}
