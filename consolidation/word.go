package consolidation

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// An act's arguments are names (a thing, a way out, somebody) and words. By its names one knows what
// was done. Its words are the owner's own, whatever they were put in: that it said them is so, and
// no more. The journal does not tell one from the other, so their shape does.

const unsaid = "…" // stands where the owner's words were

// isName: one piece of plain ASCII with no stop at its end. One bare word of Latin letters cannot be
// told from a name, and counts as one: it says nothing of anybody.
func isName(s string) bool {
	for _, r := range s {
		if r <= ' ' || r > '~' {
			return false
		}
	}
	return s == "" || !strings.ContainsRune(".!?,;", rune(s[len(s)-1]))
}

// oneLine is how words are compared: whoever keeps them may fold their lines and drop the last stop.
func oneLine(s string) string {
	return strings.TrimRight(strings.Join(strings.Fields(s), " "), ".")
}

// eachString goes through a JSON value and puts in place of each string what f makes of it.
func eachString(v any, f func(string) string) any {
	switch v := v.(type) {
	case string:
		return f(v)
	case []any:
		for i := range v {
			v[i] = eachString(v[i], f)
		}
	case map[string]any:
		for k := range v {
			v[k] = eachString(v[k], f)
		}
	}
	return v
}

// inJSON does so to a JSON text, which stays as it was written where f changes nothing. False: it
// is no JSON.
func inJSON(text []byte, f func(string) string) (string, bool) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.UseNumber()
	if dec.Decode(&v) != nil || dec.More() {
		return "", false
	}
	changed := false
	v = eachString(v, func(s string) string {
		to := f(s)
		changed = changed || to != s
		return to
	})
	var b bytes.Buffer
	if !changed {
		_ = json.Compact(&b, text)
		return b.String(), true
	}
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSpace(b.String()), true
}

// putIn parts a call's arguments: as they are with its words left out, and the words.
func putIn(args json.RawMessage) (names string, words []string) {
	names, _ = inJSON(args, func(s string) string {
		if isName(s) {
			return s
		}
		if strings.TrimSpace(s) != "" {
			words = append(words, s)
		}
		return unsaid
	})
	if names == "null" || names == "{}" {
		names = ""
	}
	slices.Sort(words) // the arguments of a call have no order
	return names, words
}

func quote(words []string) string {
	var q []string
	for _, w := range words {
		q = append(q, fmt.Sprintf("%q", w))
	}
	return strings.Join(q, ", ")
}

// remember keeps what the owner's calls said in words, and where first: read again later, on a page
// or off a phone, they are its words still.
func (r *reader) remember(entries []Entry) {
	for _, e := range entries {
		if e.Kind != "create" || e.Sender != r.subject {
			continue
		}
		for _, b := range e.Content {
			if b.Type != "tool_call" {
				continue
			}
			_, words := putIn(b.Args)
			for _, w := range words {
				w = oneLine(w)
				if at, ok := r.words[w]; strings.Contains(w, " ") && (!ok || e.Seq < at) {
					r.words[w] = e.Seq
				}
			}
		}
	}
}

// without leaves out of a text what the owner itself has said: now, in the act it answers, a part
// of it too; and again, which it had said before the entry seq.
func (r *reader) without(text string, now []string, seq int) (rest string, again []string) {
	longest := func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) } // a page before a phrase of it
	var mine []string
	for _, w := range now {
		if w = oneLine(w); w != "" {
			mine = append(mine, w)
		}
	}
	slices.SortFunc(mine, longest)
	out := func(s string) string {
		one := strings.Join(strings.Fields(s), " ")
		was := one
		for _, w := range mine {
			if strings.Contains(one, " ") && strings.Contains(w, oneLine(one)) {
				return unsaid // the part of a phrase that went out
			}
			one = strings.ReplaceAll(one, w, unsaid)
		}
		var before []string
		for w, at := range r.words {
			if at < seq && strings.Contains(one, w) {
				before = append(before, w)
			}
		}
		slices.SortFunc(before, longest)
		for _, w := range before {
			if strings.Contains(one, w) {
				one = strings.ReplaceAll(one, w, unsaid)
				again = append(again, w)
			}
		}
		if one == was {
			return s
		}
		return one
	}
	if rest, ok := inJSON([]byte(text), out); ok {
		return rest, again
	}
	return out(text), again
}
