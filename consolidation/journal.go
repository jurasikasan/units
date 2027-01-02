package consolidation

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Entry is an entry of a thread, as units/threads gives it: what is read of it here.
type Entry struct {
	Seq      int     `json:"seq"`
	Sender   string  `json:"sender"`
	Kind     string  `json:"kind"`
	At       string  `json:"at"`
	Content  []Block `json:"content"`
	Occurred *struct {
		Start string `json:"start"`
	} `json:"occurred"`
}

// Block is a content block of an entry.
type Block struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Args    json.RawMessage `json:"args"`
	CallID  string          `json:"call_id"`
	IsError bool            `json:"is_error"`
	Schema  string          `json:"schema"`
	Data    json.RawMessage `json:"data"`
}

// kind is what a line of the journal is evidence of.
type kind int

const (
	seen kind = iota // perceived, or done
	told             // said by somebody
	own              // said or thought by the owner: proves that it said so, no more
)

// line is one thing lived: a percept, a thought, a phrase or an act.
type line struct {
	from, to int // the entries it is of
	at       time.Time
	kind     kind
	mine     bool   // the owner's own doing, word or thought
	channel  string // "" when the entry does not tell
	source   string // whom or what it is of, as the senses name it
	about    string // the source whose card it goes to: a place's, for what is part of a place
	label    string // as the brain called that source
	text     string
	words    string // the text with no label: what in it may name somebody
	put      string // what the owner's act says in words: they too may name somebody
	word     string // what of it is the owner's own word, whatever the rest is
}

const (
	perceptSchema = "urn:units:brain:percept:1"
	maxShown      = 400 // characters of one line shown to the model
)

// channels are the ones whose sender in the journal is known without being told: the brain
// derives it from the channel's name.
var channels = []string{"hearing", "sight", "smell", "taste", "touch", "proprioception", "interoception", "recollection", "body"}

// reader turns entries into lines.
type reader struct {
	subject string            // whose entries are the owner's own
	is      map[string]bool   // the sources by which the owner perceives itself
	senders map[string]string // sender -> channel
	words   map[string]int    // what its acts said in words, and the entry that first did
}

func newReader(subject string, is []string, senders map[string]string) *reader {
	r := &reader{subject: subject, is: map[string]bool{}, senders: map[string]string{}, words: map[string]int{}}
	for _, c := range channels {
		r.senders[uuid.NewSHA1(uuid.NameSpaceURL, []byte("urn:units:brain:channel:"+c)).String()] = c
	}
	for c, s := range senders {
		r.senders[strings.ToLower(s)] = c
	}
	for _, s := range is {
		r.is[s] = true
	}
	return r
}

// plain is the brain's own line: [14:03:07.120 hearing, bruno] "…", perhaps after what it overlapped.
var plain = regexp.MustCompile(`\[\d\d:\d\d:\d\d\.\d{3} ([a-z0-9][a-z0-9_-]*)(?:, [^\]]*)?\] `)

