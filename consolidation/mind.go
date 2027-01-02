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
	errBusy    = errors.New("the model's quota is used up")
	errRefused = errors.New("the model's door refuses")
)

// Unreadable counts the answers nothing could be read of, by what they were.
type Unreadable struct {
	Cut    int `json:"cut"`     // at the limit of its length, before one whole item
	Empty  int `json:"empty"`   // no words, or none but thoughts
	NoList int `json:"no_list"` // words, and no list in them
	Other  int `json:"other"`   // a list of something else than was asked for
}

const (
	usual     = 4000 // tokens of an answer, until some are seen
	leastKept = 1000 // tokens kept for an answer, however short they were till now
	tries     = 3
	muteAfter = 15 // unreadable answers in a row: it is the model, not them. More than one subject can take
)

// mind asks the model, within the budget.
type mind struct {
	client   openai.Client
	model    string
	timeout  time.Duration
	pause    time.Duration
	patience time.Duration // the longest one question waits for a quota
	most     Budget
	longest  int // tokens of an answer, a model's thoughts before it among them
	waited   func(time.Duration)
	failed   func(func(*Unreadable))
	salvaged func()
	spend    func(calls, tokens, thought int)
	spent    func() Budget

	heard bool // it has been read at least once
	mute  int  // unreadable answers in a row

	answers, written int // the answers so far, and their tokens
}

func newMind(d Door, hc *http.Client, timeout, pause, patience time.Duration) *mind {
	opts := []option.RequestOption{
		option.WithBaseURL(d.URL), option.WithHTTPClient(hc),
		option.WithMaxRetries(0), // each request is counted here
		option.WithAPIKey(d.Key),
	}
	if d.Key == "" {
		opts = append(opts, option.WithHeaderDel("Authorization"))
	}
	return &mind{client: openai.NewClient(opts...), model: d.Model, timeout: timeout, pause: pause, patience: patience}
}

