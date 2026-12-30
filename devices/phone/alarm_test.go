package phone_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jurasikasan/units/devices/phone"
)

// clock is the time the alarms go by, moved by the test.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) set(s string) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

// alarmWorld is a world whose phones live in Kyiv (UTC+2 in winter) and whose
// clock shows 08:00 there on Wednesday 30 December 2026.
func alarmWorld(t *testing.T) (*world, *clock) {
	c := &clock{}
	c.set("2026-12-30T06:00:00Z")
	w := newWorld(t, func(w *world) {
		w.host.Now, w.host.AlarmTick = c.now, 20*time.Millisecond
		w.host.Zone, _ = phone.LoadZone("Europe/Kyiv")
	})
	return w, c
}

// refused calls a tool that must be refused with that text's start.
func (c *client) refused(name string, args map[string]any, want string) string {
	c.t.Helper()
	_, text, isErr := c.call(name, args)
	if !isErr || !strings.HasPrefix(text, want) {
		c.t.Fatalf("%s(%v): %q (error %v), want %q", name, args, text, isErr, want)
	}
	return text
}

func (c *client) shows(want ...string) string {
	c.t.Helper()
	s := c.screen()
	for _, x := range want {
		if !strings.Contains(s, x) {
			c.t.Fatalf("the screen has no %q:\n%s", x, s)
		}
	}
	return s
}

// settled gives the host time to count the subscriptions and keep the alarms.
func settled() { time.Sleep(400 * time.Millisecond) }

func TestAnAlarmRingsOnceOnTheScreenAlone(t *testing.T) {
	w, c := alarmWorld(t)
	w.put("bob", "Bob")
	w.put("carol", "Carol")
	bob, carol := w.client("bob"), w.client("carol")
	carol.must("send", map[string]any{"to": uid("bob"), "text": "morning"})
	bob.pushed()
	bob.drain()
	time.Sleep(2100 * time.Millisecond)

	_, text, _ := bob.call("set_alarm", map[string]any{"time": "8:40", "text": "leave  for work"})
	if text != "the alarm will ring on Wednesday 30 December, 08:40: leave for work" {
		t.Fatalf("set_alarm: %q", text)
	}
	out := bob.must("set_alarm", map[string]any{"time": "07:00", "text": "get up", "every_day": true})
	if out["at"] != "2026-12-31T07:00:00+02:00" || out["timezone"] != "Europe/Kyiv" || out["every_day"] != true {
		t.Fatalf("a time passed today is tomorrow's: %v", out)
	}
	if s := bob.glance(); !strings.Contains(s, "Alarms set:\n  Wednesday 30 December, 08:40: leave for work\n  Thursday 31 December, 07:00, every day: get up") {
		t.Fatalf("the alarms on glance:\n%s", s)
	}
	c.set("2026-12-30T06:39:59Z")
	bob.quiet(300 * time.Millisecond) // setting pushes nothing, nor does a time not come

	c.set("2026-12-30T06:40:00Z")
	bob.pushed()
	want := "Bob's phone.\n\nAlarm, Wednesday 30 December, 08:40 (set on this phone, not a message)\n  leave for work" +
		"\n\nAlarms still set:\n  Thursday 31 December, 07:00, every day: get up"
	if s := bob.screen(); s != want {
		t.Fatalf("the ring:\n%s\nwant:\n%s", s, want)
	}
	bob.quiet(300 * time.Millisecond)
	carol.quiet(10 * time.Millisecond)
	if a := w.view("bob").Alarms; len(a) != 1 || a[0].Time != "07:00" {
		t.Fatalf("an alarm for once stays set: %v", a)
	}

	// The next message is the news then, the alarm no more.
	time.Sleep(2100 * time.Millisecond)
	carol.must("send", map[string]any{"to": "Bob", "text": "coming?"})
	bob.pushed()
	if s := bob.shows("Carol: coming?"); strings.Contains(s, "larm") {
		t.Fatalf("the alarm still in the news:\n%s", s)
	}
}

func TestAnAlarmOfEveryDayRingsEachDayInOtherWords(t *testing.T) {
	w, c := alarmWorld(t)
	w.put("bob", "Bob")
	bob := w.client("bob")
	settled()
	bob.must("set_alarm", map[string]any{"time": "09:00", "text": "water the plants", "every_day": true})
	c.set("2026-12-30T07:00:05Z")
	bob.pushed()
	first := bob.shows("Alarm, Wednesday 30 December, 09:00, every day", "water the plants")
	c.set("2026-12-31T07:00:05Z")
	bob.pushed()
	// An eye passes over a screen that reads as before: each day's differs.
	if s := bob.shows("Alarm, Thursday 31 December, 09:00, every day"); s == first {
		t.Fatalf("two days' rings read the same:\n%s", s)
	}
}

