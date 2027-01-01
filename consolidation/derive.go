package consolidation

import (
	"slices"
	"strings"
	"unicode"
)

// evidence is what a model may name as what a statement rests on: a line of the journal, or a
// line the card had.
type evidence struct {
	text   string
	kind   kind
	teller string
	rests  []Stretch
	old    int  // the card's line it is, from 1; 0 for the journal's
	of     bool // it is of the subject itself, and no mere mention
}

// statement is one thing the model wrote, before it is known what it is worth.
type statement struct {
	says, text string
	rests      []int // evidence, from 1
	insteadOf  []int
}

// learned derives how a statement was learned from what it rests on. It is as sure as the least
// sure of it, but for the owner's own words beside somebody's: who asks, and is answered, was told.
func learned(says string, on []evidence) (by, teller string) {
	votes, best := map[string]int{}, 0
	said, mine := false, false
	for _, e := range on {
		switch e.kind {
		case told:
			said = true
			votes[e.teller]++
			if votes[e.teller] >= best { // of two as often, the later: an answer comes after its question
				best, teller = votes[e.teller], e.teller
			}
		case own:
			mine = true
		}
	}
	switch {
	case said:
		return "told", teller
	case mine, says == "toward_me", says == "expect": // what one makes of somebody is never seen
		return "guessed", ""
	}
	return "seen", ""
}

const (
	maxLines  = 16 // memory's bounds, CONTRACT §1 there
	maxText   = 500
	maxRests  = 64
	maxMadeOf = 64
	maxPlans  = 4 // lines of expect on a card
	maxToward = 4 // of toward_me
	maxSelf   = 6 // of who the owner is, on its own card
	maxSelves = 2 // and of these in one going through
)

// Tally counts what became of what the model wrote.
type Tally struct {
	Written     int `json:"written"`      // new lines put on cards
	Replaced    int `json:"replaced"`     // old lines a new one stands in place of
	Malformed   int `json:"malformed"`    // no such `says`, or no words
	Unfounded   int `json:"unfounded"`    // named nothing it rests on
	Repeated    int `json:"repeated"`     // said what the card says already
	ToldOfSelf  int `json:"told_of_self"` // somebody's words of the owner, on the owner's own card
	NoRoom      int `json:"no_room"`      // the card was full
	GuessesGone int `json:"guesses_gone"` // old guesses that gave their place on a full card
	Unfelt      int `json:"unfelt"`       // a feeling the owner never spoke of
	Past        int `json:"past"`         // old lines said as past since
	Outranked   int `json:"outranked"`    // old lines a less sure one was to replace, and did not
	Held        int `json:"held"`         // old lines of who or what it is that something else was to replace, and did not
	PlansGone   int `json:"plans_gone"`   // old plans and hopes that gave their place to newer ones
	Passing     int `json:"passing"`      // guesses of somebody who was not there, from a mention of them
	OfTheDay    int `json:"of_the_day"`   // said as who the owner is, and written as lived
}

