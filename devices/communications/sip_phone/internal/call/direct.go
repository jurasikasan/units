package call

import (
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
)

// A dial that names its host (CONTRACT §2.1, §4.3, revision 16) goes there
// and nowhere else: no route, no pool, no SIP_TRUNK, and none of the trunk's
// credentials. The phone is a device: it tries what it is told; who may tell
// it is decided before dial, not by the phone.

const (
	// CodeBadDestination: host, port or transport that phone cannot dial,
	// or host together with route.
	CodeBadDestination = "bad_destination"
	// CodeBadLabel: a label that is not 1 to 32 of A-Z a-z 0-9 _ -.
	CodeBadLabel = "bad_label"

	// DefaultSIPPort is dial's port when it names a host and no port.
	DefaultSIPPort = 5060
	// directToMax caps a direct to: prefix, separator and number.
	directToMax = 64
)

// directTo is a direct call's to: the Request-URI's user as the caller built
// it, digits with * and #, a + in front if the supplier wants one.
var directTo = regexp.MustCompile(`^\+?[0-9*#]+$`)

// direct is where a dial that names a host goes, its Request-URI's
// host:port.
type direct struct {
	host string // the IP as it goes on the wire
	dest string // host:port, IPv6 in brackets
}

// directOf checks a dial's destination. ok is false for a dial without host,
// which goes as before (route, else SIP_TRUNK); port and transport without a
// host are an error then, as is host with route.
func directOf(req DialRequest) (d direct, ok bool, err error) {
	if req.Host == "" {
		if req.Port != 0 || req.Transport != "" {
			return d, false, &Error{CodeBadDestination, "port and transport go with host; without host the call goes to the route or the trunk"}
		}
		return d, false, nil
	}
	if req.Route != "" {
		return d, false, &Error{CodeBadDestination, "host and route together: name one of them, where the call goes"}
	}
	a, perr := netip.ParseAddr(req.Host)
	if perr != nil || a.Zone() != "" {
		return d, false, &Error{CodeBadDestination, "host is an IP address, IPv4 or IPv6, no name"}
	}
	port := req.Port
	if port == 0 {
		port = DefaultSIPPort
	}
	if port < 1 || port > 65535 {
		return d, false, &Error{CodeBadDestination, fmt.Sprintf("port %d: from 1 to 65535", req.Port)}
	}
	if req.Transport != "" && req.Transport != "udp" {
		return d, false, &Error{CodeBadDestination, fmt.Sprintf("transport %q: only udp in this revision", req.Transport)}
	}
	if len(req.To) > directToMax || !directTo.MatchString(req.To) {
		// The number is the caller's secret as a route's digits are: not in
		// the error.
		return d, false, &Error{CodeInvalidNumber, fmt.Sprintf("to with host is 1 to %d of 0-9 * #, a + in front allowed", directToMax)}
	}
	a = a.Unmap()
	return direct{host: a.String(), dest: net.JoinHostPort(a.String(), strconv.Itoa(port))}, true, nil
}
