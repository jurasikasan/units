package call

// SIP_INBOUND_ALLOW takes IPs and CIDRs (UNIT-201, CONTRACT.md §6.1); one
// phone cannot read stops it at start.

import (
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
	ps := prefixes(t, "SIP_INBOUND_ALLOW", " 198.51.100.0/24 , 192.0.2.7,2001:db8::/32,::ffff:203.0.113.9, 198.51.100.77/24")
	assert.Equal(t, []netip.Prefix{
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("192.0.2.7/32"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("203.0.113.9/32"),
		netip.MustParsePrefix("198.51.100.0/24"),
	}, ps, "a bare IP is a /32 (or /128), host bits are masked off")
	assert.Empty(t, prefixes(t, "SIP_INBOUND_ALLOW", ""))

	for _, bad := range []string{"switch.example", "198.51.100.0/33", "198.51.100.5:5060", "fe80::1%eth0", "198.51.100.0/24,nope"} {
		_, err := ParsePrefixes("SIP_INBOUND_ALLOW", bad)
		if assert.Error(t, err, "%q", bad) {
			assert.Contains(t, err.Error(), "SIP_INBOUND_ALLOW", "the error names the variable")
		}
	}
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
