// Command capture sits in a sip_phone's network namespace and keeps each of
// its calls as one classic pcap in artifact_store, telling capture_events.
package main

import (
	"bytes"
	"context"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jurasikasan/units/devices/communications/sip_capture/internal/cut"
	"github.com/jurasikasan/units/devices/communications/sip_capture/internal/pcap"
	"github.com/jurasikasan/units/devices/communications/sip_capture/internal/sniff"
	"github.com/jurasikasan/units/devices/communications/sip_capture/internal/store"
	"github.com/jurasikasan/units/shared/events"
	sharedredis "github.com/jurasikasan/units/shared/redis"
)

const (
	stream    = "capture_events"
	source    = "/devices/communications/sip_capture"
	typeStore = "capture.call.stored"
)

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func envPort(name, def string) uint16 {
	v, err := strconv.ParseUint(env(name, def), 10, 16)
	if err != nil {
		log.Fatalf("%s: %v", name, err)
	}
	return uint16(v)
}

func envDuration(name, def string) time.Duration {
	d, err := time.ParseDuration(env(name, def))
	if err != nil {
		log.Fatalf("%s: %v", name, err)
	}
	return d
}

func main() {
	storeURL := os.Getenv("ARTIFACT_URL")
	if storeURL == "" {
		log.Fatal("ARTIFACT_URL is required")
	}
	_, sipPortStr, err := net.SplitHostPort(env("SIP_LISTEN", "0.0.0.0:5070"))
	if err != nil {
		log.Fatalf("SIP_LISTEN: %v", err)
	}
	sipPort64, err := strconv.ParseUint(sipPortStr, 10, 16)
	if err != nil {
		log.Fatalf("SIP_LISTEN: %v", err)
	}
	sipPort := uint16(sipPort64)
	rtpMin, rtpMax := envPort("RTP_PORT_MIN", "42000"), envPort("RTP_PORT_MAX", "42199")
	maxMB, err := strconv.Atoi(env("CAPTURE_MAX_MB", "400"))
	if err != nil {
		log.Fatalf("CAPTURE_MAX_MB: %v", err)
	}
	cfg := cut.Config{
		SIPPort:  sipPort,
		Linger:   envDuration("CAPTURE_LINGER", "2s"),
		Idle:     envDuration("CAPTURE_IDLE_TIMEOUT", "90s"),
		MaxBytes: maxMB << 20,
	}
	st := store.Client{Base: storeURL, Space: env("CAPTURE_SPACE", "captures"), HTTP: &http.Client{Timeout: 60 * time.Second}}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	sock, err := sniff.Open(os.Getenv("CAPTURE_IFACE"), sniff.Filter(sipPort, rtpMin, rtpMax))
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = sock.Close() }()
	pub := events.Redis{Client: sharedredis.GetRedisClient(ctx), Stream: stream, Source: source}
	log.Printf("capturing SIP :%d and RTP %d-%d into %s/v1/%s", sipPort, rtpMin, rtpMax, storeURL, st.Space)

	var open atomic.Int64
	go health(env("PORT", "8081"), &open)

	frames := make(chan sniff.Frame, 4096)
	go func() {
		defer close(frames)
		for ctx.Err() == nil {
			f, err := sock.Read()
			if err == sniff.ErrTimeout {
				continue
			}
			if err != nil {
				log.Printf("capture: %v", err)
				return
			}
			frames <- f
		}
	}()

	done := make(chan cut.Call, 64)
	go func() {
		for c := range done {
			keep(context.Background(), st, pub, c)
		}
	}()

	cutter := cut.New(cfg)
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case f, ok := <-frames:
			if !ok {
				// stopping: what is open is closed as it stands
				for _, c := range cutter.Due(time.Now().Add(cfg.Idle + cfg.Linger)) {
					done <- c
				}
				close(done)
				time.Sleep(5 * time.Second) // let the last stores finish
				return
			}
			cutter.Add(cut.Packet{At: f.At, Data: f.Data, Out: f.Out})
		case now := <-tick.C:
			for _, c := range cutter.Due(now) {
				done <- c
			}
		}
		open.Store(int64(cutter.Open()))
	}
}

func keep(ctx context.Context, st store.Client, pub events.Redis, c cut.Call) {
	var buf bytes.Buffer
	if err := pcap.Write(&buf, c.Frames); err != nil {
		log.Printf("capture %s: %v", c.SIPCallID, err)
		return
	}
	s, err := st.Put(ctx, store.Name(c.Started, c.SIPCallID), buf.Bytes())
	if err != nil {
		log.Printf("capture %s not stored: %v", c.SIPCallID, err)
		return
	}
	data := map[string]any{
		"url":         s.URL,
		"space":       s.Space,
		"name":        s.Name,
		"sha256":      s.Sha256,
		"bytes":       s.Bytes,
		"packets":     len(c.Frames),
		"sip_call_id": c.SIPCallID,
		"from":        c.From,
		"to":          c.To,
		"started_at":  c.Started.UTC().Format(time.RFC3339Nano),
		"ended_at":    c.Ended.UTC().Format(time.RFC3339Nano),
		"cut":         c.Cut,
	}
	if c.Truncated {
		data["truncated"] = true
	}
	if err := pub.Publish(ctx, events.Event{Type: typeStore, Subject: c.SIPCallID, Data: data}); err != nil {
		log.Printf("capture %s stored as %s, event not sent: %v", c.SIPCallID, s.Name, err)
		return
	}
	log.Printf("capture %s: %d packets, %d bytes, %s", c.SIPCallID, len(c.Frames), s.Bytes, s.Name)
}

func health(port string, open *atomic.Int64) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","open_calls":` + strconv.FormatInt(open.Load(), 10) + "}"))
	})
	srv := &http.Server{Addr: ":" + port, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
