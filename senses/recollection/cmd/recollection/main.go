// Command recollection runs the sense of recollection: MCP tools open and close
// over streamable HTTP (stateless), the other senses' events in from Redis,
// cards from memory, what comes to mind out on Redis.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jurasikasan/units/senses/recollection"
	sharedredis "github.com/jurasikasan/units/shared/redis"
)

// version is stamped at build time (-ldflags "-X main.version=$VERSION").
var version = "dev"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)
	ctx := context.Background()
	svc := recollection.NewService(ctx, recollection.Config{
		Redis:       sharedredis.GetRedisClient(ctx),
		Memory:      recollection.HTTPMemory{URL: strings.TrimRight(envStr("MEMORY_URL", recollection.DefaultMemoryURL), "/"), Client: &http.Client{}},
		Away:        envDur("RECOLLECTION_AWAY", recollection.DefaultAway),
		AskEvery:    envDur("RECOLLECTION_ASK_EVERY", recollection.DefaultAskEvery),
		MaxSessions: envInt("RECOLLECTION_MAX_SESSIONS", recollection.DefaultMaxSessions),
		Log:         log,
	})

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "version": version, "sessions": svc.Sessions()})
	})
	srv := recollection.NewMCPServer(svc, version)
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))

	addr := ":" + strconv.Itoa(envInt("PORT", recollection.DefaultPort))
	log.Info("recollection: listening", "addr", addr, "version", version)
	server := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	if err := server.ListenAndServe(); err != nil {
		log.Error("recollection: " + err.Error())
		os.Exit(1)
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
	if err != nil || n < 1 {
		slog.Warn("config: not a number over 0, the default is used", "name", name, "default", def)
		return def
	}
	return n
}

func envDur(name string, def time.Duration) time.Duration {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		slog.Warn("config: not a duration over 0, the default is used", "name", name, "default", def.String())
		return def
	}
	return d
}