func TestADroppedAlarmDoesNotRing(t *testing.T) {
	w, c := alarmWorld(t)
	w.put("bob", "Bob")
	bob := w.client("bob")
	settled()
	bob.refused("drop_alarm", map[string]any{"time": "08:40"}, "not_found: no alarm at 08:40; none is set")
	bob.must("set_alarm", map[string]any{"time": "08:40", "text": "leave"})
	bob.refused("drop_alarm", map[string]any{"time": "08:50"}, "not_found: no alarm at 08:50; set: 08:40")
	if out := bob.must("drop_alarm", map[string]any{"time": "8:40"}); out["text"] != "leave" {
		t.Fatalf("drop_alarm: %v", out)
	}
	c.set("2026-12-30T06:40:01Z")
	bob.quiet(300 * time.Millisecond)
}

func TestAlarmsAreBounded(t *testing.T) {
	w, c := alarmWorld(t)
	w.put("bob", "Bob")
	bob := w.client("bob")
	settled()
	set := func(at string, daily bool) map[string]any {
		return map[string]any{"time": at, "text": "x", "every_day": daily}
	}
	for _, bad := range []string{"", "24:00", "8", "08:60", "8:40 pm", "tomorrow"} {
		bob.refused("set_alarm", set(bad, false), "bad_argument: time")
	}
	bob.refused("set_alarm", map[string]any{"time": "08:40", "text": "  "}, "bad_argument: an alarm needs")
	bob.refused("set_alarm", map[string]any{"time": "08:40", "text": strings.Repeat("я", 201)}, "bad_argument: 201 characters")

	bob.must("set_alarm", set("08:01", false))
	bob.refused("set_alarm", set("08:01", false), "limit: an alarm is set for 08:01 already")
	bob.refused("set_alarm", set("08:05", false), "limit: too close to the alarm at 08:01")
	bob.must("set_alarm", set("08:06", false))
	// Tomorrow's 07:58 and one of every day at 08:02 would meet on the day.
	bob.must("set_alarm", set("07:55", false))
	bob.refused("set_alarm", set("07:58", true), "limit: too close")
	// Midnight is between them, not a day.
	bob.must("set_alarm", set("23:58", true))
	bob.refused("set_alarm", set("00:01", true), "limit: too close")

	// One rung is counted too: a chain of alarms is no faster.
	c.set("2026-12-30T06:01:00Z")
	bob.pushed()
	bob.must("drop_alarm", map[string]any{"time": "08:06"})
	bob.refused("set_alarm", set("08:02", false), "limit: an alarm rang at 08:01")
	bob.must("set_alarm", set("08:06", false))

	for _, at := range []string{"10:00", "11:00", "12:00", "13:00", "14:00", "15:00", "16:00"} {
		bob.must("set_alarm", set(at, false))
	}
	bob.refused("set_alarm", set("17:00", false), "limit: 10 alarms are set")
}

func TestSilentRingsWithoutTheMessagesHeldBack(t *testing.T) {
	w, c := alarmWorld(t)
	w.put("bob", "Bob")
	w.put("carol", "Carol")
	bob, carol := w.client("bob"), w.client("carol")
	settled()
	bob.must("set_alarm", map[string]any{"time": "08:40", "text": "leave"})
	bob.must("power", map[string]any{"mode": "silent"})
	carol.must("send", map[string]any{"to": uid("bob"), "text": "psst"})
	bob.eventually("Carol: psst")
	bob.quiet(300 * time.Millisecond)
	c.set("2026-12-30T06:40:00Z")
	bob.pushed()
	if s := bob.shows("Bob's phone, silent.", "Alarm, ", "leave"); strings.Contains(s, "psst") {
		t.Fatalf("a silent phone's alarm brings the messages it is silent about:\n%s", s)
	}
	time.Sleep(2100 * time.Millisecond)
	bob.must("power", map[string]any{"mode": "on"})
	bob.pushed()
	if s := bob.shows("Carol: psst"); strings.Contains(s, "Alarm") {
		t.Fatalf("an alarm told is told again:\n%s", s)
	}
}

