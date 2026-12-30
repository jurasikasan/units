package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Memory is the brain's thread in threads, spoken to over its REST API.
//
// The thread is Thread when configured. Otherwise it is found again by the
// brain's own subject (GET /threads?member=…, the newest), or opened and
// joined on the first start: a restart keeps its memory without an id
// carried by hand. Until a thread is had (threads down at start), every
// tick tries again; the brain thinks all the same.
type Memory struct {
	URL    string
	Client *http.Client
	Self   uuid.UUID
	Thread string // BRAIN_THREAD; empty: found or opened

	mu     sync.Mutex
	thread string
}

// Entry is a thread entry as the brain writes and reads it (threads CONTRACT
// v0.4.0): create entries with text, image and data blocks, and occurred.
type Entry struct {
	// Seq is its place in the thread, 1, 2, 3…, given by threads.
	Seq      int64     `json:"seq,omitempty"`
	Sender   string    `json:"sender"`
	Kind     string    `json:"kind"`
	Content  []Block   `json:"content,omitempty"`
	Occurred *Occurred `json:"occurred,omitempty"`
}

// Block is a text, an image, a tool_call, a tool_result or a data block
// (threads CONTRACT §1): a tool_call is id, name, args; a tool_result is
// call_id, text, is_error; a data block, for machines, is schema and data.
type Block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	URL       string          `json:"url,omitempty"`
	MediaType string          `json:"media_type,omitempty"`
	SHA256    string          `json:"sha256,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Args      json.RawMessage `json:"args,omitempty"`
	CallID    string          `json:"call_id,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
	Schema    string          `json:"schema,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

// Occurred is perception time on an entry.
type Occurred struct {
	Start time.Time  `json:"start"`
	End   *time.Time `json:"end,omitempty"`
}

// Resolve gives the thread's id, finding or opening it the first time.
// opened is true when this call opened it.
func (m *Memory) Resolve(ctx context.Context) (id string, opened bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.thread != "" {
		return m.thread, false, nil
	}
	if m.Thread != "" {
		m.thread = m.Thread
		return m.thread, false, nil
	}
	var found []struct {
		ID string `json:"id"`
	}
	if err := m.call(ctx, http.MethodGet, "/threads?member="+url.QueryEscape(m.Self.String()), nil, &found); err != nil {
		return "", false, err
	}
	if len(found) > 0 { // newest first
		m.thread = found[0].ID
		return m.thread, false, nil
	}
	var t struct {
		ID string `json:"id"`
	}
	if err := m.call(ctx, http.MethodPost, "/threads", map[string]any{"opened_by": m.Self.String()}, &t); err != nil {
		return "", false, err
	}
	if err := m.call(ctx, http.MethodPost, "/threads/"+t.ID+"/entries",
		Entry{Sender: m.Self.String(), Kind: "join"}, nil); err != nil {
		return "", false, fmt.Errorf("thread %s opened, not joined: %w", t.ID, err)
	}
	m.thread = t.ID
	return m.thread, true, nil
}

// Window is how much of the thread is recalled (CONTRACT §2.3, UNIT-283):
// High entries at most. With Low under High it stands still and is cut in
// steps: it grows until it would hold more than High, then its start moves on
// to leave Low and stands again, so that between cuts each request begins as
// the last one did and a prefix cache holds. Low 0, or High: the last High
// entries, sliding.
type Window struct{ High, Low int }

// First is the seq of the first entry recalled of a thread whose last is
// last. It is read off the thread's length alone, so a brain made anew, or
// started again, finds the same start.
func (w Window) First(last int64) int64 {
	if w.High <= 0 {
		return last + 1
	}
	over := last - int64(w.High)
	if over <= 0 {
		return 1
	}
	step := int64(1)
	if w.Low > 0 && w.Low < w.High {
		step = int64(w.High - w.Low)
	}
	return (over+step-1)/step*step + 1
}

// least is the fewest entries a thread long enough is recalled by.
func (w Window) least() int {
	if w.Low > 0 && w.Low < w.High {
		return w.Low
	}
	return w.High
}

// Recall reads the entries of the window, oldest first. A window that stands
// still does not begin with the answer of a call it has cut off.
func (m *Memory) Recall(ctx context.Context, w Window) ([]Entry, error) {
	if w.High <= 0 {
		return nil, nil
	}
	id, _, err := m.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	var out []Entry
	err = m.call(ctx, http.MethodGet, "/threads/"+id+"/entries?tail=true&limit="+strconv.Itoa(w.High), nil, &out)
	if err != nil || len(out) == 0 || w.least() == w.High {
		return out, err
	}
	first := w.First(out[len(out)-1].Seq)
	for len(out) > 0 && out[0].Seq < first {
		out = out[1:]
	}
	if len(out) > 0 && first > 1 && answersCall(out[0]) {
		out = out[1:]
	}
	return out, nil
}

// answersCall: the entry is what came of an act, its call the entry before.
func answersCall(e Entry) bool {
	for _, b := range e.Content {
		if b.Type == "tool_result" {
			return true
		}
	}
	return false
}

// Append writes one entry at the end of the thread and gives its id and
// seq, as threads minted them.
func (m *Memory) Append(ctx context.Context, e Entry) (string, int64, error) {
	id, _, err := m.Resolve(ctx)
	if err != nil {
		return "", 0, err
	}
	var written struct {
		ID  string `json:"id"`
		Seq int64  `json:"seq"`
	}
	err = m.call(ctx, http.MethodPost, "/threads/"+id+"/entries", e, &written)
	return written.ID, written.Seq, err
}

func (m *Memory) call(ctx context.Context, method, path string, in, out any) error {
	var body *bytes.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	} else {
		body = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(m.URL, "/")+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	raw, err := do(m.Client, req, 16<<20)
	if err != nil {
		return fmt.Errorf("threads %s %s: %w", method, strings.SplitN(path, "?", 2)[0], err)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("threads %s %s: bad body: %w", method, path, err)
		}
	}
	return nil
}
