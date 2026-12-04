package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/mcpserver"
	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/player"
)

const version = "0.2.0"

// resident serves MCP on PORT and plays each loaded leg to one call, until
// the container is stopped.
func resident() error {
	sipPort, err := strconv.Atoi(env("SIP_PORT", "5060"))
	if err != nil {
		return fmt.Errorf("SIP_PORT: %w", err)
	}
	p := &player.Player{Dir: env("WORK_DIR", "/tmp/far_end"), Args: sippArgs(), SIPPort: sipPort}
	if err := os.MkdirAll(p.Dir, 0o755); err != nil {
		return err
	}
	tools := mcpserver.New(p, version)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.Handle("/", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return tools },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	srv := &http.Server{Addr: ":" + env("PORT", "8080"), Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Printf("far_end %s: resident, MCP on %s, SIP on %d; load a leg for each call", version, srv.Addr, sipPort)
	select {
	case err = <-errc:
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
	p.Stop()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// loadCmd calls a resident far end's load tool and prints the record it read.
func loadCmd(args []string) error {
	fs := flag.NewFlagSet("load", flag.ExitOnError)
	endpoint := fs.String("mcp", "http://127.0.0.1:8080/", "the far end's MCP endpoint")
	pcap := fs.String("pcap", "", "the leg's path inside the far end")
	url := fs.String("url", "", "the leg's http(s) URL")
	_ = fs.Parse(args)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "far_end load", Version: version}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: *endpoint}, nil)
	if err != nil {
		return err
	}
	defer func() { _ = cs.Close() }()
	in := map[string]any{}
	if *pcap != "" {
		in["pcap"] = *pcap
	}
	if *url != "" {
		in["url"] = *url
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "load", Arguments: in})
	if err != nil {
		return err
	}
	if res.IsError {
		for _, c := range res.Content {
			if t, ok := c.(*mcp.TextContent); ok {
				return errors.New(t.Text)
			}
		}
		return errors.New("refused")
	}
	js, _ := json.Marshal(res.StructuredContent)
	fmt.Println(string(js))
	return nil
}
