package call

// Routes (CONTRACT §4): a name a driver dials by, digits that go in front of
// the number, set in env (SIP_ROUTES) for the phone's life. A route's call
// goes to SIP_TRUNK. The digits are never on an event, a tool's answer, an
// error or a log line: drivers and readers know routes by name. A call that
// must go elsewhere names its host in dial (§4.3).

import (
	"fmt"
	"log"
	"net/netip"
	"regexp"
	"strings"
)

// RouteNameMax is the longest route name, in characters.
const RouteNameMax = 32

var (
	routeName   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
	routeDigits = regexp.MustCompile(`^[0-9*#]+$`)
)

// ParseRoutes reads SIP_ROUTES: comma-separated name:digits, a name of 1 to
// 32 letters, digits, _ and -, digits of 0-9 * #, each name once. Empty is
// no routes. Anything else is an error: a phone that would dial a route
// without its digits must not start.
func ParseRoutes(v string) (map[string]string, error) {
	routes := map[string]string{}
	for _, item := range strings.Split(v, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		name, digits, ok := strings.Cut(item, ":")
		name, digits = strings.TrimSpace(name), strings.TrimSpace(digits)
		if !ok || !routeName.MatchString(name) || !routeDigits.MatchString(digits) {
			return nil, fmt.Errorf("SIP_ROUTES: %q is not name:digits (name of 1-32 of A-Z a-z 0-9 _ -, digits of 0-9 * #)", name)
		}
		if _, dup := routes[name]; dup {
			return nil, fmt.Errorf("SIP_ROUTES: route %q twice", name)
		}
		routes[name] = digits
	}
	return routes, nil
}

// ParsePrefixes reads a comma list of CIDRs, a bare IP standing for itself
// alone (/32, /128): SIP_INBOUND_ALLOW. Empty is none.
// An entry that is neither is an error, the variable's name in it: a pool
// phone cannot read must stop it at start, not let it widen or narrow.
func ParsePrefixes(variable, v string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, item := range strings.Split(v, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if strings.Contains(item, "/") {
			p, err := netip.ParsePrefix(item)
			if err != nil {
				return nil, fmt.Errorf("%s: %q is not an IP or a CIDR", variable, item)
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(item)
		if err != nil || a.Zone() != "" {
			return nil, fmt.Errorf("%s: %q is not an IP or a CIDR", variable, item)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

// inPrefixes says whether ip is in one of ps. An IPv4 address written as
// IPv6 (::ffff:a.b.c.d) is the IPv4 one.
func inPrefixes(ps []netip.Prefix, ip netip.Addr) bool {
	ip = ip.Unmap()
	for _, p := range ps {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// logf logs a line about the call. A routed call's digits, and a direct
// call's number and host, stay off it: where they appear (an error quoting
// the Request-URI), the route's name, [to] or [host] stands in brackets.
func (c *Call) logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	for _, s := range c.scrub {
		if s[0] != "" {
			msg = strings.ReplaceAll(msg, s[0], s[1])
		}
	}
	log.Printf("[call %s] %s", c.ID, msg)
}
