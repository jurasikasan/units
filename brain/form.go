package brain

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // the image has no zone files of its own

	"github.com/ncruces/go-strftime"
)

// How a percept is written to the model — its time zone, its day, its words —
// belongs to whoever makes the brain (CONTRACT §2.3, "The form of a line").
// With neither a zone nor a form a line is `[21:00:12.500 hearing, bard] …`,
// in UTC.

// FormSpec is a spec's form: how a time is written (strftime), and a line's
// template by channel, "*" for every channel not named.
type FormSpec struct {
	Time     string                 `json:"time"`
	Channels map[string]ChannelForm `json:"channels"`
}

// ChannelForm is a channel's two templates: a percept whose sender is known,
// and one whose is not. One left out is "*"'s, and without that today's line.
type ChannelForm struct {
	WithSender    string `json:"with_sender,omitempty"`
	WithoutSender string `json:"without_sender,omitempty"`
}

// The pieces a template is made of.
const (
	pieceTime   = "{time}"
	pieceSense  = "{sense}"
	pieceSender = "{sender}"
	pieceWhat   = "{what}"
)

// Form is a FormSpec read. nil is today's line.
type Form struct {
	time  string
	lines map[formKey][]string // a template's pieces: placeholders and what stands between
	heads []formHead           // what each template writes before {what}
	at    string               // what time writes, as a pattern
}

type formHead struct {
	pieces  []string
	channel string
}

type formKey struct {
	channel string
	sender  bool
}

var placeholder = regexp.MustCompile(`\{[^{}]*\}`)

// BuildForm reads a form, or refuses it; nil stays nil.
func BuildForm(s *FormSpec) (*Form, error) {
	if s == nil {
		return nil, nil
	}
	timeHead, err := timePattern(s.Time)
	if err != nil {
		return nil, err
	}
	if len(s.Channels) == 0 {
		return nil, errors.New(`channels: none named, nor "*"`)
	}
	f := &Form{time: s.Time, at: timeHead, lines: map[formKey][]string{}}
	for channel, c := range s.Channels {
		if strings.TrimSpace(channel) == "" {
			return nil, errors.New("channels: one has no name")
		}
		if c.WithSender == "" && c.WithoutSender == "" {
			return nil, fmt.Errorf("%s: neither with_sender nor without_sender", channel)
		}
		for key, template := range map[formKey]string{{channel, true}: c.WithSender, {channel, false}: c.WithoutSender} {
			if template == "" {
				continue
			}
			pieces, err := templatePieces(template, key.sender)
			if err != nil {
				return nil, fmt.Errorf("%s: %q: %w", channel, template, err)
			}
			f.lines[key] = pieces
			f.heads = append(f.heads, formHead{pieces, channel})
		}
	}
	return f, nil
}

// templatePieces cuts a template into its placeholders and what stands
// between them. Its rules keep the head — all before {what} — something a
// thought's copy of it can be known by.
func templatePieces(template string, sender bool) ([]string, error) {
	if strings.ContainsAny(template, "\r\n") {
		return nil, errors.New("a line has no line break")
	}
	var pieces []string
	at := 0
	literal := func(s string) error {
		if strings.ContainsAny(s, "{}") {
			return errors.New("a brace that is no placeholder")
		}
		if s != "" {
			pieces = append(pieces, s)
		}
		return nil
	}
	for _, loc := range placeholder.FindAllStringIndex(template, -1) {
		if err := literal(template[at:loc[0]]); err != nil {
			return nil, err
		}
		if loc[0] == at && at > 0 {
			return nil, errors.New("two placeholders with nothing between them")
		}
		p := template[loc[0]:loc[1]]
		switch p {
		case pieceTime, pieceSense, pieceWhat:
		case pieceSender:
			if !sender {
				return nil, errors.New("{sender} in without_sender")
			}
		default:
			return nil, fmt.Errorf("%s is not {time}, {sense}, {sender} or {what}", p)
		}
		pieces = append(pieces, p)
		at = loc[1]
	}
	if err := literal(template[at:]); err != nil {
		return nil, err
	}
	what, timed := 0, false
	for _, p := range pieces {
		switch p {
		case pieceWhat:
			what++
		case pieceTime:
			timed = true
		}
	}
	if what != 1 || pieces[len(pieces)-1] != pieceWhat {
		return nil, errors.New("{what} stands once, at the end")
	}
	if !timed {
		return nil, errors.New("no {time} before {what}")
	}
	return pieces, nil
}

