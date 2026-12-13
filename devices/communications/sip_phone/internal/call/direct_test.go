package call

// direct dial tests (UNIT-208, CONTRACT.md revision 16, §2.1, §4.3; expected
// values from the task): dial may name the host, port and transport its call
// goes to; the INVITE reaches that far end at its own port with the
// Request-URI sip:<to>@<host>:<port>, to as given, From carrying from; no
// trunk prefix, no trunk credentials; without host the call goes to
// SIP_TRUNK as before; host with route, a transport other than udp and the
// like fail at once and dial nothing; neither the host nor the number is on
// an event or a log line, the label and direct: true are.

import (
	"bytes"
	"encoding/json"
	"log"
	"net"
	"os"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/events"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
)

// supplierTo is what a route tester sends: a tech prefix, #, the number.
const supplierTo = "3456#" + "380000000006" // farend.AnswerAndHold without +

// directPhone's trunk is one far end on 127.0.0.1; the supplier is another
// on 127.0.0.2, on a port of its own that only dial's host+port reaches.
func directPhone(t *testing.T, mod func(*Config)) (m *Manager, rec *recorder, trunk, supplier *farend.FarEnd, port int) {
	t.Helper()
	trunk = farend.Start(t)
	supplier = farend.StartAt(t, "127.0.0.2:0")
	_, p, err := net.SplitHostPort(supplier.Addr)
	require.NoError(t, err)
	port, err = strconv.Atoi(p)
	require.NoError(t, err)
	_, trunkPort, _ := net.SplitHostPort(trunk.Addr)
	require.NotEqual(t, trunkPort, p, "the supplier is on a port other than the trunk's")
	m, rec = newPhone(t, trunk, mod)
	return m, rec, trunk, supplier, port
}

// noAddress holds a direct call's events to what the contract lets out: the
// label and direct: true, never the host or the number.
func noAddress(t *testing.T, evs []events.Event, label string, secrets ...string) {
	t.Helper()
	require.NotEmpty(t, evs)
	for _, e := range evs {
		if label != "" {
			assert.Equal(t, label, e.Data["label"], "%s carries the label", e.Type)
		}
		assert.Equal(t, true, e.Data["direct"], "%s says the call was dialled to a host", e.Type)
		assert.NotContains(t, e.Data, "route")
		b, err := json.Marshal(e.Data)
		require.NoError(t, err)
		for _, s := range secrets {
			assert.NotContains(t, string(b), s, "%s: no host, no number on an event", e.Type)
		}
	}
}

func TestDialToAHost(t *testing.T) {
	m, rec, trunk, supplier, port := directPhone(t, func(c *Config) { c.Prefix = "99" })

	id, err := m.Dial(DialRequest{To: supplierTo, From: "35988765432", Host: "127.0.0.2", Port: port, Transport: "udp", Label: "tested"})
	require.NoError(t, err)
	waitAnswered(t, rec, id)
	m.Hangup(id)
	noAddress(t, rec.until(t, id), "tested", "127.0.0.2", supplierTo)

	assert.EqualValues(t, 1, supplier.Invites.Load(), "the INVITE reaches the host dial named")
	assert.EqualValues(t, 0, trunk.Invites.Load(), "and not SIP_TRUNK")
	seen := supplier.LastInvite.Load()
	assert.Equal(t, supplierTo, seen.User, "to as given: no SIP_NUMBER_PREFIX, nothing stripped")
	assert.Equal(t, "127.0.0.2", seen.Host)
	assert.Equal(t, port, seen.Port, "Request-URI sip:<to>@<host>:<port>")
	assert.Equal(t, "35988765432", seen.From, "From carries from")

	// Without host: SIP_TRUNK as before, its prefix, the + stripped.
	id, err = m.Dial(DialRequest{To: farend.AnswerAndHold, Label: "alt"})
	require.NoError(t, err)
	waitAnswered(t, rec, id)
	m.Hangup(id)
	for _, e := range rec.until(t, id) {
		assert.Equal(t, "alt", e.Data["label"], "%s: a label goes with any call", e.Type)
		assert.NotContains(t, e.Data, "direct", "%s: a trunk call is not direct", e.Type)
	}
	assert.EqualValues(t, 1, trunk.Invites.Load(), "without host the call goes to SIP_TRUNK")
	assert.EqualValues(t, 1, supplier.Invites.Load())
	assert.Equal(t, "99"+farend.AnswerAndHold[1:], trunk.LastInvite.Load().User)
}

// Some suppliers want the number with its +: it goes into the Request-URI
// as given. Port left out is 5060 — checked on the URI, not by dialling.
func TestDialToAHostPlusAndDefaultPort(t *testing.T) {
	m, rec, _, supplier, port := directPhone(t, nil)
	id, err := m.Dial(DialRequest{To: farend.AnswerAndHold, Host: "::ffff:127.0.0.2", Port: port})
	require.NoError(t, err)
	waitAnswered(t, rec, id)
	m.Hangup(id)
	noAddress(t, rec.until(t, id), "", "127.0.0.2", farend.AnswerAndHold)
	seen := supplier.LastInvite.Load()
	assert.Equal(t, farend.AnswerAndHold, seen.User, "the + kept: SIP_STRIP_PLUS is the trunk's")
	assert.Equal(t, "127.0.0.2", seen.Host, "an IPv4 host written as IPv6 is the IPv4 one")

	d, ok, err := directOf(DialRequest{To: "1", Host: "198.51.100.5"})
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "198.51.100.5:5060", d.dest)
	d, _, err = directOf(DialRequest{To: "1", Host: "2001:db8::5", Port: 5080})
	require.NoError(t, err)
	assert.Equal(t, "[2001:db8::5]:5080", d.dest)
}

