package consolidation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"
)

// Mark is what one sense tells a card's object by (memory CONTRACT §1).
type Mark struct {
	Sense string `json:"sense"`
	Value string `json:"value"`
}

// Stretch is a part of a journal, both ends in.
type Stretch struct {
	Journal string `json:"journal"`
	From    int    `json:"from"`
	To      int    `json:"to"`
}

// Line is one thing known.
type Line struct {
	Says    string    `json:"says"`
	Text    string    `json:"text"`
	By      string    `json:"by"`
	Teller  string    `json:"teller,omitempty"`
	RestsOn []Stretch `json:"rests_on,omitempty"`
}

// Version is the whole of what is known.
type Version struct {
	Number  int       `json:"number"`
	Name    string    `json:"name"`
	Lines   []Line    `json:"lines"`
	Feeling *float64  `json:"feeling"`
	MadeOf  []Stretch `json:"made_of"`
}

// Card is a card of memory's.
type Card struct {
	ID    string   `json:"id"`
	Marks []Mark   `json:"marks"`
	Now   *Version `json:"now"`
}

// VersionInput is a version as memory takes it.
type VersionInput struct {
	After   int       `json:"after"`
	Name    string    `json:"name"`
	Lines   []Line    `json:"lines"`
	Feeling *float64  `json:"feeling,omitempty"`
	MadeOf  []Stretch `json:"made_of,omitempty"`
}

// statusError is an answer that is no success.
type statusError struct {
	what string
	code int
	body string
}

func (e *statusError) Error() string { return fmt.Sprintf("%s: %d %s", e.what, e.code, e.body) }

func isStatus(err error, code int) bool {
	var s *statusError
	return errors.As(err, &s) && s.code == code
}

// neighbour is threads' or memory's door. What may pass (no answer, a 5xx) is tried again.
type neighbour struct {
	name, url string
	http      *http.Client
	pause     time.Duration
}

func (n neighbour) call(ctx context.Context, method, path string, in, out any) (http.Header, error) {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return nil, err
		}
	}
	var last error
	for try := range 4 {
		if try > 0 && !wait(ctx, n.pause<<(2*(try-1))) {
			return nil, ctx.Err()
		}
		req, err := http.NewRequestWithContext(ctx, method, n.url+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		if in != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := n.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			last = fmt.Errorf("%s: %w", n.name, err)
			continue
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		_ = resp.Body.Close()
		if err != nil {
			last = fmt.Errorf("%s: %w", n.name, err)
			continue
		}
		if resp.StatusCode >= 300 {
			last = &statusError{n.name + " " + method, resp.StatusCode, cut(string(data), 200)}
			if resp.StatusCode >= 500 {
				continue
			}
			return nil, last
		}
		if out != nil {
			if err := json.Unmarshal(data, out); err != nil {
				return nil, fmt.Errorf("%s: %w", n.name, err)
			}
		}
		return resp.Header, nil
	}
	return nil, last
}

