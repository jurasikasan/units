package call

// route tests (UNIT-182, CONTRACT.md revision 8, §2.1, §4; expected values
// from the task): dial with a route puts that route's digits in front of the
// number instead of SIP_NUMBER_PREFIX; without one the prefix is as before;
// an unknown route is refused unknown_route and nothing is dialled; the
// route's name, never its digits, is on every event of the call.

import (
	"bytes"
	"errors"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/events"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/farend"
)

func TestParseRoutes(t *testing.T) {
	routes, err := ParseRoutes(" tested:7001# , alt-1:7002,alt_2:*55")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"tested": "7001#", "alt-1": "7002", "alt_2": "*55"}, routes)

	routes, err = ParseRoutes("")
	require.NoError(t, err)
	assert.Empty(t, routes)

	for _, bad := range []string{"tested", "tested:", ":7001", "tested:70a1", "a b:1", "tested:1,tested:2", "tested:+1"} {
		_, err := ParseRoutes(bad)
		assert.Error(t, err, "%q", bad)
	}
	_, err = ParseRoutes("tested:70a1")
	assert.NotContains(t, err.Error(), "70a1", "the digits stay out of the error: they are the deployment's")
	_, err = ParseRoutes(strings.Repeat("a", RouteNameMax) + ":1")
	assert.NoError(t, err, "a name of %d is allowed", RouteNameMax)
	_, err = ParseRoutes(strings.Repeat("a", RouteNameMax+1) + ":1")
	assert.Error(t, err, "a name of %d is not", RouteNameMax+1)
}

func routedPhone(t *testing.T) (*Manager, *recorder, *farend.FarEnd) {
	t.Helper()
	fe := farend.Start(t)
	m, rec := newPhone(t, fe, func(c *Config) {
		c.Prefix = "9"
		c.Routes = map[string]string{"tested": "7001#", "alt1": "7002"}
	})
	return m, rec, fe
}

func TestDialWithARoute(t *testing.T) {
	cases := []struct {
		route, user string
	}{
		{"tested", "7001#380000000006"},
		{"alt1", "7002380000000006"},
		{"", "9380000000006"},
	}
	for _, c := range cases {
		m, rec, fe := routedPhone(t)
		id, err := m.Dial(DialRequest{To: farend.AnswerAndHold, Route: c.route})
		require.NoError(t, err)
		waitAnswered(t, rec, id)
		assert.Equal(t, c.user, fe.LastInvite.Load().User, "route %q: what the trunk is asked to dial", c.route)

		m.Hangup(id)
		evs := rec.until(t, id)
		for _, e := range evs {
			if c.route == "" {
				assert.NotContains(t, e.Data, "route", "%s of an unrouted call", e.Type)
			} else {
				assert.Equal(t, c.route, e.Data["route"], "%s carries the route's name", e.Type)
			}
		}
	}
}

func TestUnknownRouteDialsNothing(t *testing.T) {
	m, rec, fe := routedPhone(t)
	_, err := m.Dial(DialRequest{To: farend.AnswerAndHold, Route: "alt9"})
	assert.Equal(t, CodeUnknownRoute, pressCode(t, err))
	noEvents(t, rec, 300*time.Millisecond)
	assert.Zero(t, fe.Invites.Load(), "no INVITE without the route's digits")
}

// Every event of a routed call carries the route, pressed included.
func TestRouteOnPressed(t *testing.T) {
	m, rec, _ := routedPhone(t)
	id, err := m.Dial(DialRequest{To: farend.AnswerWithDTMF, Route: "alt1"})
	require.NoError(t, err)
	waitAnswered(t, rec, id)
	require.NoError(t, m.Press(id, "1", 0))
	e := pressed(t, rec, id, 1)[0]
	assert.Equal(t, events.CallPressed, e.Type)
	assert.Equal(t, "alt1", e.Data["route"])
	m.Hangup(id)
	rec.until(t, id)
}

// mcDigits are digits a route carries, kept off events and log lines.
const mcDigits = "00000#4711"

// A log line of a routed call shows the route's name where its digits were.
func TestLogLineScrubbed(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	c := &Call{ID: "call-0b8e41f2", route: "mc-42", scrub: [][2]string{{mcDigits, "[mc-42]"}}}
	c.logf("invite: %v", errors.New("no answer from sip:"+mcDigits+"380441234567@trunk"))
	assert.NotContains(t, logs.String(), mcDigits)
	assert.Contains(t, logs.String(), "sip:[mc-42]380441234567@trunk")
}
