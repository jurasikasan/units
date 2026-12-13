package call

// Routes (CONTRACT §4, §4.1): a name a driver dials by, digits that go in
// front of the number. The env's (SIP_ROUTES) are fixed for the phone's
// life; a driver's (set_route) live in memory until removed or the phone
// stops. The digits are never on an event, a tool's answer, an error or a
// log line: drivers and readers know routes by name.
//
// A driver's route may name the host its calls go to instead of SIP_TRUNK's
// (CONTRACT §4.2), on the trunk's port, within the pool the deployment
// allows (SIP_ROUTE_HOSTS). The pool, not the driver, is the control: a
// leaked driver access must not make the phone dial anywhere else.

import (
	"fmt"
	"log"
	"net"
	"net/netip"
	"regexp"
	"strings"
)

// route is a driver's route: its digits and, when set, the host its calls
// go to instead of SIP_TRUNK's.
type route struct {
	digits string
	host   netip.Addr // zero: SIP_TRUNK's host
}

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
// alone (/32, /128): SIP_ROUTE_HOSTS and SIP_INBOUND_ALLOW. Empty is none.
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

// trunkHost is SIP_TRUNK's host when it is an IP; zero otherwise.
func (m *Manager) trunkHost() netip.Addr {
	h := m.cfg.Trunk
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	a, err := netip.ParseAddr(h)
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap()
}

// SetRoute sets a driver's route, or replaces the one it set before under
// the same name, host and all; replaced says which. A name of the env's is
// fixed_route; a name, digits or host outside the rules is bad_route; a host
// outside SIP_ROUTE_HOSTS is host_not_allowed (an empty pool allows none;
// SIP_TRUNK's own host needs no listing in one that is not). A refusal sets
// nothing. Calls already dialled keep what they were dialled with.
func (m *Manager) SetRoute(name, digits, host string) (replaced bool, err error) {
	if !routeName.MatchString(name) {
		return false, &Error{CodeBadRoute, fmt.Sprintf("a route name is 1 to %d of A-Z a-z 0-9 _ -", RouteNameMax)}
	}
	if !routeDigits.MatchString(digits) {
		return false, &Error{CodeBadRoute, fmt.Sprintf("route %q: digits are one or more of 0-9 * #", name)}
	}
	if _, fixed := m.cfg.Routes[name]; fixed {
		return false, &Error{CodeFixedRoute, fmt.Sprintf("route %q is the phone's own (SIP_ROUTES)", name)}
	}
	r := route{digits: digits}
	if host != "" {
		a, err := netip.ParseAddr(host)
		if err != nil || a.Zone() != "" {
			return false, &Error{CodeBadRoute, fmt.Sprintf("route %q: host is an IP address, IPv4 or IPv6, no name", name)}
		}
		a = a.Unmap()
		pool := m.cfg.RouteHosts
		if len(pool) == 0 || (a != m.trunkHost() && !inPrefixes(pool, a)) {
			return false, &Error{CodeHostNotAllowed, fmt.Sprintf("route %q: host %s is not in SIP_ROUTE_HOSTS", name, a)}
		}
		r.host = a
	}
	m.routesMu.Lock()
	defer m.routesMu.Unlock()
	_, replaced = m.runtime[name]
	m.runtime[name] = r
	return replaced, nil
}

// RemoveRoute forgets a driver's route; removed is false when there was
// none by that name, which is not an error. A name of the env's is
// fixed_route. A call already dialled through it goes on.
func (m *Manager) RemoveRoute(name string) (removed bool, err error) {
	if _, fixed := m.cfg.Routes[name]; fixed {
		return false, &Error{CodeFixedRoute, fmt.Sprintf("route %q is the phone's own (SIP_ROUTES)", name)}
	}
	m.routesMu.Lock()
	defer m.routesMu.Unlock()
	_, removed = m.runtime[name]
	delete(m.runtime, name)
	return removed, nil
}

// lookupRoute looks a route up: the env's first (digits only), then a
// driver's.
func (m *Manager) lookupRoute(name string) (route, bool) {
	if d, ok := m.cfg.Routes[name]; ok {
		return route{digits: d}, true
	}
	m.routesMu.RLock()
	defer m.routesMu.RUnlock()
	r, ok := m.runtime[name]
	return r, ok
}

// destination is where a call goes: SIP_TRUNK, or host on SIP_TRUNK's port
// (none when SIP_TRUNK has none) for a route that names one. With no
// SIP_TRUNK there is nowhere to go, host or not: the dial ends failed.
func (m *Manager) destination(host netip.Addr) string {
	if !host.IsValid() || m.cfg.Trunk == "" {
		return m.cfg.Trunk
	}
	if _, port, err := net.SplitHostPort(m.cfg.Trunk); err == nil {
		return net.JoinHostPort(host.String(), port)
	}
	if host.Is6() {
		return "[" + host.String() + "]"
	}
	return host.String()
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
