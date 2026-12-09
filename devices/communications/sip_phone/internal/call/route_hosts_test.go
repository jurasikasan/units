package call

// route host tests (UNIT-201, CONTRACT.md revision 14, §2.8, §4.2, §6.1;
// expected values from the task): a driver's route may name the host its
// calls go to, on SIP_TRUNK's port, within SIP_ROUTE_HOSTS; a route without
// one goes to SIP_TRUNK; a host outside the pool is host_not_allowed and
// sets nothing; an empty pool refuses every host; SIP_INBOUND_ALLOW takes
// CIDRs.

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
)

func prefixes(t *testing.T, variable, v string) []netip.Prefix {
	t.Helper()
	ps, err := ParsePrefixes(variable, v)
	require.NoError(t, err)
	return ps
}

func TestParsePrefixes(t *testing.T) {
	ps := prefixes(t, "SIP_ROUTE_HOSTS", " 198.51.100.0/24 , 192.0.2.7,2001:db8::/32,::ffff:203.0.113.9, 198.51.100.77/24")
	assert.Equal(t, []netip.Prefix{
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("192.0.2.7/32"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("203.0.113.9/32"),
		netip.MustParsePrefix("198.51.100.0/24"),
	}, ps, "a bare IP is a /32 (or /128), host bits are masked off")
	assert.Empty(t, prefixes(t, "SIP_ROUTE_HOSTS", ""))

	for _, bad := range []string{"switch.example", "198.51.100.0/33", "198.51.100.5:5060", "fe80::1%eth0", "198.51.100.0/24,nope"} {
		_, err := ParsePrefixes("SIP_ROUTE_HOSTS", bad)
		if assert.Error(t, err, "%q", bad) {
			assert.Contains(t, err.Error(), "SIP_ROUTE_HOSTS", "the error names the variable")
		}
	}
}

// hostPhone's trunk is one far end, at 127.0.0.2; a second one, the
// switch, is at 127.0.0.1 on the same port, which only a route naming it as
// host reaches. pool is SIP_ROUTE_HOSTS.
func hostPhone(t *testing.T, pool string) (m *Manager, rec *recorder, sw, trunk *farend.FarEnd) {
	t.Helper()
	sw = farend.Start(t)
	_, port, err := net.SplitHostPort(sw.Addr)
	require.NoError(t, err)
	trunk = farend.StartAt(t, "127.0.0.2:"+port)
	m, rec = newPhone(t, trunk, func(c *Config) {
		c.RouteHosts = prefixes(t, "SIP_ROUTE_HOSTS", pool)
	})
	return m, rec, sw, trunk
}

// dialVia dials a route and says which far end took the call: the INVITE's
// destination (Request-URI host) and the user it was asked for.
func dialVia(t *testing.T, m *Manager, rec *recorder, route string, sw, trunk *farend.FarEnd) (*farend.FarEnd, *farend.InviteSeen) {
	t.Helper()
	before := [2]int32{sw.Invites.Load(), trunk.Invites.Load()}
	id, err := m.Dial(DialRequest{To: farend.AnswerAndHold, Route: route})
	require.NoError(t, err)
	waitAnswered(t, rec, id)
	m.Hangup(id)
	noDigits(t, rec.until(t, id), route)
	gotSw := sw.Invites.Load() > before[0]
	gotTrunk := trunk.Invites.Load() > before[1]
	require.True(t, gotSw != gotTrunk, "route %q: exactly one far end gets the INVITE (switch %v, trunk %v)", route, gotSw, gotTrunk)
	if gotSw {
		return sw, sw.LastInvite.Load()
	}
	return trunk, trunk.LastInvite.Load()
}

func TestRouteToAHost(t *testing.T) {
	m, rec, sw, trunk := hostPhone(t, "127.0.0.0/24")

	replaced, err := m.SetRoute("mc-1024", mcDigits, "127.0.0.1")
	require.NoError(t, err)
	assert.False(t, replaced)
	fe, seen := dialVia(t, m, rec, "mc-1024", sw, trunk)
	assert.Same(t, sw, fe, "a route with a host goes to that host")
	assert.Equal(t, "127.0.0.1", seen.Host, "the INVITE's destination is the host")
	assert.Equal(t, mcDigits+"380000000006", seen.User, "with the route's digits")

	_, err = m.SetRoute("mc-1025", mcDigits, "")
	require.NoError(t, err)
	fe, seen = dialVia(t, m, rec, "mc-1025", sw, trunk)
	assert.Same(t, trunk, fe, "a route without host goes to SIP_TRUNK")
	assert.Equal(t, "127.0.0.2", seen.Host)

	replaced, err = m.SetRoute("mc-1024", mcDigits, "")
	require.NoError(t, err)
	assert.True(t, replaced)
	fe, _ = dialVia(t, m, rec, "mc-1024", sw, trunk)
	assert.Same(t, trunk, fe, "replacing a route replaces its host: none now, SIP_TRUNK")

	_, err = m.SetRoute("mc-1026", mcDigits, "::ffff:127.0.0.1")
	require.NoError(t, err)
	fe, seen = dialVia(t, m, rec, "mc-1026", sw, trunk)
	assert.Same(t, sw, fe, "an IPv4 host written as IPv6 is the IPv4 one")
	assert.Equal(t, "127.0.0.1", seen.Host)
}

func TestRouteHostOutsidePoolSetsNothing(t *testing.T) {
	m, rec, sw, trunk := hostPhone(t, "127.0.0.1, 198.51.100.0/24")

	_, err := m.SetRoute("mc-1", mcDigits, "198.51.101.5")
	assert.Equal(t, CodeHostNotAllowed, pressCode(t, err))
	assert.NotContains(t, err.Error(), mcDigits, "the digits stay out of the error")
	_, err = m.Dial(DialRequest{To: farend.AnswerAndHold, Route: "mc-1"})
	assert.Equal(t, CodeUnknownRoute, pressCode(t, err), "a refused set_route sets nothing")

	// A refused replace leaves the route as it was, host and digits.
	_, err = m.SetRoute("mc-2", mcDigits, "127.0.0.1")
	require.NoError(t, err)
	_, err = m.SetRoute("mc-2", "00000#4712", "8.8.8.8")
	assert.Equal(t, CodeHostNotAllowed, pressCode(t, err))
	fe, seen := dialVia(t, m, rec, "mc-2", sw, trunk)
	assert.Same(t, sw, fe, "the route keeps its host")
	assert.Equal(t, mcDigits+"380000000006", seen.User, "and its digits")

	_, err = m.SetRoute("mc-3", mcDigits, "198.51.100.200")
	assert.NoError(t, err, "anywhere in a listed CIDR")
	for _, host := range []string{"switch.example", "198.51.100.5:5060", "fe80::1%eth0", "198.51.100.0/24"} {
		_, err = m.SetRoute("mc-4", mcDigits, host)
		assert.Equal(t, CodeBadRoute, pressCode(t, err), "host %q is no IP address", host)
	}
	_, err = m.Dial(DialRequest{To: farend.AnswerAndHold, Route: "mc-4"})
	assert.Equal(t, CodeUnknownRoute, pressCode(t, err))
}

func TestEmptyPoolRefusesEveryHost(t *testing.T) {
	fe := farend.Start(t)
	m, _ := newPhone(t, fe, nil)
	trunkHost, _, _ := net.SplitHostPort(fe.Addr)
	for _, host := range []string{"198.51.100.5", "2001:db8::5", trunkHost} {
		_, err := m.SetRoute("mc-1", mcDigits, host)
		assert.Equal(t, CodeHostNotAllowed, pressCode(t, err), "host %q with no pool", host)
	}
	_, err := m.SetRoute("mc-1", mcDigits, "")
	assert.NoError(t, err, "a route without host needs no pool")
}

func TestTrunkHostNeedsNoListing(t *testing.T) {
	fe := farend.Start(t)
	m, _ := newPhone(t, fe, func(c *Config) { c.RouteHosts = prefixes(t, "SIP_ROUTE_HOSTS", "198.51.100.0/24") })
	trunkHost, _, _ := net.SplitHostPort(fe.Addr)
	_, err := m.SetRoute("mc-1", mcDigits, trunkHost)
	assert.NoError(t, err, "SIP_TRUNK's own host is allowed in a pool that does not list it")
}

func TestDestination(t *testing.T) {
	m := &Manager{cfg: Config{Trunk: "sbc.example:5080"}}
	assert.Equal(t, "sbc.example:5080", m.destination(netip.Addr{}))
	assert.Equal(t, "198.51.100.5:5080", m.destination(netip.MustParseAddr("198.51.100.5")))
	assert.Equal(t, "[2001:db8::5]:5080", m.destination(netip.MustParseAddr("2001:db8::5")))
	m.cfg.Trunk = ""
	assert.Equal(t, "", m.destination(netip.MustParseAddr("198.51.100.5")), "no trunk, nowhere to go")
}

// SIP_INBOUND_ALLOW takes a CIDR: one entry admits the whole /24.
func TestInboundAllowCIDR(t *testing.T) {
	m, rec := newPhone(t, farend.Start(t), func(c *Config) { c.InboundAllow = prefixes(t, "SIP_INBOUND_ALLOW", "127.0.0.0/24") })
	caller := farend.NewCaller(t, phoneAddr(m))
	call := caller.Invite("100", "200", farend.OfferSDP(caller.MediaPort, "8"))
	id := incoming(t, rec).Subject
	m.Hangup(id)
	call.Wait(t)
	rec.until(t, id)

	m2, rec2 := newPhone(t, farend.Start(t), func(c *Config) { c.InboundAllow = prefixes(t, "SIP_INBOUND_ALLOW", "127.0.1.0/24") })
	caller2 := farend.NewCaller(t, phoneAddr(m2))
	call2 := caller2.Invite("100", "200", farend.OfferSDP(caller2.MediaPort, "8"))
	call2.Wait(t)
	assert.Equal(t, []int{403}, call2.Codes(), "outside the CIDR")
	noEvents(t, rec2, 200*time.Millisecond)
}
