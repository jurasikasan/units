package cut

import (
	"bytes"
	"net/netip"
	"strconv"
	"strings"
)

// sipMsg is what cutting by call needs of a SIP message, and nothing more.
type sipMsg struct {
	method     string // a request's
	status     int    // a response's
	callID     string
	from, to   string // the header values as sent
	toTag      bool
	cseqMethod string
	media      []netip.AddrPort // the SDP's media addresses, port 0 left out
}

var compact = map[string]string{"i": "call-id", "f": "from", "t": "to"}

func parseSIP(b []byte) (sipMsg, bool) {
	var m sipMsg
	head, body := b, []byte(nil)
	if i := bytes.Index(b, []byte("\r\n\r\n")); i >= 0 {
		head, body = b[:i], b[i+4:]
	} else if i := bytes.Index(b, []byte("\n\n")); i >= 0 {
		head, body = b[:i], b[i+2:]
	}
	lines := strings.Split(strings.ReplaceAll(string(head), "\r\n", "\n"), "\n")
	first := strings.Fields(lines[0])
	switch {
	case len(first) >= 2 && first[0] == "SIP/2.0":
		n, err := strconv.Atoi(first[1])
		if err != nil || n < 100 || n > 699 {
			return m, false
		}
		m.status = n
	case len(first) == 3 && first[2] == "SIP/2.0":
		m.method = first[0]
	default:
		return m, false
	}
	for _, l := range lines[1:] {
		name, value, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		name = strings.ToLower(strings.TrimSpace(name))
		if long, ok := compact[name]; ok {
			name = long
		}
		value = strings.TrimSpace(value)
		switch name {
		case "call-id":
			m.callID = value
		case "from":
			m.from = value
		case "to":
			m.to = value
			m.toTag = strings.Contains(strings.ToLower(value), ";tag=")
		case "cseq":
			if f := strings.Fields(value); len(f) == 2 {
				m.cseqMethod = strings.ToUpper(f[1])
			}
		}
	}
	if m.callID == "" {
		return m, false
	}
	m.media = sdpMedia(body)
	return m, true
}

// sdpMedia reads the address and port of every m= line of an SDP body: the
// media-level c= where there is one, else the session's.
func sdpMedia(body []byte) []netip.AddrPort {
	var out []netip.AddrPort
	var session, cur netip.Addr
	var ports []uint16
	inMedia := false
	flush := func() {
		addr := cur
		if !addr.IsValid() {
			addr = session
		}
		for _, p := range ports {
			if addr.IsValid() && p != 0 {
				out = append(out, netip.AddrPortFrom(addr, p))
			}
		}
		ports, cur = nil, netip.Addr{}
	}
	for _, l := range strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n") {
		switch {
		case strings.HasPrefix(l, "c="):
			f := strings.Fields(l[2:])
			if len(f) < 3 || f[1] != "IP4" {
				continue
			}
			a, err := netip.ParseAddr(strings.SplitN(f[2], "/", 2)[0])
			if err != nil {
				continue
			}
			if inMedia {
				cur = a
			} else {
				session = a
			}
		case strings.HasPrefix(l, "m="):
			flush()
			inMedia = true
			if f := strings.Fields(l[2:]); len(f) >= 2 {
				if p, err := strconv.ParseUint(strings.SplitN(f[1], "/", 2)[0], 10, 16); err == nil {
					ports = []uint16{uint16(p)}
				}
			}
		}
	}
	flush()
	return out
}

// uri is the address in a From or To header: inside <>, else up to the first
// parameter.
func uri(header string) string {
	if i := strings.IndexByte(header, '<'); i >= 0 {
		if j := strings.IndexByte(header[i:], '>'); j > 0 {
			return header[i+1 : i+j]
		}
	}
	if i := strings.IndexByte(header, ';'); i >= 0 {
		header = header[:i]
	}
	return strings.TrimSpace(header)
}