// ask puts one question until its answer can be read: so many times at most, and three when the
// door does not answer. With shorter, a shorter question can be put instead: an answer cut at its
// length is then not asked for again, as it would be cut again. A quota is waited for: nobody is waiting for sleep. One that
// will not be back within the patience (a day's) ends it at once if the door says so.
func (m *mind) ask(ctx context.Context, system, question string, times int, shorter bool, readable func(string) bool) error {
	silent, busy := 0, 0
	left := m.patience
	for rubbish := 0; rubbish < times; {
		text, short, err := m.once(ctx, system, question)
		if err == nil {
			if readable(text) {
				m.heard, m.mute = true, 0
				if short {
					m.salvaged()
				}
				return nil
			}
			m.failed(func(u *Unreadable) { u.count(text, short) })
			if m.mute++; m.mute >= muteAfter {
				return errMute
			}
			if short && shorter {
				return errRubbish
			}
			rubbish++
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var api *openai.Error
		isAPI := errors.As(err, &api)
		var d time.Duration
		switch {
		case errors.Is(err, errBudget):
			return err
		case isAPI && api.StatusCode == http.StatusTooManyRequests:
			d = min(5*m.pause<<min(busy, 4), 30*m.pause) // 10 s, 20, 40, then a minute each
			busy++
			if said := quotaBack(api); said > 0 {
				d = max(d, said+m.pause/2)
			}
			if d > left {
				return fmt.Errorf("%w: %s", errBusy, cut(err.Error(), 200))
			}
			left -= d
		case isAPI && api.StatusCode < 500 && api.StatusCode != http.StatusRequestTimeout:
			return fmt.Errorf("%w: %d", errRefused, api.StatusCode)
		default:
			silent++
			if silent == tries {
				return fmt.Errorf("%w: %s", errSilent, cut(err.Error(), 200))
			}
			d = m.pause << (2 * (silent - 1))
		}
		if !wait(ctx, d) {
			return ctx.Err()
		}
		m.waited(d)
	}
	return errRubbish
}

func (u *Unreadable) count(text string, short bool) {
	items, _ := list(text, "")
	switch {
	case short:
		u.Cut++
	case said(text) == "":
		u.Empty++
	case len(items) > 0:
		u.Other++
	default:
		u.NoList++
	}
}

var (
	again = regexp.MustCompile(`(?i)(?:try again|retry)(?: in| after)?:?\s*((?:\d+(?:\.\d+)?\s*(?:hours?|h|minutes?|min|ms|m|seconds?|sec|s)\b?\s*)+)`)
	span  = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(h|ms|m|s)`)
)

// quotaBack is when the door says to come back, 0 when it does not: by its header, or in words,
// which is all that is left of it behind a router. Of several (a door behind it each), the soonest.
func quotaBack(e *openai.Error) time.Duration {
	if e.Response != nil {
		if s, err := strconv.ParseFloat(e.Response.Header.Get("Retry-After"), 64); err == nil && s > 0 {
			return time.Duration(s * float64(time.Second))
		}
	}
	var soonest time.Duration
	for _, m := range again.FindAllStringSubmatch(e.RawJSON()+" "+e.Message, -1) {
		var d time.Duration
		for _, p := range span.FindAllStringSubmatch(m[1], -1) {
			n, _ := strconv.ParseFloat(p[1], 64)
			unit := map[string]time.Duration{"h": time.Hour, "m": time.Minute, "s": time.Second, "ms": time.Millisecond}[strings.ToLower(p[2])]
			d += time.Duration(n * float64(unit))
		}
		if d > 0 && (soonest == 0 || d < soonest) {
			soonest = d
		}
	}
	return soonest
}

// once makes one request; short tells that the answer was cut at the limit of its length.
func (m *mind) once(ctx context.Context, system, question string) (answer string, short bool, err error) {
	guess := (len(system)+len(question))/4 + 1 // tokens, near enough for Latin and Cyrillic both
	s := m.spent()
	room := min(m.longest, m.most.Tokens-s.Tokens-guess)
	if s.Calls+1 > m.most.Calls || room < m.usual() {
		return "", false, errBudget
	}
	ctx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()
	r, err := m.client.Chat.Completions.New(ctx, openai.ChatCompletionNewParams{
		Model:       m.model,
		Temperature: openai.Float(0.3),
		MaxTokens:   openai.Int(int64(room)),
		Messages:    []openai.ChatCompletionMessageParamUnion{openai.SystemMessage(system), openai.UserMessage(question)},
	})
	if err != nil {
		var api *openai.Error
		if !errors.As(err, &api) || api.StatusCode != http.StatusTooManyRequests { // turned away, it costs nothing
			m.spend(1, guess, 0) // it may have been read all the same
		}
		return "", false, err
	}
	if len(r.Choices) == 0 {
		m.spend(1, guess, 0)
		return "", false, nil
	}
	text := r.Choices[0].Message.Content
	used := int(r.Usage.TotalTokens)
	if used == 0 {
		used = guess + len(text)/4
	}
	m.spend(1, used, int(r.Usage.CompletionTokensDetails.ReasoningTokens))
	m.answers++
	if m.written += int(r.Usage.CompletionTokens); r.Usage.CompletionTokens == 0 {
		m.written += len(text) / 4
	}
	short = r.Choices[0].FinishReason == "length"
	if items, _ := list(text, ""); short && room < m.longest && len(items) == 0 {
		return "", false, errBudget // it was the budget that cut it, and not its length
	}
	return text, short, nil
}

// usual is what is kept of the budget for an answer: twice what they took till now. The whole
// length it may have would end a run long before its budget is spent.
func (m *mind) usual() int {
	n := usual
	if m.answers > 0 {
		n = max(leastKept, 2*m.written/m.answers)
	}
	return min(n, m.longest)
}

// thinking is a thought said aloud, one whose end was cut off too.
var thinking = regexp.MustCompile(`(?s)<think(?:ing)?>.*?(?:</think(?:ing)?>|$)`)

// said is the answer without the thoughts before it.
func said(text string) string { return strings.TrimSpace(thinking.ReplaceAllString(text, "")) }

// nothing is an empty list on a line of its own, whatever is said around it.
var nothing = regexp.MustCompile(`(?m)^\s*(?:\x60{3}(?:json)?\s*)?\[\s*\]\s*(?:\x60{3})?\s*$`)

// parse finds the list the model was asked for, whatever it put around it. An empty list is an
// answer only with nothing written beside it: inside an object cut short there are empty ones too.
func parse(text string) ([]statement, bool) {
	items, ok := list(text, "says")
	good := ok && len(items) == 0
	var out []statement
	for _, x := range items {
		s := statement{rests: numbers(x["lines"]), insteadOf: numbers(x["instead_of"])}
		s.says, _ = x["says"].(string)
		s.says = strings.ToLower(strings.TrimSpace(s.says))
		s.text, _ = x["text"].(string)
		good = good || (knownSays[s.says] || s.says == felt) && s.text != "" || s.says == over
		out = append(out, s)
	}
	return out, good
}

// ending is an old line that is no longer so, since a new one is.
type ending struct {
	old, new int
	was      string // the old line, said as past
}

func parseEndings(text string) ([]ending, bool) {
	items, ok := list(text, "old")
	good := ok && len(items) == 0
	var out []ending
	for _, x := range items {
		o, n := numbers(x["old"]), numbers(x["new"])
		if len(o) != 1 || len(n) == 0 {
			continue
		}
		was, _ := x["was"].(string)
		good = true
		out = append(out, ending{o[0], n[0], was})
	}
	return out, good
}

// list is the first list of objects in the text, as far as it goes: of one cut short, the objects
// that are whole. Key is a word every one of them has.
func list(text, key string) ([]map[string]any, bool) {
	text = said(text)
	for at := 0; ; {
		i := strings.IndexByte(text[at:], '[')
		if i < 0 {
			return nil, nothing.MatchString(text) && !strings.Contains(text, `"`+key+`"`)
		}
		at += i
		var items []map[string]any
		dec := json.NewDecoder(strings.NewReader(text[at:]))
		for _, err := dec.Token(); err == nil && dec.More(); {
			var x map[string]any
			if err = dec.Decode(&x); err == nil && x != nil {
				items = append(items, x)
			}
		}
		if len(items) > 0 {
			return items, true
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

func systemFor(name, voice string) string {
	who := "You are " + name + "."
	if voice != "" {
		who += " You are " + strings.TrimSuffix(voice, ".") + ", and speak of yourself so."
	}
	return who + " The day is over, you are asleep, and what you lived goes through your mind and becomes what you know. " +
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
		e.of = l.kind == seen || s.is(l.about)
		ev = append(ev, e)
		fmt.Fprintf(&b, "%d. %s\n", len(ev), strings.ReplaceAll(e.text, "\n", " "))
		if l.word != "" {
			w := evidence{text: cut(l.word, maxShown), kind: own, rests: e.rests}
			ev = append(ev, w)
			fmt.Fprintf(&b, "%d. %s\n", len(ev), w.text)
		}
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
		b.WriteString("says is one of: what (who you are, and will be tomorrow as well), lived (what happened to you that still matters), felt (what you felt), expect (what you want or mean to do).\n")
	} else {
		b.WriteString("says is one of: what (who or what it is, what it is good for), lived (what was between you that still matters), felt (what you felt about it), toward_me (how they seem to take you, and for whom), expect (what you expect of it or mean to do).\n")
	}
	b.WriteString("lines: the numbers of the one to three lines above that the sentence rests on most. A sentence that rests on none is not wanted.\n" +
		"Only what the lines say. What you said or thought yourself shows only that you said or thought it, not that it is so.\n" +
		"What you felt (calm, warmth, a taste, joy) is felt, and only if you said or thought it yourself: name that line. Where you did not, leave it out. " +
		"Do not add what a place is for, or that something was the first time, when no line says it.\n" +
		"Speak of yourself as in the lines where you said or thought something, as the same man or woman; where they do not show it, choose words that do not either.\n")
	if s.self {
		b.WriteString("What you held, wrote, looked for, wondered at or learned this day is lived, not what. Of the day keep what it was about: whom you were with, what was taught or given to you, what changed.\n" +
			"What somebody takes you for, or says of you, is about them: leave it out. What you said of yourself and were then told was a mistake is not so: leave that out too.\n")
	} else {
		b.WriteString("If they take you for somebody else, that is how they take you, and not who you are.\n")
		if s.person() {
			b.WriteString("Where somebody else only mentions them, keep at most a what that was said of them: do not guess from it how they take you or what they mean to do.\n" +
				"toward_me is how they are to you over all the days you know them, not how one moment went: that one is lived.\n")
		}
	}
	if len(old) > 0 {
		b.WriteString("What you knew stays by itself: do not write it again. When something new makes a line of it untrue (it was broken and is mended), or says it better, put that line's number in instead_of. " +
			"When you say anew what was lived or how they take you, say the old and the new in one, naming the old line in both lines and instead_of.\n" +
			"For a line of expect that is over (you did it, gave it up, it came out otherwise), and for what you took yourself for by mistake, write " + `{"says": "over", "text": "", "lines": [40], "instead_of": [3]}` + ": lines show that it is over, instead_of is the old line.\n")
		if s.self {
			b.WriteString("Who you are does not end with a day. Put a what in the place of a what only to say the same better, keeping all of it that is so.\n")
		}
		if len(old) > maxLines-6 {
			fmt.Fprintf(&b, "There is room for %d more: say several old lines in one, naming them in both lines and instead_of.\n", maxLines-len(old))
		}
	}
	b.WriteString("If nothing new is worth keeping, answer [].")
	return b.String(), ev
}

// whatEnded asks which of the old lines are no longer so, now that the new ones are. It is asked
// by itself: a weak model that writes what is new does not look back at what it ends.
func whatEnded(who string, old, fresh []Line) string {
	var b strings.Builder
	fmt.Fprintf(&b, "What you knew of %s until today:\n", who)
	for i, l := range append(append([]Line(nil), old...), fresh...) {
		if i == len(old) {
			b.WriteString("\nWhat you have learned today:\n")
		}
		how := l.Says + ", " + l.By
		if l.Teller != "" {
			how += " by " + nameOf(l.Teller)
		}
		fmt.Fprintf(&b, "%d. (%s) %s\n", i+1, how, l.Text)
	}
	fmt.Fprintf(&b, "\nWhich of the lines 1 to %d are no longer so, because of a line learned today? "+
		"Such as: a thing was broken and is mended, had one look and has another. "+
		"A line of expect is over when you have done it, gave it up or now mean something else, or when it came out otherwise.\n", len(old))
	b.WriteString("Answer with a JSON array only, an object for each such line, exactly:\n" +
		`{"old": 1, "new": 9, "was": "the old line, in its own language, said as something past"}` + "\n" +
		"old: the number of the line no longer so. new: the number of the line learned today that shows it.\n" +
		"Two lines that can both be true now are both kept: leave them out. Who somebody is, what they do and how they look is so until a line learned today says that it changed. If all are still so, answer [].")
	return b.String()
}
