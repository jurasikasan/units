// Command cache is a lazy cache in front of an OpenAI-shaped text-to-speech
// door: the same speech asked twice is made once.
package main

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jurasikasan/units/engines/tts/cache/internal/cache"
)

// version is stamped at build time (-ldflags "-X main.version=$VERSION").
var version = "dev"

func main() {
	up := os.Getenv("CACHE_UPSTREAM")
	if up == "" {
		log.Fatal("cache: CACHE_UPSTREAM is required, the TTS door behind, e.g. http://zonos3:8000")
	}
	upstream, err := url.Parse(strings.TrimSuffix(strings.TrimSuffix(up, "/"), "/v1"))
	if err != nil || upstream.Scheme == "" || upstream.Host == "" {
		log.Fatalf("cache: CACHE_UPSTREAM %q is not an http(s) URL", up)
	}
	maxBytes, err := parseSize(envOr("CACHE_MAX_BYTES", "1G"))
	if err != nil {
		log.Fatalf("cache: CACHE_MAX_BYTES: %v", err)
	}
	timeout, err := time.ParseDuration(envOr("CACHE_UPSTREAM_TIMEOUT", "60s"))
	if err != nil {
		log.Fatalf("cache: CACHE_UPSTREAM_TIMEOUT: %v", err)
	}
	workers, err := strconv.Atoi(envOr("CACHE_WARM_CONCURRENCY", "1"))
	if err != nil || workers < 1 {
		log.Fatalf("cache: CACHE_WARM_CONCURRENCY must be a whole number from 1")
	}
	revision := os.Getenv("CACHE_UPSTREAM_REVISION")
	dir := os.Getenv("CACHE_DIR")

	store, err := cache.OpenStore(dir, maxBytes, revision)
	if err != nil {
		log.Fatalf("cache: CACHE_DIR %s: %v", dir, err)
	}
	srv := cache.New(cache.Config{
		Upstream: upstream, Revision: revision, Timeout: timeout,
		WarmConcurrency: workers, Version: version, MaxResponseBytes: maxBytes,
	}, store)

	if f := os.Getenv("CACHE_WARM_FILE"); f != "" {
		raw, err := os.ReadFile(f)
		if err != nil {
			log.Fatalf("cache: CACHE_WARM_FILE: %v", err)
		}
		reqs, err := cache.ParseWarmList(raw)
		if err != nil {
			log.Fatalf("cache: CACHE_WARM_FILE %s: %v", f, err)
		}
		q, a := srv.Warm(reqs)
		log.Printf("cache: warm-up from %s: %d to make, %d already kept", f, q, a)
	}

	port, err := strconv.Atoi(envOr("PORT", "8080"))
	if err != nil {
		log.Fatalf("cache: PORT: %v", err)
	}
	where := dir
	if where == "" {
		where = "memory"
	}
	addr := ":" + strconv.Itoa(port)
	log.Printf("cache %s: listening on %s, in front of %s (revision %q), kept in %s up to %d bytes",
		version, addr, upstream, revision, where, maxBytes)
	if err := http.ListenAndServe(addr, srv.Handler()); err != nil {
		log.Fatalf("cache: %v", err)
	}
}

// parseSize reads 1048576, 512M, 1G (powers of 1024).
func parseSize(s string) (int64, error) {
	s = strings.TrimSpace(strings.ToUpper(s))
	mult := int64(1)
	for suffix, m := range map[string]int64{"K": 1 << 10, "M": 1 << 20, "G": 1 << 30} {
		if strings.HasSuffix(s, suffix) {
			mult, s = m, strings.TrimSuffix(s, suffix)
			break
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%q is not a size like 1048576, 512M or 1G", s)
	}
	return n * mult, nil
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}