// directives are strftime's a time may be written with, and what each writes.
var directives = map[string]string{
	"Y": `\d{4}`, "y": `\d{2}`, "m": num2, "d": num2, "e": num2, "j": `\d{1,3}`,
	"H": num2, "I": num2, "k": num2, "l": num2, "M": num2, "S": num2, "L": `\d{3}`,
	"p": `[AP]M`, "P": `[ap]m`, "A": `[A-Za-z]+`, "a": `[A-Za-z]+`, "B": `[A-Za-z]+`, "b": `[A-Za-z]+`,
	"u": `\d`, "V": num2, "z": `[+-]\d{4}`, ":z": `[+-]\d{2}:\d{2}`, "Z": `(?:[A-Za-z]+|[+-]\d{2,4})`,
	"F": `\d{4}-\d{2}-\d{2}`, "T": `\d{2}:\d{2}:\d{2}`, "R": `\d{2}:\d{2}`,
	"-m": num2, "-d": num2, "-j": `\d{1,3}`, "-H": num2, "-I": num2, "-M": num2, "-S": num2,
}

const num2 = ` ?\d{1,2}`

// timePattern is what a strftime format writes, as a pattern, or why the
// format is refused.
func timePattern(format string) (string, error) {
	var b strings.Builder
	written := false
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			if format[i] == '\n' || format[i] == '\r' {
				return "", errors.New("time: a line has no line break")
			}
			j := i
			for j < len(format) && format[j] != '%' && format[j] != '\n' && format[j] != '\r' {
				j++
			}
			b.WriteString(regexp.QuoteMeta(format[i:j]))
			i = j - 1
			continue
		}
		i++
		if i < len(format) && format[i] == '%' {
			b.WriteString("%")
			continue
		}
		start := i
		if i < len(format) && (format[i] == '-' || format[i] == ':') {
			i++
		}
		if i >= len(format) {
			return "", fmt.Errorf("time: %q ends in the middle of a directive", format)
		}
		p, ok := directives[format[start:i+1]]
		if !ok {
			return "", fmt.Errorf("time: %q: %%%s is not a directive taken here", format, format[start:i+1])
		}
		b.WriteString(p)
		written = true
	}
	if !written {
		return "", fmt.Errorf("time: %q writes no time", format)
	}
	return b.String(), nil
}

// headPattern is what a template writes before {what}, at the start of a
// line, whatever case a model copies it in. labels are the senders it may name.
func headPattern(pieces []string, channel, timeHead string, labels []string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString(`(?i)^[ \t]*`)
	head, end := pieces[:len(pieces)-1], `[ \t]*`
	for i, p := range head {
		switch p {
		case pieceTime:
			b.WriteString(timeHead)
		case pieceSense:
			if channel == "*" {
				b.WriteString(`\S+?`)
			} else {
				b.WriteString(regexp.QuoteMeta(channel))
			}
		case pieceSender:
			// A label may be several words ("sign 2"), and a space may end it:
			// the longest known one first.
			b.WriteString(`(?:`)
			known := append([]string(nil), labels...)
			sort.Slice(known, func(i, j int) bool { return len(known[i]) > len(known[j]) })
			for _, l := range known {
				b.WriteString(regexp.QuoteMeta(l) + `|`)
			}
			b.WriteString(`(?:voice|source) \d+|.+?)`)
		default:
			// The space after a mark ("bard: ") may be the line's end, when a
			// head was copied alone; but it is asked for: a sender's whole
			// name (urn:space:shop:bolvan:) has the mark in it.
			if trimmed := strings.TrimRight(p, " \t"); i == len(head)-1 && trimmed != "" && trimmed != p {
				p, end = trimmed, `(?:[ \t]+|$)`
			}
			b.WriteString(regexp.QuoteMeta(p))
		}
	}
	b.WriteString(end)
	return regexp.MustCompile(b.String())
}

