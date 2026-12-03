package call

import (
	"strconv"
	"strings"

	"github.com/emiago/sipgo/sip"
)

// FarReason is what the far end's Reason headers (RFC 3326) said about why a
// call ended: the Q.850 cause a carrier maps from ISDN/SS7, and the SIP one.
// A zero cause means that protocol was not given (CONTRACT §3, revision 6).
type FarReason struct {
	Q850Cause int
	Q850Text  string
	SIPCause  int
	SIPText   string
}

// empty reports whether no protocol phone reports was given.
func (r FarReason) empty() bool { return r.Q850Cause == 0 && r.SIPCause == 0 }

// fields are the ended event's data for r: only what was given.
func (r FarReason) fields(data map[string]any) {
	if r.Q850Cause != 0 {
		data["q850_cause"] = r.Q850Cause
		if r.Q850Text != "" {
			data["q850_text"] = r.Q850Text
		}
	}
	if r.SIPCause != 0 {
		data["sip_reason_cause"] = r.SIPCause
		if r.SIPText != "" {
			data["sip_reason_text"] = r.SIPText
		}
	}
}

// farReasonOf reads every Reason header of a request or response. A header
// may hold several comma-separated values; the first value per protocol wins
// (RFC 3326 allows one per protocol). Protocols other than SIP and Q.850 and
// values without a numeric cause are ignored.
func farReasonOf(msg sip.Message) FarReason {
	var r FarReason
	for _, h := range msg.GetHeaders("Reason") {
		for _, v := range splitOutsideQuotes(h.Value(), ',') {
			proto, cause, text, ok := parseReasonValue(v)
			if !ok {
				continue
			}
			switch strings.ToUpper(proto) {
			case "Q.850":
				if r.Q850Cause == 0 {
					r.Q850Cause, r.Q850Text = cause, text
				}
			case "SIP":
				if r.SIPCause == 0 {
					r.SIPCause, r.SIPText = cause, text
				}
			}
		}
	}
	return r
}

// parseReasonValue reads one reason-value: protocol *(";" param), where the
// params of interest are cause=<int> and text=<quoted-string>.
func parseReasonValue(v string) (proto string, cause int, text string, ok bool) {
	parts := splitOutsideQuotes(v, ';')
	proto = strings.TrimSpace(parts[0])
	if proto == "" {
		return "", 0, "", false
	}
	for _, p := range parts[1:] {
		k, val, found := strings.Cut(p, "=")
		if !found {
			continue
		}
		val = strings.TrimSpace(val)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "cause":
			n, err := strconv.Atoi(val)
			if err != nil || n <= 0 {
				return "", 0, "", false
			}
			cause = n
		case "text":
			text = unquote(val)
		}
	}
	return proto, cause, text, cause > 0
}

// unquote strips a quoted-string's quotes and its backslash escapes; a bare
// token is returned as it is.
func unquote(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	s = s[1 : len(s)-1]
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// splitOutsideQuotes splits s on sep where sep is not inside a quoted string.
func splitOutsideQuotes(s string, sep byte) []string {
	var out []string
	start, quoted := 0, false
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && quoted:
			i++
		case s[i] == '"':
			quoted = !quoted
		case s[i] == sep && !quoted:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}
