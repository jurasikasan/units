// Package cache is a lazy cache in front of an OpenAI-shaped text-to-speech
// door: POST /v1/audio/speech answered from what was made before, otherwise
// asked of the upstream, kept and returned; everything else passed through.
package cache

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
	"time"
)

const maxRequestBytes = 1 << 20

// Config is what the server needs.
type Config struct {
	Upstream         *url.URL      // the TTS door behind, e.g. http://zonos3:8000
	Revision         string        // what is behind it; a new one makes every old entry miss
	Timeout          time.Duration // one synthesis upstream
	WarmConcurrency  int
	Version          string
	MaxResponseBytes int64 // audio larger than this is passed on, not kept
}

// Server is the cache's HTTP side.
type Server struct {
	cfg    Config
	store  *Store
	client *http.Client
	proxy  *httputil.ReverseProxy

	mu       sync.Mutex
	inflight map[string]*call

	warm *warmer
}

// A call is one synthesis upstream that every identical request waits on.
type call struct {
	done   chan struct{}
	status int
	ctype  string
	body   []byte
	err    error
}

// New makes the server and starts its warm-up workers.
func New(cfg Config, store *Store) *Server {
	if cfg.WarmConcurrency < 1 {
		cfg.WarmConcurrency = 1
	}
	s := &Server{
		cfg:      cfg,
		store:    store,
		client:   &http.Client{},
		proxy:    httputil.NewSingleHostReverseProxy(cfg.Upstream),
		inflight: map[string]*call{},
	}
	s.proxy.FlushInterval = -1 // a stream goes out as it comes
	s.warm = newWarmer(s, cfg.WarmConcurrency)
	return s
}

// Handler routes: speech and warm-up are the cache's, /health its own,
// every other path (the voice list, …) the upstream's.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("POST /v1/audio/speech", s.speech)
	mux.HandleFunc("POST /v1/audio/speech/warm", s.warmPost)
	mux.HandleFunc("GET /v1/audio/speech/warm", s.warmGet)
	mux.Handle("/", s.proxy)
	return mux
}

// Warm queues requests to be made and kept in the background.
func (s *Server) Warm(reqs []Request) (queued, already int) { return s.warm.add(reqs) }

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	n, b, max := s.store.Stats()
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "version": s.cfg.Version, "upstream": s.cfg.Upstream.String(),
		"revision": s.cfg.Revision, "entries": n, "bytes": b, "max_bytes": max,
		"warm": s.warm.status(),
	})
}

func (s *Server) speech(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "reading the body: "+err.Error())
		return
	}
	req, err := ParseRequest(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Streamed() {
		// Audio as it is made is not something to keep: passed through.
		w.Header().Set("X-Cache", "bypass")
		r.Body = io.NopCloser(bytes.NewReader(raw))
		r.ContentLength = int64(len(raw))
		s.proxy.ServeHTTP(w, r)
		return
	}
	key := req.Key(s.cfg.Revision)
	if body, meta, ok := s.store.Get(key); ok {
		writeAudio(w, "hit", meta.ContentType, body)
		return
	}
	c, leader := s.fetch(req, key, r.Header)
	<-c.done
	if c.err != nil {
		writeError(w, http.StatusBadGateway, "upstream: "+c.err.Error())
		return
	}
	if c.status != http.StatusOK {
		// The upstream's refusal, as it gave it; nothing kept.
		if c.ctype != "" {
			w.Header().Set("Content-Type", c.ctype)
		}
		w.Header().Set("X-Cache", "miss")
		w.WriteHeader(c.status)
		_, _ = w.Write(c.body)
		return
	}
	state := "miss"
	if !leader {
		state = "shared" // made once, for this request and another identical one
	}
	writeAudio(w, state, c.ctype, c.body)
}

// fetch asks the upstream for req once, however many identical requests
// arrive meanwhile, and keeps a 200. It goes on when the caller who started
// it leaves: another may be waiting, and the audio is worth keeping anyway.
func (s *Server) fetch(req Request, key string, h http.Header) (*call, bool) {
	s.mu.Lock()
	if c, ok := s.inflight[key]; ok {
		s.mu.Unlock()
		return c, false
	}
	c := &call{done: make(chan struct{})}
	s.inflight[key] = c
	s.mu.Unlock()

	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.inflight, key)
			s.mu.Unlock()
			close(c.done)
		}()
		start := time.Now()
		c.status, c.ctype, c.body, c.err = s.upstream(req, h)
		if c.err != nil || c.status != http.StatusOK {
			log.Printf("cache: miss %s %s: upstream %d %v", key[:12], req.Summary(), c.status, c.err)
			return
		}
		meta := Meta{Key: key, ContentType: c.ctype, Made: time.Now().UTC(), Revision: s.cfg.Revision, Request: req.Raw}
		if err := s.store.Put(meta, c.body); err != nil {
			log.Printf("cache: miss %s %s: made in %s, not kept: %v", key[:12], req.Summary(), time.Since(start).Round(time.Millisecond), err)
			return
		}
		log.Printf("cache: miss %s %s: made in %s, %d bytes kept", key[:12], req.Summary(), time.Since(start).Round(time.Millisecond), len(c.body))
	}()
	return c, true
}

func (s *Server) upstream(req Request, h http.Header) (int, string, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.cfg.Timeout)
	defer cancel()
	u := s.cfg.Upstream.JoinPath("/v1/audio/speech")
	out, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(req.Raw))
	if err != nil {
		return 0, "", nil, err
	}
	out.Header.Set("Content-Type", "application/json")
	if a := h.Get("Authorization"); a != "" {
		out.Header.Set("Authorization", a)
	}
	resp, err := s.client.Do(out)
	if err != nil {
		return 0, "", nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, s.cfg.MaxResponseBytes+1))
	if err != nil {
		return 0, "", nil, err
	}
	if int64(len(body)) > s.cfg.MaxResponseBytes {
		return 0, "", nil, fmt.Errorf("the answer is larger than %d bytes", s.cfg.MaxResponseBytes)
	}
	return resp.StatusCode, resp.Header.Get("Content-Type"), body, nil
}

func writeAudio(w http.ResponseWriter, state, ctype string, body []byte) {
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	w.Header().Set("X-Cache", state)
	_, _ = w.Write(body)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError answers in OpenAI's error shape.
func writeError(w http.ResponseWriter, code int, msg string) {
	typ := "invalid_request_error"
	if code >= 500 {
		typ = "api_error"
	}
	writeJSON(w, code, map[string]any{"error": map[string]any{"message": msg, "type": typ}})
}