// rewrite makes a card's next lines out of the last and what the model wrote. An old line stays
// unless a new one is put in its place that is at least as sure: what was seen does not become
// hearsay, nor what was told a guess.
func rewrite(old []Line, ev []evidence, ss []statement, of *subject, t *Tally) []Line {
	gone := map[int]bool{}
	have := map[string]bool{}
	of.now.passing = map[string]bool{}
	selves, today := 0, 0
	for _, l := range old {
		have[plainWords(l.Text)] = true
		if of.self && l.Says == "what" {
			selves++
			if of.ofNow(l) {
				today++
			}
		}
	}
	var fresh []Line
	var stands []bool // whether the fresh line stands in place of an old one
	for _, s := range ss {
		text := cut(strings.Join(strings.Fields(s.text), " "), maxText-1)
		if s.says == over {
			text = over
		}
		if text == "" || !knownSays[s.says] && s.says != felt && s.says != over {
			t.Malformed++
			continue
		}
		var on []evidence
		var rests []Stretch
		fromJournal, mention := false, of.person()
		for _, n := range s.rests {
			if n < 1 || n > len(ev) {
				continue
			}
			on = append(on, ev[n-1])
			rests = append(rests, ev[n-1].rests...)
			if ev[n-1].old == 0 {
				fromJournal = true
				mention = mention && !ev[n-1].of && ev[n-1].kind != seen
			}
		}
		if len(on) == 0 {
			t.Unfounded++
			continue
		}
		by, teller := learned(s.says, on)
		// What the owner says to somebody who is there is no mention.
		mention = mention && fromJournal && (by == "told" || !of.now.there)
		if s.says == over {
			for _, n := range s.insteadOf {
				if n < 1 || n > len(old) || gone[n] {
					continue
				}
				o := old[n-1]
				slip := o.Says == "what" && o.By == "guessed" && of.ofNow(o)
				switch {
				case !fromJournal || mention || o.Says != "expect" && !slip:
					t.Held++
				case sure[by] < sure[o.By]:
					t.Outranked++
				default:
					gone[n] = true
					t.Replaced++
					if slip && of.self {
						selves--
						today--
					}
				}
			}
			continue
		}
		if mention && !of.now.there && s.says != felt && s.says != "what" && (by == "guessed" || s.says != "lived") {
			t.Passing++
			continue
		}
		if s.says == felt {
			// Nothing but the owner's own word shows what it felt.
			if !slices.ContainsFunc(on, func(e evidence) bool { return e.kind == own }) {
				t.Unfelt++
				continue
			}
			s.says, by, teller = "lived", "guessed", ""
		}
		if of.self && by == "told" {
			t.ToldOfSelf++ // it is on the card of who said it, as said by them
			continue
		}
		var instead []int
		for _, n := range s.insteadOf {
			switch {
			case n < 1 || n > len(old) || gone[n]:
			case gives(old[n-1], s.says, text, slices.Contains(s.rests, n), mention, of) != whole:
				t.Held++ // it may yet be said as past
			case sure[by] >= sure[old[n-1].By]:
				instead = append(instead, n)
			default:
				t.Outranked++
			}
		}
		if have[plainWords(text)] || (!fromJournal && len(instead) == 0) {
			t.Repeated++
			continue
		}
		have[plainWords(text)] = true
		of.now.passing[text] = mention
		for _, n := range instead {
			gone[n] = true
			t.Replaced++
			if of.self && old[n-1].Says == "what" {
				selves--
				if of.ofNow(old[n-1]) {
					today--
				}
			}
		}
		if of.self && s.says == "what" {
			// Who one is will be so tomorrow: of the many things a day says so, two at most are.
			if selves >= maxSelf || today >= maxSelves && len(instead) == 0 {
				s.says = "lived"
				t.OfTheDay++
			} else {
				selves++
				today++
			}
		}
		fresh = append(fresh, Line{Says: s.says, Text: text, By: by, Teller: teller, RestsOn: join(rests, maxRests)})
		stands = append(stands, len(instead) > 0)
	}
	if len(fresh) == 0 && len(gone) == 0 {
		return old
	}
	var kept []Line
	for i, l := range old {
		if !gone[i+1] {
			kept = append(kept, l)
		}
	}
	// Plans and hopes do not pile up: the oldest give their place, the guessed before the told.
	// The newest lines of a kind stand first on a card.
	plans := 0
	for _, l := range slices.Concat(fresh, kept) {
		if l.Says == "expect" {
			plans++
		}
	}
	for _, guessed := range []bool{true, false} {
		for i := len(kept) - 1; i >= 0 && plans > maxPlans; i-- {
			if kept[i].Says == "expect" && (kept[i].By == "guessed") == guessed {
				kept = slices.Delete(kept, i, i+1)
				plans--
				t.PlansGone++
			}
		}
	}
	// How somebody is to one is gathered over days: what was first and what is last stay.
	toward := 0
	for _, l := range slices.Concat(fresh, kept) {
		if l.Says == "toward_me" {
			toward++
		}
	}
	for i := 0; i < len(kept) && toward > maxToward; i++ {
		if kept[i].Says == "toward_me" {
			kept = slices.Delete(kept, i, i+1)
			toward--
			i--
			t.GuessesGone++
		}
	}
	// On a full card guesses do, how they take one and who they are the last; who the owner is, never.
	last := map[string]int{"toward_me": 1, "what": 2}
	for turn := range 3 {
		for i := len(kept) - 1; i >= 0 && len(fresh)+len(kept) > maxLines; i-- {
			if kept[i].By == "guessed" && last[kept[i].Says] == turn && (turn < 2 || !of.self) {
				kept = slices.Delete(kept, i, i+1)
				t.GuessesGone++
			}
		}
	}
	for i := len(fresh) - 1; i >= 0 && len(fresh)+len(kept) > maxLines; i-- {
		if !stands[i] {
			fresh = append(fresh[:i], fresh[i+1:]...)
			t.NoRoom++
		}
	}
	t.Written += len(fresh)
	// Who or what it is comes first, then the newest: a long card is told from its beginning.
	var out []Line
	for _, what := range []bool{true, false} {
		for _, ls := range [][]Line{fresh, kept} {
			for _, l := range ls {
				if (l.Says == "what") == what {
					out = append(out, l)
				}
			}
		}
	}
	return out
}