// Line is a percept in words for the model and for memory, in the zone loc
// (nil: UTC) and the form f. Without a form:
// [21:00:12.500 sight] a person in the corridor — perception time, the
// channel, the sender within it when the sense names one (its Label:
// [21:00:12.500 hearing, voice 1], [21:00:12.500 hearing, bard]), what was
// perceived (What). What it overlapped (While) stands before the line,
// whatever the form.
func (f *Form) Line(p Percept, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	at := p.Started.In(loc)
	while := ""
	if p.While != "" {
		while = p.While + " "
	}
	pieces := f.pieces(p.Channel, p.Label != "")
	if pieces == nil {
		from := ""
		if p.Label != "" {
			from = ", " + p.Label
		}
		return while + "[" + at.Format("15:04:05.000") + " " + p.Channel + from + "] " + What(p)
	}
	// Written piece by piece, so a placeholder in somebody's words stays words.
	var b strings.Builder
	b.WriteString(while)
	for _, piece := range pieces {
		switch piece {
		case pieceTime:
			b.WriteString(strftime.Format(f.time, at))
		case pieceSense:
			b.WriteString(p.Channel)
		case pieceSender:
			b.WriteString(p.Label)
		case pieceWhat:
			b.WriteString(What(p))
		default:
			b.WriteString(piece)
		}
	}
	return b.String()
}

// pieces is the template of a channel's line, "*"'s when it has none of its
// own; nil: today's line.
func (f *Form) pieces(channel string, sender bool) []string {
	if f == nil {
		return nil
	}
	if p, ok := f.lines[formKey{channel, sender}]; ok {
		return p
	}
	return f.lines[formKey{"*", sender}]
}

// What is what was perceived, in words. Words that came as speech (MRCP's
// input_type) are quoted, as said; text read in a scene follows as read: "…";
// a recognition with no words is what it tells (Told: "dtmf: 12#").
func What(p Percept) string {
	var what []string
	if p.Text != "" {
		if p.InputType == "speech" {
			what = append(what, `"`+p.Text+`"`)
		} else {
			what = append(what, p.Text)
		}
	}
	if p.Read != "" {
		what = append(what, `read: "`+p.Read+`"`)
	}
	if len(what) == 0 && p.Told != "" {
		what = append(what, p.Told)
	}
	if len(what) == 0 {
		w := "(no words"
		if p.Cause != "" && p.Cause != "success" {
			w += ": " + p.Cause
		}
		what = append(what, w+")")
	}
	return strings.Join(what, "; ")
}

// stampHead is a line's head without a form: [21:00:12.500 sight, bard].
var stampHead = regexp.MustCompile(`^[ \t]*\[\d{2}:\d{2}:\d{2}\.\d{3} [^\]\n]*\][ \t]*`)

// StripStamps takes a percept's line head off the start of each line of a
// thought, as many as there are, and says how many: a model copies the
// shape of the lines it is shown, and its thought must not pass for a
// percept when it is recalled (CONTRACT §2.4). Heads of the form, and those
// of a line without one: memory may hold such lines from before. labels are
// the senders the brain knows.
func (f *Form) StripStamps(thought string, labels ...string) (string, int) {
	heads := []*regexp.Regexp{stampHead}
	if f != nil {
		for _, h := range f.heads {
			heads = append(heads, headPattern(h.pieces, h.channel, f.at, labels))
		}
	}
	n := 0
	lines := strings.Split(thought, "\n")
	for i, l := range lines {
		for {
			// The longest: "at {time} you " also begins "at {time} you hear tom: ".
			end := -1
			for _, head := range heads {
				if loc := head.FindStringIndex(l); loc != nil {
					end = max(end, loc[1])
				}
			}
			if end < 0 {
				break
			}
			l = l[end:]
			n++
		}
		lines[i] = l
	}
	if n == 0 {
		return thought, 0
	}
	return strings.TrimSpace(strings.Join(lines, "\n")), n
}

// LoadZone reads a time zone, an IANA name; "" is nil, UTC. "Local" is the
// zone of the machine the brain runs on, not of a place, and is refused.
func LoadZone(name string) (*time.Location, error) {
	if name == "" {
		return nil, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil || name == "Local" {
		return nil, fmt.Errorf("%w: timezone %q is not an IANA name, like Europe/Kyiv", ErrSpec, name)
	}
	return loc, nil
}

// promptIn is the system prompt of a brain in the zone loc: the unit's own
// (DefaultPrompt, after a self or not) says the times are UTC, and names the
// zone when there is one. A prompt somebody brought is left as it is.
func promptIn(prompt string, loc *time.Location) string {
	self, own := strings.CutSuffix(prompt, DefaultPrompt)
	if loc == nil || !own {
		return prompt
	}
	return self + strings.Replace(DefaultPrompt, "(UTC)", "("+loc.String()+")", 1)
}
