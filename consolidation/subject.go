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
	calls   []string        // those of the names that are nobody else's: words that say one are of it
	card    string          // its card's id, if it has one
	now     stretchOfDay    // what is gone through now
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

const places = "urn:space:"

// ofPlace: a place, or a part of one. space says so by the source (its CONTRACT §3).
func ofPlace(source string) bool { return strings.HasPrefix(source, places) }

// placeOf is the place a source is part of: a door, a counter, a hum cannot be taken elsewhere, and
// is how the place looks and sounds. Any other source is itself.
func placeOf(source string) string {
	if !ofPlace(source) {
		return source
	}
	name, part, _ := strings.Cut(source[len(places):], ":")
	if name == "" || part == "" {
		return source
	}
	return places + name + ":"
}

// gather lays what is part of a place to the place, but for a part with a card of its own.
func gather(ls []line, cards []Card) {
	leads := map[string]string{}
	for _, c := range cards {
		for _, m := range c.Marks {
			leads[m.Value] = c.ID
		}
	}
	for i := range ls {
		p := placeOf(ls[i].source)
		if own := leads[ls[i].source]; own == "" || own == leads[p] {
			ls[i].about = p
		}
	}
}

// met is everybody, everything and everywhere perceived in the lines, each source by itself.
func met(ls []line, is map[string]bool) []*subject {
	by := map[string]*subject{}
	var out []*subject
	itself := map[string]bool{}
	for _, l := range ls {
		itself[l.source] = true
	}
	for _, l := range ls {
		if l.mine || is[l.source] || !lasting(l.source) {
			continue
		}
		s := by[l.about]
		if s == nil {
			s = &subject{sources: []string{l.about}, senses: map[string]bool{}, names: []string{nameOf(l.about)}, first: l.from}
			by[l.about] = s
			out = append(out, s)
		}
		if !itself[l.about] && !s.is(l.source) {
			// A place with no exits is told by its parts alone: by them it is to be recalled.
			s.sources = append(s.sources, l.source)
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
// those who speak of them are not. The last vowel may be another by case: of mira are Мира and
// Миру, and not мир. Names of under three letters are everywhere.
func (s *subject) named(text string) bool {
	text = latin(text)
	for _, n := range s.calls {
		n = latin(n)
		if stem := strings.TrimRight(n, "aeiouy"); len(stem) >= 3 && len(stem) == len(n)-1 {
			if anyWord(text, stem, func(end string) bool {
				return end != "" && len(end) <= 4 && strings.ContainsRune("aeiouy", rune(end[0]))
			}) {
				return true
			}
		} else if len(n) >= 3 && anyWord(text, n, func(string) bool { return true }) {
			return true
		}
	}
	return false
}

// stretchOfDay is what tells the lines learned now from those known before, and who was there.
type stretchOfDay struct {
	journal string
	since   int             // the last entry before it
	there   bool            // the subject itself was perceived
	passing map[string]bool // statements that rest on a mention alone
}

// person: somebody, as far as the source tells: no place, no thing, and not the owner.
func (s *subject) person() bool {
	return !s.self && !s.place() && (len(s.sources) == 0 || !strings.HasPrefix(s.sources[0], "urn:thing:"))
}

// ofNow: a card's line that was learned in what is gone through now.
func (s *subject) ofNow(l Line) bool {
	for _, x := range l.RestsOn {
		if x.Journal != s.now.journal || x.From <= s.now.since {
			return false
		}
	}
	return len(l.RestsOn) > 0
}

func (s *subject) place() bool { return !s.self && len(s.sources) > 0 && ofPlace(s.sources[0]) }

// in: the line is of the subject, or names it. How a place looks names nobody: a door is called
// by where it leads. So a place is named by what somebody says, and not by the way one went.
func (s *subject) in(l line) bool {
	if s.is(l.about) {
		return true
	}
	return s.named(l.put) || !ofPlace(l.source) && (!s.place() || l.kind != seen) && s.named(l.words)
}

// callOut leaves each of the subjects the names that it alone bears. Where two are called Anna,
// words of an Anna show of neither which: each keeps what it was perceived in itself. Others are
// the names borne by nobody among them.
func callOut(ss []*subject, others ...string) {
	borne := map[string]int{}
	for _, n := range others {
		borne[latin(n)]++
	}
	for _, s := range ss {
		mine := map[string]bool{}
		for _, n := range s.names {
			if n = latin(n); !mine[n] {
				mine[n] = true
				borne[n]++
			}
		}
	}
	for _, s := range ss {
		s.calls = nil
		for _, n := range s.names {
			if borne[latin(n)] == 1 {
				s.calls = append(s.calls, n)
			}
		}
	}
}

func latin(s string) string { return strings.ToLower(unidecode.Unidecode(s)) }

// anyWord: some word of the text begins so, and ends as it may.
func anyWord(text, with string, ends func(string) bool) bool {
	letter := func(b byte) bool { return b >= 'a' && b <= 'z' }
	for at := 0; ; {
		i := strings.Index(text[at:], with)
		if i < 0 {
			return false
		}
		i += at
		at = i + 1
		if i > 0 && (letter(text[i-1]) || text[i-1] == '_') {
			continue
		}
		end := i + len(with)
		for end < len(text) && letter(text[end]) {
			end++
		}
		if ends(text[i+len(with) : end]) {
			return true
		}
	}
}

const (
	maxEvidence = 14000 // characters of the journal in one question
	maxPiece    = 3500  // and in one that is asked when that gave nothing readable
	nearBy      = 10 * time.Minute
)

// occurs is the lines where the subject is, each with the one before it and two after: what it
// was an answer to, and what came of it. For the owner it is its own doings and what was perceived
// with no source, each with the one before, and with what was said to it right after: there it is
// put right. They are cut where the question would be over most characters; through is the last
// entry covered, and the rest is for the next question.
func (s *subject) occurs(ls []line, end, most int) (out []line, through int) {
	keep := make([]bool, len(ls))
	after := 2
	if s.self {
		after = 0
	}
	some := false
	for i, l := range ls {
		if s.self {
			if !l.mine && l.source != "" {
				continue // of somebody; what is of nobody that can be named happened to the owner
			}
		} else if !s.in(l) {
			continue
		}
		some = true
		after := after
		if s.self && i+1 < len(ls) && ls[i+1].kind == told {
			after = 1
		}
		for j := max(0, i-1); j <= min(len(ls)-1, i+after); j++ {
			if s.place() && ofPlace(ls[j].source) && !s.is(ls[j].about) {
				continue // how the next place looks, seen on coming out into it
			}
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
		n := shown(l)
		if size+n > most && len(out) > 0 {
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

func shown(l line) int {
	n := min(utf8.RuneCountInString(l.text), maxShown) + 8
	if l.word != "" {
		n += min(utf8.RuneCountInString(l.word), maxShown) + 8
	}
	return n
}

func sizeOf(ls []line) (n int) {
	for _, l := range ls {
		n += shown(l)
	}
	return n
}