func TestOffDoesNotRingAndTellsWhatWasMissed(t *testing.T) {
	w, c := alarmWorld(t)
	w.put("bob", "Bob")
	bob := w.client("bob")
	settled()
	bob.must("set_alarm", map[string]any{"time": "08:40", "text": "leave"})
	bob.must("set_alarm", map[string]any{"time": "09:00", "text": "tea", "every_day": true})
	bob.must("power", map[string]any{"mode": "off"})
	bob.refused("set_alarm", map[string]any{"time": "10:00", "text": "x"}, "off: ")
	bob.refused("drop_alarm", map[string]any{"time": "09:00"}, "off: ")
	c.set("2027-01-01T08:00:00Z") // two days later, 10:00
	bob.quiet(300 * time.Millisecond)
	bob.must("power", map[string]any{"mode": "on"})
	bob.pushed()
	s := bob.shows("Missed alarm, Wednesday 30 December, 08:40", "leave", "Missed alarm, Friday 1 January, 09:00, every day",
		"Alarms still set:\n  Saturday 2 January, 09:00, every day: tea")
	if strings.Count(s, "Missed alarm") != 2 {
		t.Fatalf("days missed are told each:\n%s", s)
	}
	bob.quiet(300 * time.Millisecond) // once
}

func TestAlarmsOutliveTheHost(t *testing.T) {
	w, c := alarmWorld(t)
	w.put("bob", "Bob")
	bob := w.client("bob")
	settled()
	bob.must("set_alarm", map[string]any{"time": "08:40", "text": "leave"})
	bob.must("set_alarm", map[string]any{"time": "12:00", "text": "lunch"})
	// Off the host and PUT again: a phone made anew, as after a restart,
	// with nothing but its account.
	again := func() {
		t.Helper()
		req, _ := http.NewRequest(http.MethodDelete, w.url+"/phones/bob", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	again()
	c.set("2026-12-30T07:00:00Z")
	w.put("bob", "Bob")
	settled() // nobody holds it yet: the missed one waits for somebody
	if v := w.view("bob"); len(v.Alarms) != 2 || v.Counts["pushed"] != 0 {
		t.Fatalf("PUT again: %+v", v)
	}
	bob = w.client("bob")
	bob.pushed()
	bob.shows("Missed alarm, Wednesday 30 December, 08:40", "leave", "Alarms still set:\n  Wednesday 30 December, 12:00: lunch")
	bob.quiet(300 * time.Millisecond)

	again() // told, it is told no more
	w.put("bob", "Bob")
	bob = w.client("bob")
	bob.quiet(600 * time.Millisecond)
	c.set("2026-12-30T10:00:00Z")
	bob.pushed()
	if s := bob.shows("Alarm, Wednesday 30 December, 12:00", "lunch"); strings.Contains(s, "Missed") {
		t.Fatalf("in time, yet missed:\n%s", s)
	}
}

func TestThePhonesClock(t *testing.T) {
	w, c := alarmWorld(t)
	put := func(body string) int {
		req, _ := http.NewRequest(http.MethodPut, w.url+"/phones/bob", strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if code := put(`{"name":"Bob","timezone":"Mars/Base"}`); code != http.StatusBadRequest {
		t.Fatalf("a zone that is none: %d", code)
	}
	put(`{"name":"Bob","timezone":"Asia/Tokyo"}`) // 15:00 there
	bob := w.client("bob")
	settled()
	if out := bob.must("set_alarm", map[string]any{"time": "15:30", "text": "call"}); out["at"] != "2026-12-30T15:30:00+09:00" {
		t.Fatalf("by the phone's own clock: %v", out)
	}
	bob.must("set_alarm", map[string]any{"time": "09:00", "text": "tea", "every_day": true})
	// The phone goes to Kyiv: the once keeps its moment, 08:30 there, the
	// other its hour.
	put(`{"name":"Bob"}`)
	v := w.view("bob")
	if v.Zone != "Europe/Kyiv" || len(v.Alarms) != 2 || v.Alarms[0].Time != "08:30" ||
		!v.Alarms[1].At.Equal(time.Date(2026, 12, 30, 7, 0, 0, 0, time.UTC)) {
		t.Fatalf("on another clock: %+v", v)
	}
	c.set("2026-12-30T06:30:00Z")
	bob.pushed()
	bob.shows("Alarm, Wednesday 30 December, 08:30", "call")
}

// Nobody subscribed to the screen, nobody is told: the alarm waits.
func TestAnAlarmWaitsForSomebody(t *testing.T) {
	w, c := alarmWorld(t)
	w.put("bob", "Bob")
	bob := w.client("bob")
	bob.must("set_alarm", map[string]any{"time": "08:40", "text": "leave"})
	if err := bob.cs.Unsubscribe(context.Background(), &mcp.UnsubscribeParams{URI: phone.ScreenURI}); err != nil {
		t.Fatal(err)
	}
	settled()
	c.set("2026-12-30T06:40:00Z")
	settled()
	if v := w.view("bob"); v.Counts["pushed"] != 0 || len(v.Alarms) != 1 {
		t.Fatalf("rung to nobody: %+v", v)
	}
	other := w.client("bob")
	other.pushed()
	other.shows("Alarm, Wednesday 30 December, 08:40", "leave")
}
