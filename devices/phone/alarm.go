package phone

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the image has no zone files of its own

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/id"
)

// The alarms (CONTRACT §2.4, UNIT-272): set on the phone by whoever holds it,
// they ring on its screen. They are the phone's account's, as its chats are,
// and kept with it: in the account's data on the homeserver, so the host
// still keeps nothing of its own.

const (
	// MaxAlarms is how many a phone may have set at once.
	MaxAlarms = 10
	// AlarmGap is the least time between two rings of one phone, unless the
	// host is told another. Each ring is a thought of whoever holds it.
	AlarmGap = 5 * time.Minute
	// maxAlarmText is how long an alarm's words may be, in characters.
	maxAlarmText = 200
	// late is how long after its time an alarm still rings; told later than
	// that, it is told as missed.
	late = time.Minute
	// alarmsType is the account data the alarms are kept in.
	alarmsType = "units.phone.alarms"
)

// Alarm is one alarm set on a phone. At is when it rings next, or, passed and
// not told yet, when it should have rung.
type Alarm struct {
	Time     string    `json:"time"` // HH:MM on the phone's clock: what it is named by
	EveryDay bool      `json:"every_day"`
	Text     string    `json:"text"`
	At       time.Time `json:"at"`
}

// alarmData is what the account data holds.
type alarmData struct {
	Alarms []Alarm   `json:"alarms"`
	Rang   time.Time `json:"rang"` // the last ring, for the gap
	Zone   string    `json:"zone"` // what the times were read by
}

// ring is an alarm shown on the screen.
type ring struct {
	Alarm
	missed bool
	shown  time.Time
}

// LoadZone is the zone of that IANA name; empty is UTC.
func LoadZone(name string) (*time.Location, error) {
	if name == "" {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil || name == "Local" {
		return nil, fmt.Errorf("bad_argument: timezone %q is not an IANA name, like Europe/Kyiv", name)
	}
	return loc, nil
}

var clockPattern = regexp.MustCompile(`^([01]?\d|2[0-3]):([0-5]\d)$`)

// parseClock reads HH:MM (or H:MM) of a 24-hour clock.
func parseClock(s string) (h, m int, err error) {
	g := clockPattern.FindStringSubmatch(strings.TrimSpace(s))
	if g == nil {
		return 0, 0, fmt.Errorf("bad_argument: time %q: HH:MM of a 24-hour clock, like 08:40", s)
	}
	h, _ = strconv.Atoi(g[1])
	m, _ = strconv.Atoi(g[2])
	return h, m, nil
}

// next is the first h:m on the clock of loc after now.
func next(h, m int, now time.Time, loc *time.Location) time.Time {
	l := now.In(loc)
	for d := 0; ; d++ {
		if t := time.Date(l.Year(), l.Month(), l.Day()+d, h, m, 0, 0, loc); t.After(now) {
			return t
		}
	}
}

// moved puts the alarms on the clock of loc: one of every day rings at its
// HH:MM there from now on. One for once keeps its moment and is named by
// what the new clock shows then. What passed untold is left as it was.
func moved(as []Alarm, now time.Time, loc *time.Location) {
	for i := range as {
		a := &as[i]
		if !a.At.After(now) {
			continue
		}
		if a.EveryDay {
			h, m, _ := parseClock(a.Time)
			a.At = next(h, m, now, loc)
		} else {
			a.Time = a.At.In(loc).Format("15:04")
		}
	}
}

// apart is the least time there will be between the rings of two alarms.
func apart(a, b Alarm) time.Duration {
	if !a.EveryDay && !b.EveryDay {
		return a.At.Sub(b.At).Abs()
	}
	ah, am, _ := parseClock(a.Time)
	bh, bm, _ := parseClock(b.Time)
	d := (time.Duration(ah-bh)*time.Hour + time.Duration(am-bm)*time.Minute).Abs()
	return min(d, 24*time.Hour-d)
}

func (p *Phone) now() time.Time {
	if p.host != nil && p.host.Now != nil {
		return p.host.Now()
	}
	return time.Now()
}

func (p *Phone) gap() time.Duration {
	if p.host != nil {
		return p.host.AlarmGap
	}
	return AlarmGap
}

// loadAlarms reads the account's alarms, once. Until it has, none can be set:
// what is there would be written over.
func (p *Phone) loadAlarms(ctx context.Context) error {
	p.saving.Lock()
	defer p.saving.Unlock()
	return p.loadAlarmsLocked(ctx)
}

func (p *Phone) loadAlarmsLocked(ctx context.Context) error {
	p.mu.Lock()
	loaded := p.alarmsLoaded
	p.mu.Unlock()
	if loaded {
		return nil
	}
	d, err := p.net.alarms(ctx, p.User)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.alarms, p.rang, p.alarmsLoaded = d.Alarms, d.Rang, true
	if d.Zone != p.zone.String() {
		moved(p.alarms, p.now(), p.zone)
		p.unsaved = len(p.alarms) > 0
	}
	return nil
}

// setZone changes the phone's clock.
func (p *Phone) setZone(loc *time.Location) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if loc.String() == p.zone.String() {
		return
	}
	p.zone = loc
	if len(p.alarms) > 0 {
		moved(p.alarms, p.now(), loc)
		p.unsaved = true
	}
}

