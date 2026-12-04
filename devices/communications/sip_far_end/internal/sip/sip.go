// Package sip reads SIP messages and the audio of their SDP, as far as a
// replayed call needs them.
package sip

import (
	"bytes"
	"net/netip"
	"strconv"
	"strings"
)

// message is one SIP request or response as far as a record needs it.
type Message struct {
	Method  string // a request's method; empty for a response
	Status  int    // a response's status code; 0 for a request
	Phrase  string // a response's reason phrase
	Headers map[string][]string
	Body    []byte
}

var compact = map[string]string{
	"i": "call-id", "v": "via", "f": "from", "t": "to", "m": "contact",
	"c": "content-type", "l": "content-length", "k": "supported",
}

// parseSIP reads a UDP payload as SIP; ok is false when it is not SIP.
func Parse(p []byte) (Message, bool) {
	head, body, found := bytes.Cut(p, []byte("\r\n\r\n"))
	if !found {
		head, body, _ = bytes.Cut(p, []byte("\n\n"))
	}
	lines := strings.Split(strings.ReplaceAll(string(head), "\r\n", "\n"), "\n")
	if len(lines) == 0 {
		return Message{}, false
	}
	var m Message
	first := strings.Fields(lines[0])
	switch {
	case len(first) >= 2 && first[0] == "SIP/2.0":
		code, err := strconv.Atoi(first[1])
		if err != nil || code < 100 || code > 699 {
			return Message{}, false
		}
		m.Status = code
		m.Phrase = strings.Join(first[2:], " ")
	case len(first) == 3 && first[2] == "SIP/2.0":
		m.Method = first[0]
	default:
		return Message{}, false
	}
	m.Headers = map[string][]string{}
	var last string
	for _, l := range lines[1:] {
		if l == "" {
			continue
		}
		if (l[0] == ' ' || l[0] == '\t') && last != "" {
			v := m.Headers[last]
			v[len(v)-1] += " " + strings.TrimSpace(l)
			continue
		}
		name, value, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		name = strings.ToLower(strings.TrimSpace(name))
		if long, ok := compact[name]; ok {
			name = long
		}
		m.Headers[name] = append(m.Headers[name], strings.TrimSpace(value))
		last = name
	}
	m.Body = body
	if n, err := strconv.Atoi(m.Header("content-length")); err == nil && n >= 0 && n <= len(body) {
		m.Body = body[:n]
	}
	return m, true
}

func (m Message) Header(name string) string {
	if v := m.Headers[name]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// cseq returns the CSeq number and method.
func (m Message) CSeq() (int, string) {
	f := strings.Fields(m.Header("cseq"))
	if len(f) != 2 {
		return -1, ""
	}
	n, err := strconv.Atoi(f[0])
	if err != nil {
		return -1, ""
	}
	return n, strings.ToUpper(f[1])
}

func (m Message) ToTag() string {
	for _, p := range strings.Split(m.Header("to"), ";")[1:] {
		if k, v, ok := strings.Cut(strings.TrimSpace(p), "="); ok && strings.EqualFold(k, "tag") {
			return v
		}
	}
	return ""
}

func (m Message) HasSDP() bool {
	return strings.HasPrefix(strings.ToLower(m.Header("content-type")), "application/sdp") && len(bytes.TrimSpace(m.Body)) > 0
}

// sdp is the audio of a session description as far as a replay needs it.
type SDP struct {
	Addr    netip.AddrPort // where the audio is to be sent
	Formats []string       // payload types of m=audio, in order
	Attrs   []string       // rtpmap, fmtp and ptime lines of those formats, without "a="
}

func ParseSDP(body []byte) (SDP, bool) {
	var out SDP
	var conn netip.Addr
	var port uint16
	inAudio, seenAudio := false, false
	for _, l := range strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n") {
		l = strings.TrimSpace(l)
		if len(l) < 2 || l[1] != '=' {
			continue
		}
		k, v := l[0], l[2:]
		switch k {
		case 'm':
			f := strings.Fields(v)
			inAudio = len(f) >= 4 && f[0] == "audio" && !seenAudio
			if inAudio {
				seenAudio = true
				p, err := strconv.Atoi(f[1])
				if err == nil && p > 0 && p < 65536 {
					port = uint16(p)
				}
				out.Formats = f[3:]
			}
		case 'c':
			f := strings.Fields(v)
			if len(f) == 3 && (!seenAudio || inAudio) {
				if a, err := netip.ParseAddr(f[2]); err == nil {
					conn = a
				}
			}
		case 'a':
			if !inAudio {
				continue
			}
			name, _, _ := strings.Cut(v, ":")
			switch name {
			case "rtpmap", "fmtp":
				fmtID, _, _ := strings.Cut(strings.TrimPrefix(v, name+":"), " ")
				for _, f := range out.Formats {
					if f == fmtID {
						out.Attrs = append(out.Attrs, v)
					}
				}
			case "ptime":
				out.Attrs = append(out.Attrs, v)
			}
		}
	}
	if !seenAudio {
		return SDP{}, false
	}
	if conn.IsValid() {
		out.Addr = netip.AddrPortFrom(conn, port)
	}
	return out, true
}