// felt is what a model may say of a statement and memory does not know: it is written as lived.
const felt = "felt"

// over is what a model may say of an old line, with what shows it: a plan that is no more, or what
// one took oneself for by mistake this very day.
const over = "over"

// How an old line yields to a new one: not at all, by being said as past, or whole.
const (
	not = iota
	past
	whole
)

// gives tells how an old line yields to a new one that is to stand in its place, whichever is the
// surer. Both: the new one rests on the old, and so says the two in one. Mention: it was only
// said of somebody, by somebody else.
func gives(o Line, says, text string, both, mention bool, of *subject) int {
	switch o.Says {
	case "what":
		switch {
		case says != "what":
			return not
		case anew(o, says, text, of), of.self && of.ofNow(o):
			return whole
		}
		return past
	case "lived":
		if both && !mention {
			return whole
		}
		return not
	case "toward_me":
		// One moment does not end what was gathered over days.
		switch {
		case mention:
			return not
		case both && says == "toward_me" && shared(o.Text, text, of) > 0:
			return whole
		case o.By == "told":
			return past
		}
		return not
	}
	if mention {
		return not
	}
	return whole
}

// anew: a statement says the same as an old line of who or what it is, in other words: it is of
// the same kind and keeps something of its words, and on the owner's own card half of them.
// Nothing else takes such a line off: who somebody is does not end in a day.
func anew(old Line, says, text string, of *subject) bool {
	if says != "what" {
		return false
	}
	part := shared(old.Text, text, of)
	return part > 0 && (!of.self || part >= 0.5)
}

// shared is how much of the old words the new have, names apart.
func shared(old, text string, of *subject) float64 {
	names, now := stems(strings.Join(of.names, " ")), stems(text)
	all, kept := 0, 0
	for w := range stems(old) {
		if names[w] {
			continue
		}
		all++
		if now[w] {
			kept++
		}
	}
	if all == 0 {
		return 0
	}
	return float64(kept) / float64(all)
}

// stems is the words of four letters or more by their first four, so that cases are one.
func stems(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(latin(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len(w) >= 4 {
			out[w[:4]] = true
		}
	}
	return out
}

// part tells a card's lines that can cease to be so from those of today. What was lived stays
// lived whatever comes after, and of who the owner is nobody is asked.
func part(was, now []Line, self bool) (old, fresh []Line) {
	had := map[string]bool{}
	for _, l := range was {
		had[l.Text] = true
	}
	for _, l := range now {
		switch {
		case !had[l.Text]:
			fresh = append(fresh, l)
		case l.Says != "lived" && (!self || l.Says != "what"):
			old = append(old, l)
		}
	}
	return old, fresh
}

// end takes off a card the old lines that are no longer so. What was seen, and is told to have
// changed, is not taken away by hearsay: it stays seen, and is said as past. So is what somebody
// was, when what they are now is said in no word of it; and a line that does not say what they
// are ends nothing of it. A guess ends guesses.
func end(now, old, fresh []Line, es []ending, of *subject, t *Tally) []Line {
	gone, was := map[string]bool{}, map[string]string{}
	for _, e := range es {
		n := e.new - len(old)
		if e.old < 1 || e.old > len(old) || n < 1 || n > len(fresh) {
			continue
		}
		o, by := old[e.old-1], fresh[n-1].By
		yields := gives(o, fresh[n-1].Says, fresh[n-1].Text, false, of.now.passing[fresh[n-1].Text], of)
		said := cut(strings.Join(strings.Fields(e.was), " "), maxText-1)
		switch {
		case gone[o.Text] || was[o.Text] != "":
		case yields == not:
			t.Held++
		case sure[by] >= sure[o.By] && yields == whole:
			gone[o.Text] = true
			t.Replaced++
		case (by == "told" || sure[by] >= sure[o.By]) && said != "" && plainWords(said) != plainWords(o.Text):
			was[o.Text] = said
			t.Past++
		default:
			t.Outranked++
		}
	}
	var out []Line
	for _, l := range now {
		if gone[l.Text] {
			continue
		}
		if said := was[l.Text]; said != "" {
			l.Text = said
		}
		out = append(out, l)
	}
	return out
}

var sure = map[string]int{"guessed": 0, "told": 1, "seen": 2}

var knownSays = map[string]bool{"what": true, "lived": true, "toward_me": true, "expect": true}

func plainWords(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}
