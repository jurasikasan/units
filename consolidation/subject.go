package consolidation

import (
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mozillazg/go-unidecode"
)

// subject is one somebody, something or somewhere a card is kept of; or the owner itself.
type subject struct {
	self    bool
	sources []string        // as the senses name it, those of one card together
	senses  map[string]bool // the channels it was perceived by
	names   []string        // what it is called: in the sources, by the brain, on its card
	weight  int
	first   int
}

var ssrc = regexp.MustCompile(`^[0-9a-fA-F]{8}$`)

// lasting: a source that will name the same one tomorrow. An RTP SSRC will not.
func lasting(source string) bool {
	return strings.TrimSpace(source) != "" && len(source) <= 512 && !ssrc.MatchString(source)
}

// nameOf is the last segment of a source: urn:body:bruno: is bruno.
func nameOf(source string) string {
	parts := strings.FieldsFunc(source, func(r rune) bool { return r == ':' })
	if len(parts) == 0 {
		return source
	}
	return parts[len(parts)-1]
}

// met is everybody, everything and everywhere perceived in the lines, each source by itself.
func met(ls []line, is map[string]bool) []*subject {
	by := map[string]*subject{}
	var out []*subject
	for _, l := range ls {
		if l.mine || is[l.source] || !lasting(l.source) {
			continue
		}
		s := by[l.source]
		if s == nil {
			s = &subject{sources: []string{l.source}, senses: map[string]bool{}, names: []string{nameOf(l.source)}, first: l.from}
			by[l.source] = s
			out = append(out, s)
		}
		s.weight++
		if l.channel != "" {
			s.senses[l.channel] = true
		}
	}
	return out
}

// order puts first whom most was lived with: what a run cannot afford is then the least of it.
func order(ss []*subject) {
	sort.SliceStable(ss, func(i, j int) bool {
		if ss[i].weight != ss[j].weight {
			return ss[i].weight > ss[j].weight
		}
		return ss[i].first < ss[j].first
	})
}

func (s *subject) is(source string) bool {
	for _, x := range s.sources {
		if x == source {
			return true
		}
	}
	return false
}

// named: the words call the subject by a name of it, in whatever script: nicks are Latin, and
// those who speak of them are not. The last vowel may be another by case. Names of under three
// letters are everywhere.
func (s *subject) named(text string) bool {
	text = latin(text)
	for _, n := range s.names {
		n = latin(n)
		if stem := strings.TrimRight(n, "aeiouy"); len(stem) >= 3 && len(stem) == len(n)-1 {
			n = stem
		}
		if len(n) >= 3 && beginsWord(text, n) {
			return true
		}
	}
	return false
}

func latin(s string) string { return strings.ToLower(unidecode.Unidecode(s)) }

// beginsWord: some word of the text begins so.
func beginsWord(text, with string) bool {
	for at := 0; ; {
		i := strings.Index(text[at:], with)
		if i < 0 {
			return false
		}
		i += at
		if i == 0 || (text[i-1] < 'a' || text[i-1] > 'z') && text[i-1] != '_' {
			return true
		}
		at = i + 1
	}
}

const (
	maxEvidence = 14000 // characters of the journal in one question
	nearBy      = 10 * time.Minute
)

// occurs is the lines where the subject is, each with the one before it and two after: what it
// was an answer to, and what came of it. For the owner it is its own doings, each with the one
// before. They are cut where the question would grow too long; through is the last entry
// covered, and the rest is for the next question.
func (s *subject) occurs(ls []line, end int) (out []line, through int) {
	keep := make([]bool, len(ls))
	after := 2
	if s.self {
		after = 0
	}
	some := false
	for i, l := range ls {
		if s.self {
			if !l.mine {
				continue
			}
		} else if !s.is(l.source) && !s.named(l.text) {
			continue
		}
		some = true
		for j := max(0, i-1); j <= min(len(ls)-1, i+after); j++ {
			if gap := ls[j].at.Sub(l.at); gap.Abs() <= nearBy {
				keep[j] = true
			}
		}
	}
	if !some {
		return nil, end
	}
	size := 0
	for i, l := range ls {
		if !keep[i] {
			continue
		}
		n := min(utf8.RuneCountInString(l.text), maxShown) + 8
		if size+n > maxEvidence && len(out) > 0 {
			// Whole entries only: the next question begins after the last one covered.
			through = out[len(out)-1].to
			for len(out) > 1 && l.from <= through {
				out = out[:len(out)-1]
				through = out[len(out)-1].to
			}
			return out, through
		}
		size += n
		out = append(out, l)
	}
	return out, end
}