func wait(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// journal reads threads.
type journal struct{ neighbour }

func (j journal) end(ctx context.Context, thread string) (int, error) {
	var es []Entry
	_, err := j.call(ctx, http.MethodGet, "/threads/"+thread+"/entries?tail=true&limit=1", nil, &es)
	if err != nil || len(es) == 0 {
		return 0, err
	}
	return es[len(es)-1].Seq, nil
}

func (j journal) entries(ctx context.Context, thread string, after, upTo, most int) ([]Entry, error) {
	var out []Entry
	for after < upTo && len(out) < most {
		var es []Entry
		q := fmt.Sprintf("/threads/%s/entries?after=%d&limit=%d", thread, after, min(1000, most-len(out)))
		if _, err := j.call(ctx, http.MethodGet, q, nil, &es); err != nil {
			return nil, err
		}
		if len(es) == 0 {
			break
		}
		for _, e := range es {
			if e.Seq <= upTo {
				out = append(out, e)
			}
		}
		after = es[len(es)-1].Seq
	}
	return out, nil
}

// memory reads and writes one owner's cards.
type memory struct {
	neighbour
	owner string
}

func (m memory) path(rest string) string { return "/owners/" + m.owner + "/cards" + rest }

func (m memory) all(ctx context.Context) ([]Card, error) {
	var cs []Card
	_, err := m.call(ctx, http.MethodGet, m.path(""), nil, &cs)
	return cs, err
}

// find is the cards the marks lead to. Up to 32 marks are asked by.
func (m memory) find(ctx context.Context, marks []Mark) ([]Card, error) {
	q := url.Values{}
	for _, k := range marks[:min(len(marks), 32)] {
		q.Add("mark", k.Sense+":"+k.Value)
	}
	var cs []Card
	_, err := m.call(ctx, http.MethodGet, m.path("?"+q.Encode()), nil, &cs)
	return cs, err
}

func (m memory) create(ctx context.Context, marks []Mark) (Card, error) {
	var c Card
	_, err := m.call(ctx, http.MethodPost, m.path(""), map[string]any{"marks": marks[:min(len(marks), 32)]}, &c)
	return c, err
}

func (m memory) mark(ctx context.Context, id string, marks []Mark) error {
	_, err := m.call(ctx, http.MethodPost, m.path("/"+id+"/marks"), map[string]any{"marks": marks}, nil)
	return err
}

func (m memory) versions(ctx context.Context, id string) ([]Version, error) {
	var vs []Version
	_, err := m.call(ctx, http.MethodGet, m.path("/"+id+"/versions"), nil, &vs)
	return vs, err
}

func (m memory) write(ctx context.Context, id string, v VersionInput) error {
	if v.Lines == nil {
		v.Lines = []Line{}
	}
	_, err := m.call(ctx, http.MethodPost, m.path("/"+id+"/versions"), v, nil)
	return err
}

// unread names the stretches of a journal the model gave nothing readable of: they stand in the
// card's made_of under a name of their own, and the next run comes back to them.
func unread(journal string) string { return journal + "#unread" }

// goneThrough is how far into the journal the card's versions, any of them, have got: where a
// hand wrote one and named no stretch, what was gone through stays so. Left is what was unread
// on the way, by the newest version that speaks of this journal.
func goneThrough(vs []Version, journal string) (n int, left []Stretch) {
	for _, v := range vs {
		var here []Stretch
		speaks := false
		for _, s := range v.MadeOf {
			switch s.Journal {
			case unread(journal):
				here = append(here, s)
			case journal:
			default:
				continue
			}
			speaks = true
			n = max(n, s.To)
		}
		if speaks {
			left = here
		}
	}
	return n, left
}

// without takes from..to of one journal out of the stretches.
func without(ss []Stretch, journal string, from, to int) []Stretch {
	var out []Stretch
	for _, s := range ss {
		if s.Journal != journal || s.To < from || s.From > to {
			out = append(out, s)
			continue
		}
		if s.From < from {
			out = append(out, Stretch{journal, s.From, from - 1})
		}
		if s.To > to {
			out = append(out, Stretch{journal, to + 1, s.To})
		}
	}
	return out
}

// join puts stretches together, in order, neighbours made one. Over most, the two nearest
// become one, so that it grows no longer and claims as little too much as it can.
func join(ss []Stretch, most int) []Stretch {
	ss = append([]Stretch(nil), ss...)
	sort.SliceStable(ss, func(i, j int) bool {
		if ss[i].Journal != ss[j].Journal {
			return ss[i].Journal < ss[j].Journal
		}
		return ss[i].From < ss[j].From
	})
	var out []Stretch
	for _, s := range ss {
		if n := len(out) - 1; n >= 0 && out[n].Journal == s.Journal && s.From <= out[n].To+1 {
			out[n].To = max(out[n].To, s.To)
			continue
		}
		out = append(out, s)
	}
	for len(out) > most {
		best, gap := -1, 0
		for i := 1; i < len(out); i++ {
			if g := out[i].From - out[i-1].To; out[i].Journal == out[i-1].Journal && (best < 0 || g < gap) {
				best, gap = i, g
			}
		}
		if best < 0 {
			return out[len(out)-most:]
		}
		out[best-1].To = out[best].To
		out = append(out[:best], out[best+1:]...)
	}
	return out
}

func (s Stretch) String() string { return strconv.Itoa(s.From) + "-" + strconv.Itoa(s.To) }
