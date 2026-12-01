package recorder

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// File is a file the store kept: what artifact_store's PUT answers, and where
// it is read from.
type File struct {
	Name      string `json:"name"`
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
	MediaType string `json:"media_type"`
	URL       string `json:"url"`
}

// Store keeps a recording's files.
type Store interface {
	Put(ctx context.Context, space, name, contentType string, body []byte) (File, error)
}

// ArtifactStore is artifact_store over HTTP: PUT /v1/{space}/{name}.
type ArtifactStore struct {
	Base   string // e.g. http://artifact_store:8094
	Client *http.Client
}

// Put implements Store. The file's url is read by name; its sha256 is what a
// reader checks the bytes against, and what GET /v1/_sha256/{hex} reads by.
func (a ArtifactStore) Put(ctx context.Context, space, name, contentType string, body []byte) (File, error) {
	c := a.Client
	if c == nil {
		c = &http.Client{Timeout: 60 * time.Second}
	}
	u := strings.TrimRight(a.Base, "/") + "/v1/" + url.PathEscape(space) + "/" + url.PathEscape(name)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(body))
	if err != nil {
		return File{}, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-Principal-Id", "recorder")
	resp, err := c.Do(req)
	if err != nil {
		return File{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode/100 != 2 {
		return File{}, fmt.Errorf("artifact_store PUT %s/%s: %d %s", space, name, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var f struct {
		SHA256 string `json:"sha256"`
		Size   int64  `json:"size"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return File{}, fmt.Errorf("artifact_store PUT %s/%s: %w", space, name, err)
	}
	return File{Name: name, SHA256: f.SHA256, Size: f.Size, MediaType: contentType, URL: u}, nil
}
