package recollection

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// maxWords is how long one card's words are at most, in characters.
const maxWords = 1000

// Card is as much of memory's card as is told.
type Card struct {
	ID  string `json:"id"`
	Now *struct {
		Number  int      `json:"number"`
		Name    string   `json:"name"`
		Lines   []Line   `json:"lines"`
		Feeling *float64 `json:"feeling"`
	} `json:"now"`
}

// Line is one thing known, and how it was learned.
type Line struct {
	Says   string `json:"says"`
	Text   string `json:"text"`
	By     string `json:"by"`
	Teller string `json:"teller"`
}

// HTTPMemory is units/memory over HTTP.
type HTTPMemory struct {
	URL    string
	Client *http.Client
}

// ByMarks is the cards marks lead to, each once.
func (h HTTPMemory) ByMarks(ctx context.Context, owner uuid.UUID, marks []Mark) ([]Card, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	q := url.Values{}
	for _, m := range marks {
		q.Add("mark", m.Sense+":"+m.Value)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.URL+"/owners/"+owner.String()+"/cards?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := h.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		words, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return nil, fmt.Errorf("memory answered %d: %s", resp.StatusCode, strings.TrimSpace(string(words)))
	}
	var cards []Card
	return cards, json.NewDecoder(resp.Body).Decode(&cards)
}

// words is a card as it comes to mind: that it is of before, then each line
// behind how it was learned. "" when nothing is known yet.
func (c Card) words(self bool) string {
	if c.Now == nil {
		return ""
	}
	var says []string
	size, more := 0, false
	for _, l := range c.Now.Lines {
		w := l.words()
		if size += utf8.RuneCountInString(w) + 1; size > maxWords {
			more = true
			break
		}
		says = append(says, w)
	}
	if f := c.Now.Feeling; f != nil && *f >= 0.3 {
		says = append(says, "Pleasant to you.")
	} else if f != nil && *f <= -0.3 {
		says = append(says, "Unpleasant to you.")
	}
	name := strings.Join(strings.Fields(c.Now.Name), " ")
	if len(says) == 0 && name == "" {
		return ""
	}
	of := ""
	switch {
	case self:
		of = " of yourself"
	case name != "":
		of = " of " + name
	}
	if more {
		says = append(says, "There is more you do not recall now.")
	}
	if len(says) == 0 {
		return "You remember" + of + " from before, only the name."
	}
	return "What you remember" + of + ", from before, not from now: " + strings.Join(says, " ")
}

func (l Line) words() string {
	how := "You recall" // memory says how; were it ever not to, it is not seen
	switch l.By {
	case "seen":
		how = "You saw"
	case "told":
		if how = "You were told"; teller(l.Teller) != "" {
			how = teller(l.Teller) + " told you"
		}
	case "guessed":
		how = "You guess"
	}
	switch l.Says {
	case "lived":
		how += " (what was)"
	case "toward_me":
		how += " (toward you)"
	case "expect":
		how += " (what to expect)"
	}
	text := strings.Join(strings.Fields(l.Text), " ")
	if !strings.ContainsAny(text[max(0, len(text)-1):], ".!?") && !strings.HasSuffix(text, "…") {
		text += "."
	}
	return how + ": " + text
}

// teller is who told, by name: the last segment of urn:body:pasha:, as a mind
// is told the senders of its other senses. "" for a voice with no name.
func teller(from string) string {
	if nameless(from) {
		return ""
	}
	parts := strings.Split(strings.TrimRight(strings.TrimSpace(from), ":"), ":")
	return strings.Join(strings.Fields(parts[len(parts)-1]), " ")
}