// saveAlarmsLocked writes the alarms to the account; p.saving is held.
func (p *Phone) saveAlarmsLocked(ctx context.Context) error {
	p.mu.Lock()
	d := alarmData{Alarms: append([]Alarm{}, p.alarms...), Rang: p.rang, Zone: p.zone.String()}
	p.unsaved = false
	p.mu.Unlock()
	if err := p.net.setAlarms(ctx, p.User, d); err != nil {
		p.mu.Lock()
		p.unsaved = true
		p.mu.Unlock()
		return err
	}
	return nil
}

// change edits the alarms by fn and keeps the result, or, when it cannot be
// kept, leaves them as they were: an alarm that would be lost is not set.
func (p *Phone) change(ctx context.Context, fn func(now time.Time) error) error {
	p.saving.Lock()
	defer p.saving.Unlock()
	if err := p.loadAlarmsLocked(ctx); err != nil {
		return err
	}
	now := p.now()
	p.mu.Lock()
	was := append([]Alarm{}, p.alarms...)
	err := fn(now)
	p.mu.Unlock()
	if err != nil {
		return err
	}
	if err := p.saveAlarmsLocked(ctx); err != nil {
		p.mu.Lock()
		p.alarms = was // rung meanwhile, one may ring again: better than lost
		p.mu.Unlock()
		return err
	}
	return nil
}

func (p *Phone) setAlarm(ctx context.Context, at, text string, everyDay bool) (Alarm, error) {
	h, m, err := parseClock(at)
	if err != nil {
		return Alarm{}, err
	}
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return Alarm{}, errors.New("bad_argument: an alarm needs a few words: what it is for")
	}
	if n := len([]rune(text)); n > maxAlarmText {
		return Alarm{}, fmt.Errorf("bad_argument: %d characters of words; an alarm takes %d", n, maxAlarmText)
	}
	a := Alarm{Time: fmt.Sprintf("%02d:%02d", h, m), EveryDay: everyDay, Text: text}
	return a, p.change(ctx, func(now time.Time) error {
		a.At = next(h, m, now, p.zone)
		if len(p.alarms) >= MaxAlarms {
			return fmt.Errorf("limit: %d alarms are set, the most a phone takes; drop one first", MaxAlarms)
		}
		for _, b := range p.alarms {
			if !b.At.After(now) {
				continue // passed, waiting to be told as missed
			}
			if a.Time == b.Time && apart(a, b) == 0 {
				return fmt.Errorf("limit: an alarm is set for %s already: %s", b.Time, b.Text)
			}
			if apart(a, b) < p.gap() {
				return fmt.Errorf("limit: too close to the alarm at %s (%s); alarms are at least %s apart", b.Time, b.Text, words(p.gap()))
			}
		}
		if a.At.Sub(p.rang) < p.gap() {
			return fmt.Errorf("limit: an alarm rang at %s; the next can ring %s after it", p.rang.In(p.zone).Format("15:04"), words(p.gap()))
		}
		p.alarms = append(p.alarms, a)
		sortAlarms(p.alarms)
		return nil
	})
}

