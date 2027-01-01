// Package standin is an OpenAI chat door with no model behind it: it says of the sample what
// sample/answers.json has for it, mistakes among them, naming the lines by the numbers they
// were given.
package standin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/jurasikasan/units/consolidation/sample"
)

var (
	numbered = regexp.MustCompile(`(?m)^(\d+)\. (.*)$`)
	about    = regexp.MustCompile(`(?m)^Write what you keep in mind about ([^ :]+)`)
	knew     = regexp.MustCompile(`^What you knew of ([^ :]+) until today`)
)

// Model answers. Every Stumble-th answer is prose with no list in it; 0 is never.
type Model struct {
	Stumble int

	mu    sync.Mutex
	asked []string
}

// Asked is the questions it was put.
func (m *Model) Asked() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.asked...)
}

func (m *Model) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		_, _ = fmt.Fprintf(w, `{"asked": %d}`, len(m.Asked()))
		return
	}
	var q struct {
		Model    string
		Messages []struct{ Role, Content string }
	}
	if err := json.NewDecoder(r.Body).Decode(&q); err != nil || len(q.Messages) == 0 {
		http.Error(w, "no question", http.StatusBadRequest)
		return
	}
	text := q.Messages[len(q.Messages)-1].Content
	m.mu.Lock()
	m.asked = append(m.asked, text)
	n := len(m.asked)
	m.mu.Unlock()
	answer := Answer(text)
	if m.Stumble > 0 && n%m.Stumble == 0 {
		answer = "I would rather tell it in my own words: it was a long day [really]."
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "standin", "object": "chat.completion", "created": 1, "model": q.Model,
		"choices": []any{map[string]any{"index": 0, "finish_reason": "stop",
			"message": map[string]any{"role": "assistant", "content": answer}}},
		"usage": map[string]int{"prompt_tokens": len(text) / 4, "completion_tokens": len(answer) / 4, "total_tokens": (len(text) + len(answer)) / 4},
	})
}

// Answer is the list for one question.
func Answer(question string) string {
	if m := knew.FindStringSubmatch(question); m != nil {
		return ends(m[1], question)
	}
	who := about.FindStringSubmatch(question)
	if who == nil {
		return "[]"
	}
	lines := numbered.FindAllStringSubmatch(question, -1)
	number := func(words string) string {
		for _, l := range lines {
			if strings.Contains(l[2], words) {
				return l[1]
			}
		}
		return ""
	}
	type item struct {
		Says      string        `json:"says"`
		Text      string        `json:"text"`
		Lines     []json.Number `json:"lines"`
		InsteadOf []json.Number `json:"instead_of"`
	}
	out := []item{}
	for _, a := range sample.Answers() {
		if a.About != who[1] || a.Text != "" && number(a.Text) != "" {
			continue
		}
		it := item{Says: a.Says, Text: a.Text, Lines: []json.Number{}, InsteadOf: []json.Number{}}
		all := true
		for _, words := range a.Lines {
			n := number(words)
			all = all && n != ""
			it.Lines = append(it.Lines, json.Number(n))
		}
		for _, words := range a.InsteadOf {
			if n := number(words); n != "" {
				it.InsteadOf = append(it.InsteadOf, json.Number(n))
			}
		}
		if all {
			out = append(out, it)
		}
	}
	b, _ := json.Marshal(out)
	return "Here it is:\n```json\n" + string(b) + "\n```"
}

// ends answers which of the old lines are no longer so.
func ends(who, question string) string {
	before, today, _ := strings.Cut(question, "What you have learned today:")
	find := func(part, words string) json.Number {
		for _, l := range numbered.FindAllStringSubmatch(part, -1) {
			if strings.Contains(l[2], words) {
				return json.Number(l[1])
			}
		}
		return ""
	}
	out := []map[string]any{}
	for _, a := range sample.Answers() {
		if by := find(today, a.Text); a.About == who && by != "" {
			for _, e := range a.Ends {
				if old := find(before, e.Old); old != "" {
					out = append(out, map[string]any{"old": old, "new": by, "was": e.Was})
				}
			}
		}
	}
	b, _ := json.Marshal(out)
	return "```json\n" + string(b) + "\n```"
}
