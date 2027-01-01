// Command consolidation serves the unit: HTTP on PORT.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jurasikasan/units/consolidation"
)

// version is stamped at build time.
var version = "dev"

func env(name, otherwise string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return otherwise
}

func number(name, value string) int {
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		log.Fatalf("%s: %q is no number of 1 or more", name, value)
	}
	return n
}

func main() {
	timeout, err := time.ParseDuration(env("CONSOLIDATION_MODEL_TIMEOUT", "5m"))
	if err != nil || timeout <= 0 {
		log.Fatal("CONSOLIDATION_MODEL_TIMEOUT: no duration")
	}
	patience, err := time.ParseDuration(env("CONSOLIDATION_PATIENCE", "5m"))
	if err != nil || patience < 0 {
		log.Fatal("CONSOLIDATION_PATIENCE: no duration")
	}
	cfg := consolidation.Config{
		ThreadsURL: strings.TrimRight(env("THREADS_URL", "http://threads:8085"), "/"),
		MemoryURL:  strings.TrimRight(env("MEMORY_URL", "http://memory:8101"), "/"),
		Door:       consolidation.Door{URL: env("MODEL_URL", "http://litellm:4000/v1"), Model: env("MODEL", ""), Key: env("MODEL_KEY", "")},
		Budget: consolidation.Budget{
			Calls:  number("CONSOLIDATION_CALLS", env("CONSOLIDATION_CALLS", "100")),
			Tokens: number("CONSOLIDATION_TOKENS", env("CONSOLIDATION_TOKENS", "500000")),
		},
		Timeout:  timeout,
		Patience: patience,
		Answer:   number("CONSOLIDATION_ANSWER", env("CONSOLIDATION_ANSWER", "16000")),
		MaxRuns:  number("CONSOLIDATION_MAX_RUNS", env("CONSOLIDATION_MAX_RUNS", "4")),
		Version:  version,
	}
	for _, s := range strings.Split(env("CONSOLIDATION_SENSES", "sight,hearing"), ",") {
		cfg.Senses = append(cfg.Senses, strings.TrimSpace(s))
	}
	if err := cfg.Check(); err != nil {
		log.Fatal(err)
	}
	s := consolidation.New(cfg)
	srv := &http.Server{Addr: ":" + env("PORT", "8080"), Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		s.Close()
		end, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(end)
	}()
	log.Printf("consolidation listening on %s", srv.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
