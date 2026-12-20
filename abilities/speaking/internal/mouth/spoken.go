package mouth

import (
	"strings"
	"unicode"
)

// sentence is a span of the say's text, in runes.
type sentence struct {
	text       string
	start, end int
}

// sentencesFrom cuts r from rune from on after . ! ? … when whitespace
// follows, keeping each sentence's place in the text so spoken can be cut from
// it, and returns the sentences it found and where the uncut rest starts. Text that may still
// grow (final false) is cut only where an end is followed by whitespace: an end
// at the very end of the text so far may be "3." of "3.14" or the first dot of
// "...". With final true the rest is a sentence too.
func sentencesFrom(r []rune, from int, final bool) ([]sentence, int) {
	var out []sentence
	start := from
	flush := func(end int) {
		s := strings.TrimSpace(string(r[start:end]))
		if s != "" {
			// start of the trimmed text within r
			lead := 0
			for start+lead < end && unicode.IsSpace(r[start+lead]) {
				lead++
			}
			out = append(out, sentence{text: s, start: start + lead, end: end})
		}
		start = end
	}
	for i := from; i < len(r); i++ {
		if !strings.ContainsRune(".!?…", r[i]) {
			continue
		}
		if i+1 < len(r) && unicode.IsSpace(r[i+1]) || final && i+1 == len(r) {
			flush(i + 1)
		}
	}
	if final {
		flush(len(r))
	}
	return out, start
}

// credited tracks how far into the text the audio went.
type credited struct {
	text string
	upTo int // runes of text fully played
}

// partial credits a sentence cut after f of its total frames, in proportion
// to its runes.
func (c *credited) partial(sn sentence, f, total int) {
	if total == 0 {
		return
	}
	c.upTo = sn.start + (sn.end-sn.start)*f/total
}

// spoken is the text up to upTo, cut at a word boundary: a word more than half
// played counts as spoken, a word less than that does not.
func (c *credited) spoken() string {
	r := []rune(c.text)
	pos := c.upTo
	if pos >= len(r) {
		return c.text
	}
	if pos <= 0 {
		return ""
	}
	ws := pos
	for ws > 0 && !unicode.IsSpace(r[ws-1]) {
		ws--
	}
	we := pos
	for we < len(r) && !unicode.IsSpace(r[we]) {
		we++
	}
	if ws < pos && (pos-ws)*2 > we-ws {
		pos = we
	} else {
		pos = ws
	}
	return strings.TrimRightFunc(string(r[:pos]), unicode.IsSpace)
}
