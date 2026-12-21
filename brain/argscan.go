package brain

import (
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// textScanner reads a tool call's arguments as the model writes them — a
// JSON object a few characters at a time — and gives the string value of
// its top-level "text" as it grows (UNIT-243): what speak_aloud is to say,
// handed on before the model has finished writing it. Only the top level is
// read; values of other keys are skipped whole, nested or not.
//
// It gives up (Failed) when the arguments are not an object, or "text" is
// not a string: the call is then done whole at the end, as before. Keys that
// come after "text" are noted (Late): they go into the call as written, not
// into the sound.
type textScanner struct {
	state int
	// depth and inStr/esc skip a value that is not text's.
	depth int
	inStr bool
	esc   bool
	key   strings.Builder // the key being read
	cur   string          // the key whose value is next
	// in text's string: an escape under way, its \u digits, a high
	// surrogate waiting for its low one, raw bytes of a rune not yet whole.
	tEsc    bool
	hex     []byte
	high    rune
	pending []byte

	started, done, failed bool
	late                  []string
	out                   strings.Builder // text given and not yet taken
}

const (
	scanStart    = iota // before '{'
	scanKeyOrEnd        // after '{' or ',': a key, or '}'
	scanKey             // inside a key's string
	scanColon           // after a key
	scanValue           // before a value
	scanSkip            // inside a value that is not text's
	scanText            // inside text's string
	scanComma           // after a value: ',' or '}'
	scanEnd             // after the closing '}'
)

// Feed reads the next fragment and gives the text it completed, if any.
func (s *textScanner) Feed(frag string) string {
	for i := 0; i < len(frag) && !s.failed; i++ {
		s.step(frag[i])
	}
	t := s.out.String()
	s.out.Reset()
	return t
}

// Started: the text's string has begun. Done: it has ended. Failed: the
// arguments are not what can be read early.
func (s *textScanner) Started() bool { return s.started }
func (s *textScanner) Done() bool    { return s.done }
func (s *textScanner) Failed() bool  { return s.failed }

// Late is the keys that came after text.
func (s *textScanner) Late() []string { return s.late }

func space(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func (s *textScanner) step(c byte) {
	switch s.state {
	case scanStart:
		if space(c) {
			return
		}
		if c != '{' {
			s.failed = true
			return
		}
		s.state = scanKeyOrEnd
	case scanKeyOrEnd:
		switch {
		case space(c):
		case c == '"':
			s.key.Reset()
			s.state = scanKey
		case c == '}':
			s.state = scanEnd
		default:
			s.failed = true
		}
	case scanKey:
		// keys are read plainly: an escape in a key makes it no "text"
		switch {
		case s.esc:
			s.esc = false
			s.key.WriteByte('\\')
			s.key.WriteByte(c)
		case c == '\\':
			s.esc = true
		case c == '"':
			s.cur = s.key.String()
			if s.done || (s.started && s.cur == "text") {
				s.late = append(s.late, s.cur)
			}
			s.state = scanColon
		default:
			s.key.WriteByte(c)
		}
	case scanColon:
		switch {
		case space(c):
		case c == ':':
			s.state = scanValue
		default:
			s.failed = true
		}
	case scanValue:
		switch {
		case space(c):
		case s.cur == "text" && !s.started:
			if c != '"' {
				s.failed = true // text that is not a string: not read early
				return
			}
			s.started = true
			s.state = scanText
		default:
			s.depth, s.inStr, s.esc = 0, false, false
			s.state = scanSkip
			s.skip(c)
		}
	case scanSkip:
		s.skip(c)
	case scanText:
		s.text(c)
	case scanComma:
		switch {
		case space(c):
		case c == ',':
			s.state = scanKeyOrEnd
		case c == '}':
			s.state = scanEnd
		default:
			s.failed = true
		}
	case scanEnd:
	}
}

// skip reads a value that is not text's, to its end.
func (s *textScanner) skip(c byte) {
	if s.inStr {
		switch {
		case s.esc:
			s.esc = false
		case c == '\\':
			s.esc = true
		case c == '"':
			s.inStr = false
			if s.depth == 0 {
				s.state = scanComma
			}
		}
		return
	}
	switch c {
	case '"':
		s.inStr = true
	case '{', '[':
		s.depth++
	case '}', ']':
		if s.depth == 0 { // the object's own end, after a bare value
			s.state = scanEnd
			return
		}
		s.depth--
		if s.depth == 0 {
			s.state = scanComma
		}
	case ',':
		if s.depth == 0 {
			s.state = scanKeyOrEnd
		}
	}
}

// text reads one byte of text's string.
func (s *textScanner) text(c byte) {
	switch {
	case s.hex != nil:
		s.hex = append(s.hex, c)
		if len(s.hex) < 4 {
			return
		}
		v, err := strconv.ParseUint(string(s.hex), 16, 32)
		s.hex = nil
		if err != nil {
			s.failed = true
			return
		}
		s.rune(rune(v))
	case s.tEsc:
		s.tEsc = false
		switch c {
		case 'u':
			s.hex = []byte{}
			return
		case 'n':
			s.rune('\n')
		case 't':
			s.rune('\t')
		case 'r':
			s.rune('\r')
		case 'b':
			s.rune('\b')
		case 'f':
			s.rune('\f')
		case '"', '\\', '/':
			s.rune(rune(c))
		default:
			s.failed = true
		}
	case c == '\\':
		s.tEsc = true
	case c == '"':
		s.flushHigh()
		s.done = true
		s.state = scanComma
	default:
		s.flushHigh()
		s.pending = append(s.pending, c)
		if utf8.FullRune(s.pending) {
			s.out.Write(s.pending)
			s.pending = s.pending[:0]
		}
	}
}

// rune writes an escaped rune, pairing surrogates.
func (s *textScanner) rune(r rune) {
	switch {
	case s.high != 0 && utf16.IsSurrogate(r) && r >= 0xDC00:
		s.out.WriteRune(utf16.DecodeRune(s.high, r))
		s.high = 0
	case utf16.IsSurrogate(r) && r < 0xDC00:
		s.flushHigh()
		s.high = r
	default:
		s.flushHigh()
		s.out.WriteRune(r)
	}
}

// flushHigh writes a high surrogate that no low one followed, as JSON
// decoders do: the replacement character.
func (s *textScanner) flushHigh() {
	if s.high != 0 {
		s.out.WriteRune(utf8.RuneError)
		s.high = 0
	}
}
