package consolidation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

// Door is an OpenAI chat door.
type Door struct {
	URL   string `json:"url"`
	Model string `json:"model"`
	Key   string `json:"key,omitempty"`
}

// Budget bounds what a run may spend, and Spent is what it has.
type Budget struct {
	Calls  int `json:"calls"`
	Tokens int `json:"tokens"`
}

var (
	errBudget  = errors.New("the budget is spent")
	errRubbish = errors.New("the model answered with nothing that can be read")
	errSilent  = errors.New("the model does not answer")
	errRefused = errors.New("the model's door refuses")
)

const (
	maxAnswer = 4000 // tokens; a model that thinks aloud needs more than its answer
	tries     = 3
)

// mind asks the model, within the budget.
type mind struct {
	client  openai.Client
	model   string
	timeout time.Duration
	pause   time.Duration
	most    Budget
	spend   func(calls, tokens int)
	spent   func() Budget
}

func newMind(d Door, hc *http.Client, timeout, pause time.Duration) *mind {
	opts := []option.RequestOption{
		option.WithBaseURL(d.URL), option.WithHTTPClient(hc),
		option.WithMaxRetries(0), // each request is counted here
		option.WithAPIKey(d.Key),
	}
	if d.Key == "" {
		opts = append(opts, option.WithHeaderDel("Authorization"))
	}
	return &mind{client: openai.NewClient(opts...), model: d.Model, timeout: timeout, pause: pause}
}

// ask puts one question until it is answered with something that can be read: three times at
// most, and as often again when the door does not answer.
func (m *mind) ask(ctx context.Context, system, question string) ([]statement, error) {
	silent := 0
	for rubbish := 0; rubbish < tries; {
		text, err := m.once(ctx, system, question)
		if err == nil {
			if ss, ok := parse(text); ok {
				return ss, nil
			}
			rubbish++
			continue
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var api *openai.Error
		switch {
		case errors.Is(err, errBudget):
			return nil, err
		case errors.As(err, &api) && api.StatusCode < 500 && api.StatusCode != 429 && api.StatusCode != 408:
			return nil, fmt.Errorf("%w: %d", errRefused, api.StatusCode)
		}
		silent++
		if silent == tries {
			return nil, fmt.Errorf("%w: %s", errSilent, cut(err.Error(), 200))
		}
		d := m.pause << (2 * (silent - 1))
		if api != nil && api.Response != nil {
			if s, err := strconv.Atoi(api.Response.Header.Get("Retry-After")); err == nil && s > 0 {
				d = min(time.Duration(s)*time.Second, 2*time.Minute)
			}
		}
		if !wait(ctx, d) {
			return nil, ctx.Err()
		}
	}
	return nil, errRubbish
}

func (m *mind) once(ctx context.Context, system, question string) (string, error) {
	guess := (len(system)+len(question))/4 + 1 // tokens, near enough for Latin and Cyrillic both
	if s := m.spent(); s.Calls+1 > m.most.Calls || s.Tokens+guess+maxAnswer > m.most.Tokens {
		return "", errBudget
	}
	ctx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()
	m.spend(1, 0)
	r, err := m.client.Chat.Completions.New(ctx, openai.ChatCompletionNewParams{
		Model:       m.model,
		Temperature: openai.Float(0.3),
		MaxTokens:   openai.Int(maxAnswer),
		Messages:    []openai.ChatCompletionMessageParamUnion{openai.SystemMessage(system), openai.UserMessage(question)},
	})
	if err != nil {
		m.spend(0, guess) // it may have been read all the same
		return "", err
	}
	if len(r.Choices) == 0 {
		m.spend(0, guess)
		return "", nil
	}
	text := r.Choices[0].Message.Content
	used := int(r.Usage.TotalTokens)
	if used == 0 {
		used = guess + len(text)/4
	}
	m.spend(0, used)
	return text, nil
}

var thinking = regexp.MustCompile(`(?s)<think(?:ing)?>.*?</think(?:ing)?>`)

// nothing is an empty list on a line of its own, whatever is said around it.
var nothing = regexp.MustCompile(`(?m)^\s*(?:\x60{3}(?:json)?\s*)?\[\s*\]\s*(?:\x60{3})?\s*$`)

// parse finds the list the model was asked for, whatever it put around it. An empty list is an
// answer only with nothing written beside it: inside a list cut short there are empty ones too.
func parse(text string) ([]statement, bool) {
	text = strings.TrimSpace(thinking.ReplaceAllString(text, ""))
	for at := 0; ; {
		i := strings.IndexByte(text[at:], '[')
		if i < 0 {
			return nil, nothing.MatchString(text) && !strings.Contains(text, `"says"`)
		}
		at += i
		var items []map[string]any
		if json.NewDecoder(strings.NewReader(text[at:])).Decode(&items) == nil && len(items) > 0 {
			var out []statement
			good := false
			for _, x := range items {
				s := statement{rests: numbers(x["lines"]), insteadOf: numbers(x["instead_of"])}
				s.says, _ = x["says"].(string)
				s.says = strings.ToLower(strings.TrimSpace(s.says))
				s.text, _ = x["text"].(string)
				good = good || knownSays[s.says] && s.text != ""
				out = append(out, s)
			}
			return out, good
		}
		at++
	}
}

// numbers reads 12, "12", "#12" and lists of them.
func numbers(v any) []int {
	switch v := v.(type) {
	case float64:
		return []int{int(v)}
	case string:
		var out []int
		for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r < '0' || r > '9' }) {
			if n, err := strconv.Atoi(f); err == nil {
				out = append(out, n)
			}
		}
		return out
	case []any:
		var out []int
		for _, x := range v {
			out = append(out, numbers(x)...)
		}
		return out
	}
	return nil
}