// dropAlarm drops the alarm of that time.
func (p *Phone) dropAlarm(ctx context.Context, at string) (Alarm, error) {
	h, m, err := parseClock(at)
	if err != nil {
		return Alarm{}, err
	}
	name := fmt.Sprintf("%02d:%02d", h, m)
	var dropped *Alarm
	err = p.change(ctx, func(time.Time) error {
		var kept []Alarm
		for _, a := range p.alarms {
			if a.Time == name {
				dropped = &a
				continue
			}
			kept = append(kept, a)
		}
		if dropped == nil {
			if len(kept) == 0 {
				return fmt.Errorf("not_found: no alarm at %s; none is set", name)
			}
			var set []string
			for _, a := range kept {
				set = append(set, a.Time)
			}
			return fmt.Errorf("not_found: no alarm at %s; set: %s", name, strings.Join(set, ", "))
		}
		p.alarms = kept
		return nil
	})
	if err != nil {
		return Alarm{}, err
	}
	return *dropped, nil
}

// inZone is a copy of the alarms with their moments told by the clock of loc.
func inZone(as []Alarm, loc *time.Location) []Alarm {
	out := make([]Alarm, len(as))
	for i, a := range as {
		a.At = a.At.In(loc)
		out[i] = a
	}
	return out
}

func sortAlarms(as []Alarm) {
	sort.SliceStable(as, func(i, j int) bool { return as[i].At.Before(as[j].At) })
}

// dueLocked takes the alarms whose time has come onto the screen; p.mu is
// held. It is told once and only to somebody: off, or with nobody subscribed
// to the screen, it waits, and later is told as missed.
func (p *Phone) dueLocked() bool {
	now := p.now()
	if p.power == Off || !p.watchedLocked() {
		return false
	}
	var kept []Alarm
	var rings []ring
	for _, a := range p.alarms {
		if a.At.After(now) {
			kept = append(kept, a)
			continue
		}
		if a.EveryDay { // several days missed are one: the last of them
			h, m, _ := parseClock(a.Time)
			following := next(h, m, now, p.zone)
			if last := next(h, m, following.Add(-25*time.Hour), p.zone); last.After(a.At) && !last.After(now) {
				a.At = last
			}
			again := a
			again.At = following
			kept = append(kept, again)
		}
		rings = append(rings, ring{Alarm: a, missed: now.Sub(a.At) > late, shown: time.Now()})
	}
	if len(rings) == 0 {
		return false
	}
	p.forgetLocked(time.Now())
	p.rings = append(p.rings, rings...)
	p.alarms, p.rang, p.unsaved = kept, now, true
	sortAlarms(p.alarms)
	return true
}

// watchedLocked: somebody is subscribed to the screen. A subscription is
// counted a moment after it is asked for, when the server has it.
func (p *Phone) watchedLocked() bool {
	for s := range p.srv.Sessions() {
		if at, ok := p.subs[s]; ok && time.Since(at) > 200*time.Millisecond {
			return true
		}
	}
	return false
}

func (p *Phone) subscribed(s *mcp.ServerSession, on bool) {
	live := map[*mcp.ServerSession]bool{}
	for x := range p.srv.Sessions() {
		live[x] = true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for x := range p.subs {
		if !live[x] {
			delete(p.subs, x)
		}
	}
	if on {
		p.subs[s] = time.Now()
	} else {
		delete(p.subs, s)
	}
}

// keepAlarms rings each phone's alarms at their time, until ctx ends.
func (h *Host) keepAlarms(ctx context.Context) {
	t := time.NewTicker(h.AlarmTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			for _, p := range h.all() {
				p.mu.Lock()
				rang := p.dueLocked()
				behind := p.unsaved || !p.alarmsLoaded
				p.mu.Unlock()
				if rang {
					p.push()
				}
				if behind && p.saving.TryLock() { // the network must not hold up the others' rings
					go func() {
						defer p.saving.Unlock()
						p.catchUp(ctx, h)
					}()
				}
			}
		}
	}
}

