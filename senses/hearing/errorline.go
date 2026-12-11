package hearing

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// maxErrorLine is the most an event's error says, in characters.
const maxErrorLine = 200

var bearerRe = regexp.MustCompile(`(?i)bearer\s+\S+`)

// errorLine is err as an event's error: one line of at most maxErrorLine
// characters, with each secret (an engine's key) and any bearer value
// blanked, so an engine that echoes a request never puts its key on the
// stream.
func errorLine(err error, secrets ...string) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	for _, k := range secrets {
		if k != "" {
			s = strings.ReplaceAll(s, k, "***")
		}
	}
	s = bearerRe.ReplaceAllString(s, "Bearer ***")
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxErrorLine {
		r := []rune(s)
		s = string(r[:maxErrorLine-1]) + "…"
	}
	return s
}
