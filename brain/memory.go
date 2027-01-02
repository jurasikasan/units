package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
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

// Recall reads the entries of the window, oldest first. A cut thread begins
// with something perceived when that is near, and never holds the answer of a
// call that was cut off.
func (m *Memory) Recall(ctx context.Context, w Window) ([]Entry, error) {
	if w.High <= 0 {
		return nil, nil
	}
	es, err := m.last(ctx, w.High)
	if err != nil {
		return nil, err
	}
	return w.of(es, m.Self.String()), nil
}

// last reads the last n entries as they are, oldest first.
func (m *Memory) last(ctx context.Context, n int) ([]Entry, error) {
	id, _, err := m.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	var out []Entry
	err = m.call(ctx, http.MethodGet, "/threads/"+id+"/entries?tail=true&limit="+strconv.Itoa(n), nil, &out)
	return out, err
}

// of is what is recalled of the thread's last entries, es (UNIT-321). There are
// providers that refuse a history beginning with an act, so the start moves on
// from the cut to the nearest percept, letting go of the brain's own entries
// before it: of half of what a cut leaves at most, lest a long row of acts be
// forgotten for the one percept at its end. With none so near it stays at the
// cut, and the messages begin with NotRecalled. Only entries that were there at
// the cut are looked at, so the start still stands until the next.
func (w Window) of(es []Entry, self string) []Entry {
	if len(es) == 0 {
		return es
	}
	first := w.First(es[len(es)-1].Seq)
	for len(es) > 0 && es[0].Seq < first {
		es = es[1:]
	}
	if len(es) == 0 || es[0].Seq <= 1 {
		return es // all of it: nothing was cut
	}
	for i := 0; i <= w.least()/2 && i < len(es); i++ {
		if perceived(es[i], self) {
			es = es[i:]
			break
		}
	}
	calls := map[string]bool{}
	out := make([]Entry, 0, len(es))
	for _, e := range es {
		orphan := false
		for _, b := range e.Content {
			switch b.Type {
			case "tool_call":
				calls[b.ID] = true
			case "tool_result":
				orphan = orphan || e.Sender == self && !calls[b.CallID]
			}
		}
		if !orphan {
			out = append(out, e)
		}
	}
	return out
}

// perceived: the entry is told to the model as something perceived.
func perceived(e Entry, self string) bool {
	if e.Kind != "create" || e.Sender == self {
		return false
	}
	for _, b := range e.Content {
		if b.Type == "text" && b.Text != "" {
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

// journal writes what one thought leaves in memory, in order; once an entry
// could not be written the rest are not. It outlives the brain let go for long
// enough to write what it has.
type journal struct {
	m       *Mind
	ctx     context.Context
	going   sync.WaitGroup
	failed  bool
	thread  string
	written []string
	seqs    []int64
}

// A brain let go has lastDeed for the act it is in to end by itself, and lastWords
// more to write what it remembers.
const (
	lastDeed  = 3 * time.Second
	lastWords = 3 * time.Second
)

func (m *Mind) journal(ctx context.Context) (*journal, context.CancelFunc) {
	jctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() {
		select {
		case <-jctx.Done():
		case <-time.After(lastDeed + lastWords):
			cancel()
		}
	})
	return &journal{m: m, ctx: jctx}, func() { stop(); cancel() }
}

// beside writes es while the thought goes on.
func (j *journal) beside(es []Entry) { j.going.Go(func() { j.append(es) }) }

// write writes es after what is being written.
func (j *journal) write(es []Entry) {
	j.going.Wait()
	j.append(es)
}

func (j *journal) append(es []Entry) {
	m := j.m
	if j.failed || len(es) == 0 {
		return
	}
	id, opened, err := m.Memory.Resolve(j.ctx)
	if err != nil {
		j.failed = true
		m.Counts.MemoryErrs.Add(1)
		m.Log.Warn("memory: no thread, nothing written", "err", err.Error())
		return
	}
	if opened {
		m.Log.Info("memory: thread opened", "thread", id, "self", m.Cfg.Self.String())
	}
	if j.thread = id; j.written == nil {
		j.written = []string{}
	}
	for _, e := range es {
		if e.Seq > 0 { // it is there
			j.seqs = append(j.seqs, e.Seq)
			continue
		}
		eid, seq, err := m.Memory.Append(j.ctx, e)
		if err != nil {
			j.failed = true
			m.Counts.MemoryErrs.Add(1)
			m.Log.Warn("memory: append failed, the rest not written", "err", err.Error())
			return
		}
		j.written, j.seqs = append(j.written, eid), append(j.seqs, seq)
	}
}

// close gives the thread, and the ids and seqs of the entries, as far as they
// were written.
func (j *journal) close() (thread string, written []string, seqs []int64) {
	j.going.Wait()
	return j.thread, j.written, j.seqs
}

// inMemory finds those of ps that the recall holds already, read again after a
// restart for want of an answer. They are told as what is new and not written
// twice, so their entries leave the recall.
func inMemory(recall []Entry, ps []Percept) []Entry {
	at := make(map[string]int, len(ps))
	for i, p := range ps {
		at[noteOf(p).ID] = i
	}
	return slices.DeleteFunc(slices.Clone(recall), func(e Entry) bool {
		for _, b := range e.Content {
			if i, again := at[noteID(b)]; again {
				ps[i].seq = e.Seq
				return true
			}
		}
		return false
	})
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
