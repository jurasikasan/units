// Package neighbours stands in for units/threads and units/memory, as far as their contracts
// go and this unit uses them: for its tests, and for measuring with no stack around.
package neighbours

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Threads serves one journal. Entries can be added to it while it is served.
type Threads struct {
	ID string

	mu      sync.Mutex
	entries []json.RawMessage
}

// Append puts entries in as they are; each names its own seq.
func (t *Threads) Append(es ...json.RawMessage) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.entries = append(t.entries, es...)
}

func (t *Threads) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /threads/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != t.ID {
			http.Error(w, "no such thread", http.StatusNotFound)
			return
		}
		respond(w, 200, map[string]string{"id": t.ID})
	})
	mux.HandleFunc("GET /threads/{id}/entries", func(w http.ResponseWriter, r *http.Request) {
		t.mu.Lock()
		defer t.mu.Unlock()
		q := r.URL.Query()
		limit, err := strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 1000 {
			http.Error(w, "limit", http.StatusBadRequest)
			return
		}
		from := 0
		if q.Get("tail") == "true" {
			from = max(0, len(t.entries)-limit)
		} else {
			from, _ = strconv.Atoi(q.Get("after"))
		}
		from = min(from, len(t.entries))
		respond(w, 200, append([]json.RawMessage{}, t.entries[from:min(len(t.entries), from+limit)]...))
	})
	mux.ServeHTTP(w, r)
}

type mark struct {
	Sense string `json:"sense"`
	Value string `json:"value"`
}

type stretch struct {
	Journal string `json:"journal"`
	From    int    `json:"from"`
	To      int    `json:"to"`
}

type line struct {
	Says    string    `json:"says"`
	Text    string    `json:"text"`
	By      string    `json:"by"`
	Teller  string    `json:"teller,omitempty"`
	RestsOn []stretch `json:"rests_on,omitempty"`
}

type version struct {
	Number  int       `json:"number"`
	Name    string    `json:"name"`
	Lines   []line    `json:"lines"`
	Feeling *float64  `json:"feeling,omitempty"`
	MadeOf  []stretch `json:"made_of,omitempty"`
}

type card struct {
	ID       string    `json:"id"`
	Marks    []mark    `json:"marks"`
	Now      *version  `json:"now,omitempty"`
	Versions []version `json:"-"`
}

// Memory keeps one owner's cards and holds a version to memory's contract.
type Memory struct {
	mu    sync.Mutex
	cards []*card
	// Before, when set, is called before a version is written, the lock not held: a hand that
	// changes the card meanwhile, or a stop.
	Before func(id string)
}

func (m *Memory) led(k mark) *card {
	for _, c := range m.cards {
		for _, x := range c.Marks {
			if x == k {
				return c
			}
		}
	}
	return nil
}

func (m *Memory) byID(id string) *card {
	for _, c := range m.cards {
		if c.ID == id {
			return c
		}
	}
	return nil
}

func (m *Memory) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	mux := http.NewServeMux()
	locked := func(pattern string, f http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			m.mu.Lock()
			defer m.mu.Unlock()
			f(w, r)
		})
	}
	one := func(f func(http.ResponseWriter, *http.Request, *card)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			c := m.byID(r.PathValue("id"))
			if c == nil {
				http.Error(w, "no such card", http.StatusNotFound)
				return
			}
			f(w, r, c)
		}
	}
	locked("GET /owners/{owner}/cards", func(w http.ResponseWriter, r *http.Request) {
		asked, out := r.URL.Query()["mark"], []*card{}
		for _, c := range m.cards {
			here := len(asked) == 0
			for _, a := range asked {
				for _, k := range c.Marks {
					here = here || k.Sense+":"+k.Value == a
				}
			}
			if here {
				out = append(out, c)
			}
		}
		if len(asked) > 32 {
			http.Error(w, "marks", http.StatusBadRequest)
			return
		}
		respond(w, 200, out)
	})
	locked("POST /owners/{owner}/cards", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Marks []mark }
		if !read(w, r, &in) {
			return
		}
		if len(in.Marks) < 1 || len(in.Marks) > 32 {
			http.Error(w, "marks", http.StatusBadRequest)
			return
		}
		for _, k := range in.Marks {
			if m.led(k) != nil {
				http.Error(w, "a mark leads elsewhere", http.StatusConflict)
				return
			}
		}
		c := &card{ID: uuid.NewString(), Marks: in.Marks}
		m.cards = append(m.cards, c)
		respond(w, 201, c)
	})
	locked("POST /owners/{owner}/cards/{id}/marks", one(func(w http.ResponseWriter, r *http.Request, c *card) {
		var in struct{ Marks []mark }
		if !read(w, r, &in) {
			return
		}
		for _, k := range in.Marks {
			if from := m.led(k); from != nil {
				for i, x := range from.Marks {
					if x == k {
						from.Marks = append(from.Marks[:i:i], from.Marks[i+1:]...)
						break
					}
				}
			}
			c.Marks = append(c.Marks, k)
		}
		respond(w, 200, c)
	}))
	locked("GET /owners/{owner}/cards/{id}/versions", one(func(w http.ResponseWriter, _ *http.Request, c *card) {
		respond(w, 200, append([]version{}, c.Versions...))
	}))
	write := one(func(w http.ResponseWriter, r *http.Request, c *card) {
		var in struct {
			After *int
			version
		}
		if !read(w, r, &in) {
			return
		}
		if in.After == nil {
			http.Error(w, "after", http.StatusBadRequest)
			return
		}
		if *in.After != len(c.Versions) {
			http.Error(w, "the card has a newer version", http.StatusConflict)
			return
		}
		if err := check(in.version); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		v := in.version
		v.Number = len(c.Versions) + 1
		c.Versions = append(c.Versions, v)
		c.Now = &v
		respond(w, 201, v)
	})
	mux.HandleFunc("POST /owners/{owner}/cards/{id}/versions", func(w http.ResponseWriter, r *http.Request) {
		if m.Before != nil {
			m.Before(r.PathValue("id"))
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		write(w, r)
	})
	mux.ServeHTTP(w, r)
}

func check(v version) error {
	if v.Name == "" && len(v.Lines) == 0 && v.Feeling == nil {
		return fmt.Errorf("an empty version")
	}
	if len(v.Lines) > 16 || len(v.MadeOf) > 64 {
		return fmt.Errorf("too much")
	}
	for _, l := range v.Lines {
		n := utf8.RuneCountInString(l.Text)
		says := map[string]bool{"what": true, "lived": true, "toward_me": true, "expect": true}[l.Says]
		by := map[string]bool{"seen": true, "told": true, "guessed": true}[l.By]
		if n < 1 || n > 500 || !says || !by || l.Teller != "" && l.By != "told" || len(l.RestsOn) > 64 {
			return fmt.Errorf("a line that is none: %+v", l)
		}
		for _, s := range l.RestsOn {
			if s.Journal == "" || s.From < 1 || s.To < s.From {
				return fmt.Errorf("a stretch that is none: %+v", s)
			}
		}
	}
	for _, s := range v.MadeOf {
		if s.Journal == "" || s.From < 1 || s.To < s.From {
			return fmt.Errorf("a stretch that is none: %+v", s)
		}
	}
	return nil
}

func read(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

func respond(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
