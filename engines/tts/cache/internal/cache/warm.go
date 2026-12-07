package cache

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
)

const maxWarmBytes = 16 << 20

// warmer makes queued requests in the background, a few at a time, so the
// first caller of a phrase finds it kept.
type warmer struct {
	s *Server

	mu      sync.Mutex
	cond    *sync.Cond
	queue   []Request
	running int
	queued  int // ever
	already int // asked for, found kept
	made    int
	failed  int
	last    string // the last failure, in words
}

func newWarmer(s *Server, workers int) *warmer {
	w := &warmer{s: s}
	w.cond = sync.NewCond(&w.mu)
	for i := 0; i < workers; i++ {
		go w.work()
	}
	return w
}

func (w *warmer) add(reqs []Request) (queued, already int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range reqs {
		if w.s.store.Has(r.Key(w.s.cfg.Revision)) {
			already++
			continue
		}
		w.queue = append(w.queue, r)
		queued++
	}
	w.queued += queued
	w.already += already
	w.cond.Broadcast()
	return queued, already
}

func (w *warmer) work() {
	for {
		w.mu.Lock()
		for len(w.queue) == 0 {
			w.cond.Wait()
		}
		r := w.queue[0]
		w.queue = w.queue[1:]
		w.running++
		w.mu.Unlock()

		key := r.Key(w.s.cfg.Revision)
		var err error
		if !w.s.store.Has(key) {
			c, _ := w.s.fetch(r, key, http.Header{})
			<-c.done
			switch {
			case c.err != nil:
				err = c.err
			case c.status != http.StatusOK:
				err = fmt.Errorf("upstream %d: %s", c.status, shorten(c.body))
			}
		}

		w.mu.Lock()
		w.running--
		if err != nil {
			w.failed++
			w.last = fmt.Sprintf("%s: %v", r.Summary(), err)
			log.Printf("cache: warm %s failed: %v", r.Summary(), err)
		} else {
			w.made++
		}
		w.mu.Unlock()
	}
}

// WarmStatus is how far the warm-up has got.
type WarmStatus struct {
	Queued    int    `json:"queued"`  // ever queued
	Already   int    `json:"already"` // asked for, already kept
	Made      int    `json:"made"`
	Failed    int    `json:"failed"`
	Pending   int    `json:"pending"` // queued or being made now
	LastError string `json:"last_error,omitempty"`
}

func (w *warmer) status() WarmStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	return WarmStatus{Queued: w.queued, Already: w.already, Made: w.made, Failed: w.failed,
		Pending: len(w.queue) + w.running, LastError: w.last}
}

// ParseWarmList reads a warm-up list: a JSON array of speech requests, each
// what a caller would POST to /v1/audio/speech.
func ParseWarmList(raw []byte) ([]Request, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("a warm-up list is a JSON array of speech requests: %w", err)
	}
	out := make([]Request, 0, len(items))
	for i, it := range items {
		r, err := ParseRequest(it)
		if err != nil {
			return nil, fmt.Errorf("item %d: %w", i, err)
		}
		if r.Streamed() {
			return nil, fmt.Errorf("item %d: stream_format sse is never kept, so not warmed", i)
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *Server) warmPost(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWarmBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("a warm-up list is at most %d bytes", maxWarmBytes))
			return
		}
		writeError(w, http.StatusBadRequest, "reading the body: "+err.Error())
		return
	}
	reqs, err := ParseWarmList(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	queued, already := s.Warm(reqs)
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": queued, "already": already, "status": s.warm.status()})
}

func (s *Server) warmGet(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.warm.status())
}

func shorten(b []byte) string {
	if len(b) > 200 {
		return string(b[:200]) + "…"
	}
	return string(b)
}