// With no SIP_TRUNK at all a dial with host still has somewhere to go.
func TestDialToAHostWithoutTrunk(t *testing.T) {
	m, rec, _, supplier, port := directPhone(t, func(c *Config) { c.Trunk = "" })
	id, err := m.Dial(DialRequest{To: supplierTo, Host: "127.0.0.2", Port: port})
	require.NoError(t, err)
	waitAnswered(t, rec, id)
	m.Hangup(id)
	rec.until(t, id)
	assert.EqualValues(t, 1, supplier.Invites.Load())
}

// The trunk's credentials are the trunk's: a host that challenges gets none,
// the call ends failed with its code; nothing of the address is logged.
func TestDialToAHostSendsNoTrunkCredentials(t *testing.T) {
	m, rec, trunk, supplier, port := directPhone(t, nil)
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	to := "3456#" + farend.Auth[1:]
	id, err := m.Dial(DialRequest{To: to, Host: "127.0.0.2", Port: port, Label: "tested"})
	require.NoError(t, err)
	evs := rec.until(t, id)
	noAddress(t, evs, "tested", "127.0.0.2", to)
	ended := evs[len(evs)-1]
	require.Equal(t, events.CallEnded, ended.Type)
	assert.Equal(t, Failed, ended.Data["reason"])
	assert.Equal(t, 407, ended.Data["sip_status"], "the supplier's challenge, unanswered")
	assert.EqualValues(t, 1, supplier.Invites.Load(), "one INVITE, no second with credentials")
	assert.False(t, supplier.AuthOK.Load())
	assert.EqualValues(t, 0, trunk.Invites.Load())

	assert.Contains(t, logs.String(), "ended failed (407)", "the call is logged")
	assert.NotContains(t, logs.String(), "127.0.0.2", "the host is not")
	assert.NotContains(t, logs.String(), to, "nor the number")

	// The same far end as SIP_TRUNK takes the trunk's credentials.
	m2, rec2 := newPhone(t, supplier, nil)
	id, err = m2.Dial(DialRequest{To: farend.Auth})
	require.NoError(t, err)
	rec2.until(t, id)
	assert.True(t, supplier.AuthOK.Load(), "a trunk call still answers the challenge")
}

func TestDialDestinationRefusals(t *testing.T) {
	m, _, trunk, supplier, port := directPhone(t, func(c *Config) {
		c.Routes = map[string]string{"tested": "7001#"}
	})
	cases := []struct {
		name string
		req  DialRequest
		code string
		says string
	}{
		{"host with route", DialRequest{To: supplierTo, Host: "127.0.0.2", Port: port, Route: "tested"}, CodeBadDestination, "route"},
		{"tcp", DialRequest{To: supplierTo, Host: "127.0.0.2", Port: port, Transport: "tcp"}, CodeBadDestination, `"tcp"`},
		{"tls", DialRequest{To: supplierTo, Host: "127.0.0.2", Port: port, Transport: "tls"}, CodeBadDestination, `"tls"`},
		{"a name", DialRequest{To: supplierTo, Host: "sbc.example", Port: port}, CodeBadDestination, "IP address"},
		{"host:port", DialRequest{To: supplierTo, Host: "127.0.0.2:5060"}, CodeBadDestination, "IP address"},
		{"zone", DialRequest{To: supplierTo, Host: "fe80::1%eth0"}, CodeBadDestination, "IP address"},
		{"port too high", DialRequest{To: supplierTo, Host: "127.0.0.2", Port: 65536}, CodeBadDestination, "65536"},
		{"port negative", DialRequest{To: supplierTo, Host: "127.0.0.2", Port: -1}, CodeBadDestination, "-1"},
		{"port without host", DialRequest{To: farend.AnswerAndHold, Port: port}, CodeBadDestination, "with host"},
		{"transport without host", DialRequest{To: farend.AnswerAndHold, Transport: "udp"}, CodeBadDestination, "with host"},
		{"letters in to", DialRequest{To: "3456#38abc", Host: "127.0.0.2", Port: port}, CodeInvalidNumber, "0-9 * #"},
		{"+ inside to", DialRequest{To: "3456#+380", Host: "127.0.0.2", Port: port}, CodeInvalidNumber, "0-9 * #"},
		{"empty to", DialRequest{To: "", Host: "127.0.0.2", Port: port}, CodeInvalidNumber, "0-9 * #"},
		{"long to", DialRequest{To: string(bytes.Repeat([]byte("1"), directToMax+1)), Host: "127.0.0.2", Port: port}, CodeInvalidNumber, "0-9 * #"},
		{"to not E.164 without host", DialRequest{To: supplierTo}, CodeInvalidNumber, "E.164"},
		{"bad label", DialRequest{To: supplierTo, Host: "127.0.0.2", Port: port, Label: "tested leg"}, CodeBadLabel, "label"},
	}
	for _, tc := range cases {
		_, err := m.Dial(tc.req)
		if assert.Error(t, err, tc.name) {
			assert.Equal(t, tc.code, pressCode(t, err), tc.name)
			assert.Contains(t, err.Error(), tc.says, tc.name)
			if tc.req.To != "" && tc.code == CodeInvalidNumber && tc.req.Host != "" {
				assert.NotContains(t, err.Error(), tc.req.To, "%s: the number stays out of the error", tc.name)
			}
		}
	}
	assert.EqualValues(t, 0, supplier.Invites.Load(), "nothing dialled")
	assert.EqualValues(t, 0, trunk.Invites.Load(), "nothing dialled")
}