// catchUp loads or keeps what the network did not take before; p.saving is
// held.
func (p *Phone) catchUp(ctx context.Context, h *Host) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err := p.loadAlarmsLocked(ctx)
	p.mu.Lock()
	unsaved := p.unsaved
	p.mu.Unlock()
	if err == nil && unsaved {
		err = p.saveAlarmsLocked(ctx)
	}
	if err != nil && ctx.Err() == nil {
		h.Log.Warn("phone: its alarms not read or kept, tried again", "phone", p.ID, "err", err.Error())
	}
}

// alarms reads the user's alarms from its account data.
func (n *Network) alarms(ctx context.Context, u id.UserID) (alarmData, error) {
	var d alarmData
	err := n.client(u).GetAccountData(ctx, alarmsType, &d)
	if errors.Is(err, mautrix.MNotFound) {
		return alarmData{}, nil
	}
	return d, err
}

func (n *Network) setAlarms(ctx context.Context, u id.UserID, d alarmData) error {
	return n.client(u).SetAccountData(ctx, alarmsType, d)
}

// words is a duration as a person says it.
func words(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		if d == time.Minute {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", d/time.Minute)
	}
	return d.String()
}

// when is an alarm's moment in words, the day with it. On a ring it also
// tells one day's from the next: an eye passes over a screen that reads as it
// did before.
func when(a Alarm, loc *time.Location) string {
	s := a.At.In(loc).Format("Monday 2 January, 15:04")
	if a.EveryDay {
		s += ", every day"
	}
	return s
}

func writeRing(b *strings.Builder, r ring, loc *time.Location) {
	what := "Alarm"
	if r.missed {
		what = "Missed alarm"
	}
	b.WriteString("\n\n" + what + ", " + when(r.Alarm, loc) + " (set on this phone, not a message)\n  " + r.Text)
}

func writeAlarms(b *strings.Builder, title string, as []Alarm, loc *time.Location) {
	if len(as) == 0 {
		return
	}
	b.WriteString("\n\n" + title)
	for _, a := range as {
		b.WriteString("\n  " + when(a, loc) + ": " + a.Text)
	}
}

type setAlarmIn struct {
	Time     string `json:"time" jsonschema:"when it rings: HH:MM of a 24-hour clock, local time; the next time the clock shows it, today or tomorrow"`
	Text     string `json:"text" jsonschema:"a few words for whoever holds the phone then: what it is for"`
	EveryDay bool   `json:"every_day,omitempty" jsonschema:"true: every day at that time; otherwise once"`
}

type dropAlarmIn struct {
	Time string `json:"time" jsonschema:"the alarm's time, HH:MM, as it was set"`
}

// alarmOut is an alarm as set_alarm and drop_alarm answer it.
type alarmOut struct {
	Alarm
	Timezone string `json:"timezone"`
}

func (p *Phone) alarmTools() {
	mcp.AddTool(p.srv, &mcp.Tool{Name: "set_alarm", Description: "Set an alarm on the phone, once or every day: at its time the screen shows it with your words. The answer says when it will ring."},
		lit(p, func(ctx context.Context, in setAlarmIn) (*mcp.CallToolResult, *alarmOut, error) {
			a, err := p.setAlarm(ctx, in.Time, in.Text, in.EveryDay)
			if err != nil {
				return nil, nil, err
			}
			loc := p.Zone()
			a.At = a.At.In(loc)
			return says("the alarm will ring on " + when(a, loc) + ": " + a.Text), &alarmOut{Alarm: a, Timezone: loc.String()}, nil
		}))

	mcp.AddTool(p.srv, &mcp.Tool{Name: "drop_alarm", Description: "Drop an alarm set on the phone, by its time: it will not ring."},
		lit(p, func(ctx context.Context, in dropAlarmIn) (*mcp.CallToolResult, *alarmOut, error) {
			a, err := p.dropAlarm(ctx, in.Time)
			if err != nil {
				return nil, nil, err
			}
			loc := p.Zone()
			a.At = a.At.In(loc)
			return says("dropped the alarm at " + a.Time + ": " + a.Text), &alarmOut{Alarm: a, Timezone: loc.String()}, nil
		}))
}

// Zone is the phone's clock.
func (p *Phone) Zone() *time.Location {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.zone
}
