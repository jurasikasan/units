package call

// Routes (CONTRACT §4, §4.1): a name a driver dials by, digits that go in
// front of the number. The env's (SIP_ROUTES) are fixed for the phone's
// life; a driver's (set_route) live in memory until removed or the phone
// stops. The digits are never on an event, a tool's answer, an error or a
// log line: drivers and readers know routes by name.

import (
	"fmt"
	"log"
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

// SetRoute sets a driver's route, or replaces the one it set before under
// the same name; replaced says which. A name of the env's is fixed_route; a
// name or digits outside the rules is bad_route. Calls already dialled keep
// the digits they were dialled with.
func (m *Manager) SetRoute(name, digits string) (replaced bool, err error) {
	if !routeName.MatchString(name) {
		return false, &Error{CodeBadRoute, fmt.Sprintf("a route name is 1 to %d of A-Z a-z 0-9 _ -", RouteNameMax)}
	}
	if !routeDigits.MatchString(digits) {
		return false, &Error{CodeBadRoute, fmt.Sprintf("route %q: digits are one or more of 0-9 * #", name)}
	}
	if _, fixed := m.cfg.Routes[name]; fixed {
		return false, &Error{CodeFixedRoute, fmt.Sprintf("route %q is the phone's own (SIP_ROUTES)", name)}
	}
	m.routesMu.Lock()
	defer m.routesMu.Unlock()
	_, replaced = m.runtime[name]
	m.runtime[name] = digits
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

// lookupRoute looks a route up: the env's first, then a driver's.
func (m *Manager) lookupRoute(name string) (string, bool) {
	if d, ok := m.cfg.Routes[name]; ok {
		return d, true
	}
	m.routesMu.RLock()
	defer m.routesMu.RUnlock()
	d, ok := m.runtime[name]
	return d, ok
}

// logf logs a line about the call. A routed call's digits stay off it:
// where they appear (an error quoting the Request-URI), the route's name
// stands in brackets.
func (c *Call) logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if c.routeDigits != "" {
		msg = strings.ReplaceAll(msg, c.routeDigits, "["+c.route+"]")
	}
	log.Printf("[call %s] %s", c.ID, msg)
}