func systemFor(name string) string {
	return "You are " + name + ". The day is over, you are asleep, and what you lived goes through your mind and becomes what you know. " +
		"Nobody will read it, so there is nobody to please."
}

// question puts one subject to the model: what was known of it, and the lines where it occurs,
// all numbered together.
func question(s *subject, journal, language string, old []Line, ls []line) (string, []evidence) {
	var b strings.Builder
	var ev []evidence
	who := "yourself"
	if !s.self {
		who = s.names[0]
		if last := s.names[len(s.names)-1]; !strings.EqualFold(last, who) {
			who += " (" + last + ")"
		}
	}
	if len(old) > 0 {
		b.WriteString("What you knew already:\n")
	}
	for i, l := range old {
		e := evidence{text: l.Text, kind: seen, teller: l.Teller, rests: l.RestsOn, old: i + 1}
		how := "seen"
		switch l.By {
		case "told":
			e.kind, how = told, "told"
			if l.Teller != "" {
				how = "told by " + nameOf(l.Teller)
			}
		case "guessed":
			e.kind, how = own, "your guess"
		}
		ev = append(ev, e)
		fmt.Fprintf(&b, "%d. (%s, %s) %s\n", len(ev), l.Says, how, l.Text)
	}
	if len(old) > 0 {
		b.WriteString("\n")
	}
	b.WriteString("What you lived since, as it went:\n")
	for _, l := range ls {
		e := evidence{text: cut(l.text, maxShown), kind: l.kind, rests: []Stretch{{Journal: journal, From: l.from, To: l.to}}}
		if l.kind == told {
			e.teller = l.source
		}
		ev = append(ev, e)
		fmt.Fprintf(&b, "%d. %s\n", len(ev), strings.ReplaceAll(e.text, "\n", " "))
	}
	in := "in the language most of the above is in"
	if language != "" {
		in = "in " + language
	}
	if s.self {
		in += ", in the first person"
	}
	fmt.Fprintf(&b, "\nWrite what you keep in mind about %s: a JSON array only, at most 6 objects, each exactly:\n", who)
	fmt.Fprintf(&b, `{"says": "what", "text": "one short sentence %s", "lines": [12, 40], "instead_of": []}`+"\n", in)
	if s.self {
		b.WriteString("says is one of: what (who you are, what you have learned of yourself), lived (what happened to you that still matters), expect (what you want or mean to do).\n")
	} else {
		b.WriteString("says is one of: what (who or what it is, what it is good for), lived (what was between you that still matters), toward_me (how they seem to take you, and for whom), expect (what you expect of it or mean to do).\n")
	}
	b.WriteString("lines: the numbers of the one to three lines above that the sentence rests on most. A sentence that rests on none is not wanted.\n" +
		"Only what the lines say. What you said or thought yourself shows only that you said or thought it, not that it is so.\n")
	if s.self {
		b.WriteString("What somebody takes you for, or says of you, is about them: leave it out.\n")
	} else {
		b.WriteString("If they take you for somebody else, that is how they take you, and not who you are.\n")
	}
	if len(old) > 0 {
		b.WriteString("What you knew stays by itself: do not write it again. When something new makes a line of it untrue, or says it better, put that line's number in instead_of.\n")
		if len(old) > maxLines-6 {
			fmt.Fprintf(&b, "There is room for %d more: say several old lines in one, naming them in both lines and instead_of.\n", maxLines-len(old))
		}
	}
	b.WriteString("If nothing new is worth keeping, answer [].")
	return b.String(), ev
}
