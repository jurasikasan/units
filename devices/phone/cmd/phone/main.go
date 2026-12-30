// Command phone runs a host of phones: each a Matrix account owned by the
// host as an appservice, served as an MCP server at /phones/{id}/mcp.
package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jurasikasan/units/devices/phone"
)

var version = "dev"

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	phone.Version = version

	n, err := phone.NewNetwork(phone.NetConfig{
		HomeserverURL: mustEnv("MATRIX_HOMESERVER_URL"),
		ServerName:    mustEnv("MATRIX_SERVER_NAME"),
		ASToken:       mustEnv("PHONE_AS_TOKEN"),
		HSToken:       mustEnv("PHONE_HS_TOKEN"),
		Sender:        envStr("PHONE_AS_SENDER", phone.DefaultSender),
	})
	if err != nil {
		log.Fatalf("phone: %v", err)
	}
	h := phone.NewHost(n, logger)
	if h.Zone, err = phone.LoadZone(os.Getenv("PHONE_TIMEZONE")); err != nil {
		log.Fatalf("phone: PHONE_TIMEZONE: %v", err)
	}
	if v := os.Getenv("PHONE_ALARM_GAP"); v != "" {
		if h.AlarmGap, err = time.ParseDuration(v); err != nil || h.AlarmGap < time.Minute {
			log.Fatalf("phone: PHONE_ALARM_GAP %q: a duration of a minute or more, like 5m", v)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go h.Run(ctx)

	port := envStr("PORT", strconv.Itoa(phone.DefaultPort))
	srv := &http.Server{Addr: ":" + port, Handler: h.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	logger.Info("phone: host listening", "port", port, "server_name", os.Getenv("MATRIX_SERVER_NAME"), "version", version)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("phone: %v", err)
	}
}

func envStr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func mustEnv(name string) string {
	v := os.Getenv(name)
	if v == "" {
		log.Fatalf("phone: %s is required", name)
	}
	return v
}