// read turns entries, in their order, into lines. What recollection brought is left out: it is
// memory's own, and would make a card the evidence for itself. So is a state told again in the
// same words; but a place come back to is told by its own line again, for what happened there.
func (r *reader) read(entries []Entry) []line {
	r.remember(entries)
	var out []line
	calls := map[string]int{}    // a call's id -> its line
	put := map[string][]string{} // and its words
	last := map[string]string{}
	here := "" // the place it is in
	for _, e := range entries {
		if e.Kind != "create" {
			continue
		}
		base := line{from: e.Seq, to: e.Seq, at: when(e)}
		if e.Sender == r.subject {
			for _, b := range e.Content {
				l := base
				l.mine = true
				switch b.Type {
				case "text":
					l.kind, l.text = own, "you thought: "+b.Text
				case "tool_call":
					if b.Name == "skip_turn" || b.Name == "look_around" {
						continue // what a look shows comes as percepts
					}
					put[b.ID] = call(&l, b)
					calls[b.ID] = len(out)
				case "tool_result":
					i, ok := calls[b.CallID]
					if !ok {
						continue
					}
					r.answer(&out[i], b, put[b.CallID], e.Seq)
					continue
				default:
					continue
				}
				if strings.TrimSpace(b.Text) != "" || b.Type == "tool_call" {
					l.words = l.text
					out = append(out, l)
				}
			}
			continue
		}
		l := base
		l.channel = r.senders[strings.ToLower(e.Sender)]
		var words []string
		for _, b := range e.Content {
			switch {
			case b.Type == "text":
				words = append(words, b.Text)
			case b.Type == "data" && b.Schema == perceptSchema:
				var d struct{ Sender, Source string }
				_ = json.Unmarshal(b.Data, &d)
				l.label, l.source = d.Sender, d.Source
			}
		}
		l.text = strings.TrimSpace(strings.Join(words, " "))
		if l.text == "" {
			continue
		}
		what := l.text
		if m := plain.FindStringSubmatchIndex(l.text); m != nil {
			if l.channel == "" {
				l.channel = l.text[m[2]:m[3]]
			}
			what = l.text[m[1]:]
		} else if i := strings.Index(l.text, l.label+": "); l.label != "" && i >= 0 {
			what = l.text[i+len(l.label):]
		} else if i := strings.Index(l.text, l.label); l.label != "" && i >= 0 {
			what = l.text[i+len(l.label):]
		}
		l.words = what
		if l.channel == "recollection" {
			continue
		}
		// What a place sounds like comes to the ear as words, and is quoted like them: only its
		// source tells it from somebody who speaks.
		speech := (l.channel == "hearing" || l.channel == "") && quoted(what) && !ofPlace(l.source)
		switch {
		case r.is[l.source]: // its own voice heard, its own body seen
			l.mine = true
			if speech {
				l.kind = own
			}
		case speech:
			l.kind = told
		}
		if !speech && l.source != "" {
			key := l.channel + " " + l.source
			back := ofPlace(l.source) && placeOf(l.source) == l.source && l.source != here
			if back {
				here = l.source
			}
			if last[key] == what && !back {
				continue
			}
			last[key] = what
		}
		if !speech { // a page of its own seen, its own state
			var again []string
			if l.text, again = r.without(l.text, nil, e.Seq); len(again) > 0 {
				l.word = saidBefore + quote(again)
			}
		}
		l.about = l.source
		out = append(out, l)
	}
	return out
}

func when(e Entry) time.Time {
	s := e.At
	if e.Occurred != nil {
		s = e.Occurred.Start
	}
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// quoted: the brain quotes what was said, and nothing else that comes by ear.
func quoted(what string) bool {
	what = strings.TrimSpace(what)
	return strings.HasSuffix(what, `"`) && strings.Count(what, `"`) >= 2
}

const saidBefore = "you said before, and it came back to you: "

// call is the line of an act, and the words put in it. Speaking, which the brain's contract knows by
// name too, is its words and nothing else; of any other act that it was done is seen.
func call(l *line, b Block) []string {
	names, words := putIn(b.Args)
	l.put = strings.Join(words, " ")
	if b.Name == "speak_aloud" {
		var a struct{ Text string }
		if json.Unmarshal(b.Args, &a) == nil && a.Text != "" {
			l.kind, l.text = own, fmt.Sprintf("you said: %q", a.Text)
			return words
		}
	}
	l.text = strings.TrimSpace("you did " + b.Name + " " + names)
	if len(words) > 0 {
		l.word = "you said by " + b.Name + ": " + quote(words)
	}
	return words
}

// answer joins an act's answer to its line; the line then rests on both entries. What in it is the
// owner's own words, told back or read again, is no answer.
func (r *reader) answer(l *line, b Block, put []string, seq int) {
	text, again := r.without(b.Text, put, l.from)
	text = strings.Join(strings.Fields(text), " ")
	switch {
	case b.IsError:
		no := " (it did not work: " + cut(text, 200) + ")"
		l.text += no
		if l.word != "" {
			l.word += no
		}
	case l.kind != own && text != "":
		l.text += ": " + cut(text, 200)
	}
	if len(again) > 0 && l.kind != own {
		if l.word != "" {
			l.word += "; "
		}
		l.word += saidBefore + quote(again)
	}
	if seq == l.to+1 {
		l.to = seq
	}
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}

// settled is how many of the entries can be gone through: an act whose answer is not in yet, at
// the very end, waits with what came after it.
func settled(entries []Entry) int {
	open := map[string]int{}
	for i, e := range entries {
		for _, b := range e.Content {
			switch b.Type {
			case "tool_call":
				open[b.ID] = i
			case "tool_result":
				delete(open, b.CallID)
			}
		}
	}
	n := len(entries)
	for _, i := range open {
		if len(entries)-i <= 8 && i < n {
			n = i
		}
	}
	return n
}
