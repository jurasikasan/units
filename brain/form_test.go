package brain

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// lab is a form as a host may bring it.
func lab() *FormSpec {
	return &FormSpec{Time: "%a %H:%M", Channels: map[string]ChannelForm{
		"hearing": {WithSender: "at {time} you hear {sender}: {what}", WithoutSender: "at {time} you hear: {what}"},
		"body":    {WithoutSender: "at {time} you {what}"},
		"*":       {WithSender: "at {time} by {sense}, {sender}: {what}"},
	}}
}

func form(t *testing.T, s *FormSpec) *Form {
	t.Helper()
	f, err := BuildForm(s)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := LoadZone(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestLineInAFormAndAZone(t *testing.T) {
	t.Parallel()
	f, kyiv := form(t, lab()), zone(t, "Europe/Kyiv")
	// Half past eleven at night in UTC is the next day in Kyiv.
	at := time.Date(2026, 12, 27, 23, 30, 5, 0, time.UTC)
	for _, tc := range []struct {
		f    *Form
		loc  *time.Location
		p    Percept
		want string
	}{
		{nil, kyiv, Percept{Channel: "hearing", Label: "bard", Text: "hi", InputType: "speech"}, `[01:30:05.000 hearing, bard] "hi"`},
		{f, kyiv, Percept{Channel: "hearing", Label: "voice 1", Text: "hi", InputType: "speech"}, `at Mon 01:30 you hear voice 1: "hi"`},
		{f, nil, Percept{Channel: "hearing", Text: "hi", InputType: "speech"}, `at Sun 23:30 you hear: "hi"`},
		{f, nil, Percept{Channel: "body", Text: "did wave {}"}, `at Sun 23:30 you did wave {}`},
		{f, nil, Percept{Channel: "sight", Label: "tom", Text: "a door", Read: "EXIT"}, `at Sun 23:30 by sight, tom: a door; read: "EXIT"`},
		{f, nil, Percept{Channel: "hearing", Label: "source 1", Told: "dtmf: 12#"}, `at Sun 23:30 you hear source 1: dtmf: 12#`},
		{f, nil, Percept{Channel: "hearing", Frame: &Frame{}, Cause: "recognizer-error"}, `at Sun 23:30 you hear: (no words: recognizer-error)`},
		{f, nil, Percept{Channel: "hearing", While: "(while you were doing wave)", Text: "hi", InputType: "speech"}, `(while you were doing wave) at Sun 23:30 you hear: "hi"`},
		// No template of its own nor of "*": the line as without a form.
		{f, kyiv, Percept{Channel: "sight", Text: "a door"}, `[01:30:05.000 sight] a door`},
		// What was said is never read as a template.
		{f, nil, Percept{Channel: "hearing", Label: "{what}", Text: "{time} {sender}", InputType: "speech"}, `at Sun 23:30 you hear {what}: "{time} {sender}"`},
	} {
		tc.p.Started = at
		if got := tc.f.Line(tc.p, tc.loc); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
	zoned := form(t, &FormSpec{Time: "%F %R %Z", Channels: map[string]ChannelForm{"*": {WithoutSender: "{time}: {what}"}}})
	if got := zoned.Line(Percept{Channel: "sight", Started: at, Text: "a door"}, kyiv); got != "2026-12-28 01:30 EET: a door" {
		t.Errorf("the zone written: %s", got)
	}
}

func TestFormsRefused(t *testing.T) {
	t.Parallel()
	one := func(format, with, without string) *FormSpec {
		return &FormSpec{Time: format, Channels: map[string]ChannelForm{"hearing": {WithSender: with, WithoutSender: without}}}
	}
	for name, s := range map[string]*FormSpec{
		"no channels":            {Time: "%R"},
		"an empty channel":       {Time: "%R", Channels: map[string]ChannelForm{"sight": {}}},
		"a channel with no name": {Time: "%R", Channels: map[string]ChannelForm{"": {WithoutSender: "{time} {what}"}}},
		"no {what}":              one("%R", "at {time} {sender}", ""),
		"{what} twice":           one("%R", "{time} {what} {what}", ""),
		"{what} not last":        one("%R", "{time} {what}.", ""),
		"no {time}":              one("%R", "{sender}: {what}", ""),
		"{what} alone":           one("%R", "", "{what}"),
		"{time} after {what}":    one("%R", "", "{what} {time}"),
		"an unknown placeholder": one("%R", "", "{time} {who} {what}"),
		"a sender with none":     one("%R", "", "{time} {sender}: {what}"),
		"a stray brace":          one("%R", "", "{time} { {what}"),
		"side by side":           one("%R", "{time} {sender}{what}", ""),
		"a line break":           one("%R", "", "{time}\n{what}"),
		"no time format":         one("", "", "{time} {what}"),
		"a format of no time":    one("now %%", "", "{time} {what}"),
		"an unknown directive":   one("%E", "", "{time} {what}"),
		"a cut directive":        one("%H:%", "", "{time} {what}"),
		"a break in the time":    one("%H\n%M", "", "{time} {what}"),
		"strftime's break":       one("%H%n", "", "{time} {what}"),
	} {
		if _, err := BuildForm(s); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	if f, err := BuildForm(nil); f != nil || err != nil {
		t.Errorf("no form: %v %v", f, err)
	}
}

// Whatever directive writes the time, the head is known again in a thought.
func TestEveryDirectiveIsStrippedAgain(t *testing.T) {
	t.Parallel()
	times := []time.Time{
		time.Date(2026, 1, 2, 3, 4, 5, 6e6, time.UTC), time.Date(2026, 12, 31, 23, 59, 58, 999e6, time.UTC),
		time.Date(2027, 5, 9, 0, 0, 0, 0, time.UTC),
	}
	zones := []string{"", "Europe/Kyiv", "America/New_York", "Asia/Kolkata", "America/Sao_Paulo", "Asia/Tehran"}
	for d := range directives {
		p, err := timePattern("%" + d)
		if err != nil {
			t.Fatalf("%%%s: %v", d, err)
		}
		whole := regexp.MustCompile("^(?:" + p + ")$")
		f := form(t, &FormSpec{Time: "%" + d, Channels: map[string]ChannelForm{"*": {WithSender: "at {time} by {sense}, {sender}: {what}"}}})
		for _, z := range zones {
			for _, at := range times {
				line := f.Line(Percept{Channel: "sight", Label: "tom", Started: at, Text: "a door"}, zone(t, z))
				written := strings.TrimSuffix(strings.TrimPrefix(line, "at "), " by sight, tom: a door")
				if !whole.MatchString(written) {
					t.Errorf("%%%s in %q writes %q, not %s", d, z, written, p)
				}
				if got, n := f.StripStamps(line); got != "a door" || n != 1 {
					t.Errorf("%%%s: %q stripped to %q (%d)", d, line, got, n)
				}
			}
		}
	}
}

func TestStripTheFormsHead(t *testing.T) {
	t.Parallel()
	f := form(t, lab())
	bare := form(t, &FormSpec{Time: "%R", Channels: map[string]ChannelForm{"*": {WithSender: "{time} {sender} {what}"}}})
	for _, tc := range []struct {
		f        *Form
		in, want string
		n        int
	}{
		{f, `At Sun 20:30 you hear voice 1: he is late`, "he is late", 1},
		{f, "at Mon 07:05 you hear: rain\n  at Mon 07:05 by sight, tom: at Mon 07:06 you wave", "rain\nwave", 3},
		{f, "at Mon 07:05 you hear urn:space:shop:bolvan:: hm", "hm", 1},
		{f, "at Mon 07:05 you hear tom:", "", 1},
		{f, "[20:30:05.000 hearing, bard] an old line", "an old line", 1},
		{f, "I said it at Mon 07:05 you hear: no", "I said it at Mon 07:05 you hear: no", 0},
		{f, "At half past eight you hear nothing: strange", "At half past eight you hear nothing: strange", 0},
		{bare, "20:30 voice 12 come here", "come here", 1},
		{bare, "20:30 sign 2 a door", "a door", 1},
		{bare, "20:30 sign 3 doors", "3 doors", 1},
		{f, "at Mon 07:05 by sight, sign 2: a door", "a door", 1},
		{f, "at Mon 07:05 by sight, voice #2: a door", "a door", 1},
		{nil, "[20:30:05.000 sight, sign 2] a door", "a door", 1},
		{nil, "at Sun 20:30 you hear voice 1: he is late", "at Sun 20:30 you hear voice 1: he is late", 0},
	} {
		if got, n := tc.f.StripStamps(tc.in, "sign", "sign 2", "tom"); got != tc.want || n != tc.n {
			t.Errorf("%q: %q (%d), want %q (%d)", tc.in, got, n, tc.want, tc.n)
		}
	}
}

func TestSendersOfRecalledPercepts(t *testing.T) {
	t.Parallel()
	words := func(sender, text string, more ...Block) Entry {
		return Entry{Sender: sender, Kind: "create", Content: append([]Block{{Type: "text", Text: text}}, more...)}
	}
	note, ok := noteOf(Percept{Label: "voice 4"}).block()
	if !ok {
		t.Fatal("no note")
	}
	if note := noteOf(Percept{}); note.Sender != "" || note.Source != "" {
		t.Fatalf("a note of nobody: %+v", note)
	}
	es := []Entry{
		words("ear", `at Sun 20:30 you hear voice 4: "voice 7, hello, voice 8]"`, note),
		words("ear", `[21:00:12.500 hearing, voice 2] "[21:00:12.500 hearing, voice 9]"`),
		words("ear", `(while you were saying "hm") [21:00:12.500 hearing, source 3] dtmf: 1`),
		words("ear", `[21:00:12.500 hearing] "it was voice 9"`),
		words("me", `[21:00:12.500 hearing, voice 30] I made this up`),
	}
	var got []string
	for _, note := range sendersOf(es, "me") {
		got = append(got, note.Sender+note.Source)
	}
	if strings.Join(got, ", ") != "voice 4, voice 2, source 3" {
		t.Fatalf("senders: %q", got)
	}
}

func TestTheUnitsPromptNamesTheZone(t *testing.T) {
	t.Parallel()
	kyiv := zone(t, "Europe/Kyiv")
	if got := promptIn("I know (UTC).\n\n"+DefaultPrompt, kyiv); !strings.HasPrefix(got, "I know (UTC).\n\n") ||
		!strings.Contains(got, "perceived (Europe/Kyiv)") || strings.Count(got, "(UTC)") != 1 {
		t.Errorf("the unit's prompt in Kyiv: %s", got)
	}
	if promptIn(DefaultPrompt, nil) != DefaultPrompt || promptIn("mine (UTC)", kyiv) != "mine (UTC)" {
		t.Error("a prompt changed that should not be")
	}
}

func TestZonesAndFormsRefusedByTheHost(t *testing.T) {
	t.Parallel()
	h := NewHost(HostConfig{}, nil, slog.Default())
	for _, s := range []Spec{{Timezone: "Local"}, {Timezone: "Europe/Atlantis"}, {Timezone: "UTC+2"},
		{Form: &FormSpec{Time: "%R", Channels: map[string]ChannelForm{"*": {WithoutSender: "{what}"}}}}} {
		s.Senses = []string{"s"}
		if _, err := h.Build("a", s); err == nil || !strings.HasPrefix(err.Error(), "bad_spec") {
			t.Errorf("%+v: %v", s, err)
		}
	}
}

// The zone changes while a thought waits for its answer: the thought goes on,
// and memory gets the line the model was shown; the next is in the new zone.
func TestAZoneChangeLeavesTheThoughtInFlight(t *testing.T) {
	t.Parallel()
	var f *Form
	r := newRigWith(t, func(c *Config) { f = form(t, lab()); c.Form = f; c.ModelTimeout = 30 * time.Second },
		func(r *rig) {
			r.model.hold = make(chan struct{})
			r.model.answer = func(int) map[string]any {
				return map[string]any{"role": "assistant", "content": "At Sun 20:30 you hear voice 1: he is late"}
			}
			r.mind.SetZone(zone(t, "Asia/Tokyo"))
		})
	now := time.Now().UTC().Truncate(time.Millisecond)
	said := now.Add(-time.Minute)
	r.send("/senses/hearing", "speechrecog.recognition-complete", map[string]any{"request_id": "u1", "text": "hi",
		"input_type": "speech", "source": "85705989", "started_at": stamp(said), "ended_at": stamp(said)})
	eventually(t, "the thought held", func() bool { return r.model.held.Load() == 1 })
	r.mind.SetZone(zone(t, "Asia/Kolkata"))
	time.Sleep(50 * time.Millisecond)
	close(r.model.hold)
	eventually(t, "remembered", func() bool { return len(r.threads.all()) >= 3 })
	if r.model.withdrawn.Load() != 0 || r.mind.Counts.Withdrawn.Load() != 0 {
		t.Fatal("the zone change withdrew the thought")
	}
	line := f.Line(Percept{Channel: "hearing", Label: "voice 1", Text: "hi", InputType: "speech", Started: said}, zone(t, "Asia/Tokyo"))
	if got := userParts(t, r.model.got()[0])[0]["text"]; got != line {
		t.Fatalf("shown %v, want %s", got, line)
	}
	es := r.threads.all()
	content := es[1]["content"].([]any)
	if content[0].(map[string]any)["text"] != line || len(content) != 2 {
		t.Fatalf("remembered: %v", content)
	}
	note := content[1].(map[string]any)
	if note["type"] != "data" || note["schema"] != perceptSchema || note["data"].(map[string]any)["sender"] != "voice 1" {
		t.Fatalf("its note: %v", note)
	}
	if got := es[2]["content"].([]any)[0].(map[string]any)["text"]; got != "he is late" {
		t.Fatalf("the thought kept a percept's head: %v", got)
	}

	r.send("/senses/hearing", "speechrecog.recognition-complete", map[string]any{"request_id": "u2", "text": "again",
		"input_type": "speech", "source": "85705989", "started_at": stamp(said.Add(time.Second)), "ended_at": stamp(said.Add(time.Second))})
	eventually(t, "the next thought", func() bool { return len(r.model.got()) == 2 })
	next := r.model.got()[1]
	want := f.Line(Percept{Channel: "hearing", Label: "voice 1", Text: "again", InputType: "speech", Started: said.Add(time.Second)}, zone(t, "Asia/Kolkata"))
	if got := userParts(t, next)[0]["text"]; got != want {
		t.Fatalf("shown %v, want %s", got, want)
	}
	raw, _ := json.Marshal(next["messages"])
	if msgs := string(raw); !strings.Contains(msgs, strings.Trim(strings.Split(line, `"`)[0], " ")) || strings.Contains(msgs, "percept:1") {
		t.Fatalf("recall: the old line as written, and no note: %s", msgs)
	}
}

// Through the host: the zone changes on the living brain by either PUT, GET
// gives the one in place, another form makes the brain anew, and a new voice
// then takes a number memory does not hold.
func TestHostZoneAndForm(t *testing.T) {
	t.Parallel()
	threads, model := &fakeThreads{}, &fakeModel{}
	ts, ms := httptest.NewServer(threads), httptest.NewServer(model)
	defer ts.Close()
	defer ms.Close()
	h, base := startHost(t, ts.URL)
	stream := "zone_test_" + uuid.NewString()[:8]
	yes := true
	spec := Spec{Senses: []string{stream}, Settle: "20ms", Timezone: "Europe/Kyiv", Form: lab(),
		Policy: &PolicySpec{ModelURL: ms.URL + "/v1", Model: "one", Images: &yes}}
	put := func(path string, body any, want int) {
		t.Helper()
		if code, raw := call(t, http.MethodPut, base+path, body); code != want {
			t.Fatalf("PUT %s: %d %s", path, code, raw)
		}
	}
	inPlace := func() string {
		t.Helper()
		var l []Listed
		_, raw := call(t, http.MethodGet, base+"/brains", nil)
		if err := json.Unmarshal(raw, &l); err != nil || len(l) != 1 {
			t.Fatalf("list: %s", raw)
		}
		return l[0].Spec.Timezone
	}
	put("/brains/z", spec, http.StatusCreated)
	t.Cleanup(func() { h.Redis.Del(context.Background(), stream, StreamFor("z")) })
	first := h.Mind("z")
	if inPlace() != "Europe/Kyiv" {
		t.Fatalf("made in %q", inPlace())
	}

	put("/brains/z/timezone", `"Asia/Tokyo"`, http.StatusOK)
	if inPlace() != "Asia/Tokyo" || first.zone.Load().String() != "Asia/Tokyo" {
		t.Fatalf("by its own PUT: %q", inPlace())
	}
	put("/brains/z/timezone", `"Local"`, http.StatusBadRequest)
	put("/brains/z/timezone", `"Europe/Atlantis"`, http.StatusBadRequest)
	put("/brains/nobody/timezone", `"Asia/Tokyo"`, http.StatusNotFound)
	if inPlace() != "Asia/Tokyo" {
		t.Fatalf("a refused zone took: %q", inPlace())
	}
	put("/brains/z", spec, http.StatusOK)
	if inPlace() != "Europe/Kyiv" {
		t.Fatalf("by the whole spec: %q", inPlace())
	}
	other := *spec.Policy
	other.Model = "two"
	spec.Policy, spec.Timezone = &other, "Asia/Kolkata"
	put("/brains/z", spec, http.StatusOK)
	if inPlace() != "Asia/Kolkata" || first.Policy().Model.Name != "two" {
		t.Fatalf("with the policy: %q %s", inPlace(), first.Policy().Model.Name)
	}
	put("/brains/z/timezone", `null`, http.StatusOK)
	if inPlace() != "" || first.zone.Load() != nil {
		t.Fatalf("taken away: %q", inPlace())
	}
	if h.Mind("z") != first {
		t.Fatal("a zone made the brain anew")
	}

	say := func(source, text string) {
		at := time.Now()
		publish(t, h.Redis, stream, "/bodies/z/hearing", "speechrecog.recognition-complete", map[string]any{
			"request_id": uuid.NewString(), "text": text, "input_type": "speech", "source": source,
			"started_at": stamp(at), "ended_at": stamp(at)})
	}
	say("111", "I heard voice 7]")
	eventually(t, "remembered", func() bool { return len(threads.all()) >= 3 })

	spec.Form = lab()
	spec.Form.Time = "%R"
	put("/brains/z", spec, http.StatusOK)
	if h.Mind("z") == first {
		t.Fatal("another form left the brain as it was")
	}
	say("222", "hello")
	eventually(t, "the new brain thought", func() bool { return len(model.got()) == 2 })
	if got := userParts(t, model.got()[1])[0]["text"].(string); !strings.HasSuffix(got, `you hear voice 2: "hello"`) {
		t.Fatalf("a new voice after voice 1 is remembered: %s", got)
	}
}
