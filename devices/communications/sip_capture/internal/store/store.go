// Package store puts a capture into artifact_store and names the URL it is
// read back by.
package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Stored is where a capture went.
type Stored struct {
	Space  string
	Name   string
	Sha256 string
	Bytes  int
	URL    string // read by content: immutable while a name holds the bytes
}

// Client writes to one space of an artifact_store.
type Client struct {
	Base  string // http://artifact_store:8094
	Space string
	HTTP  *http.Client
}

var unsafe = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// Name is a capture's file name: its start in UTC and its SIP Call-ID, the
// characters a name may not hold made _.
func Name(started time.Time, callID string) string {
	id := unsafe.ReplaceAllString(callID, "_")
	if len(id) > 200 {
		id = id[:200]
	}
	return started.UTC().Format("20060102T150405.000Z") + "-" + id + ".pcap"
}

// Put stores data under name; a 503 is tried again a few times.
func (c Client) Put(ctx context.Context, name string, data []byte) (Stored, error) {
	sum := sha256.Sum256(data)
	want := hex.EncodeToString(sum[:])
	url := strings.TrimRight(c.Base, "/") + "/v1/" + c.Space + "/" + name
	var last error
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return Stored{}, ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(data))
		if err != nil {
			return Stored{}, err
		}
		req.Header.Set("Content-Type", "application/vnd.tcpdump.pcap")
		resp, err := c.HTTP.Do(req)
		if err != nil {
			last = err
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusServiceUnavailable {
			last = fmt.Errorf("store: PUT %s: 503", name)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return Stored{}, fmt.Errorf("store: PUT %s: %d %s", name, resp.StatusCode, strings.TrimSpace(string(body)))
		}
		var f struct {
			Sha256 string `json:"sha256"`
		}
		if err := json.Unmarshal(body, &f); err != nil {
			return Stored{}, fmt.Errorf("store: PUT %s: %w", name, err)
		}
		if f.Sha256 != want {
			return Stored{}, fmt.Errorf("store: PUT %s: stored sha256 %s, sent %s", name, f.Sha256, want)
		}
		return Stored{
			Space:  c.Space,
			Name:   name,
			Sha256: want,
			Bytes:  len(data),
			URL:    strings.TrimRight(c.Base, "/") + "/v1/_sha256/" + want,
		}, nil
	}
	return Stored{}, last
}
