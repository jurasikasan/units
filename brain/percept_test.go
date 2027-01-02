package brain

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jurasikasan/units/shared/events"
)

const digest = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"

var t0 = time.Date(2026, 11, 27, 21, 0, 12, 500_000_000, time.UTC)

// fields is an entry as a sense puts it on its stream: the real envelope.
func fields(t *testing.T, source, typ string, data map[string]any) map[string]any {
	t.Helper()
	f, err := events.Fields(source, events.Event{Type: typ, Subject: "s-1", Data: data})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func ms(d int) time.Time { return t0.Add(time.Duration(d) * time.Millisecond) }

func stamp(t time.Time) string { return t.Format("2006-01-02T15:04:05.000Z") }

// A sense is known by its events' shape alone: any resource, any source.
func TestParseRecognitionOfAnySense(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ source, typ, channel string }{
		{"/senses/hearing", "speechrecog.recognition-complete", "hearing"},
		{"/senses/sight", "sightrecog.recognition-complete", "sight"},
		{"/senses/smell", "smellrecog.recognition-complete", "smell"},
		// A body's stream (body/): its senses' events republished from
		// /bodies/<name>/<channel> are senses like any other.
		{"/bodies/a/hearing", "speechrecog.recognition-complete", "hearing"},
		{"/bodies/a/sight", "sightrecog.recognition-complete", "sight"},
	} {
		ev, err := ParseEvent(fields(t, tc.source, tc.typ, map[string]any{
			"request_id": "r-1", "text": " hi ", "started_at": stamp(ms(0)), "ended_at": stamp(ms(600)),
		}), ms(900))
		if err != nil {
			t.Fatal(err)
		}
		if ev.Kind != Recognition || ev.Channel != tc.channel || ev.Percept.Text != "hi" {
			t.Fatalf("%s: %+v", tc.source, ev)
		}
		p := ev.Percept
		if !p.Started.Equal(ms(0)) || !p.Ended.Equal(ms(600)) || p.Sent.IsZero() || !p.Received.Equal(ms(900)) {
			t.Fatalf("times: %+v", p)
		}
	}
}

func TestParseFrame(t *testing.T) {
	t.Parallel()
	ev, err := ParseEvent(fields(t, "/senses/sight", "sightrecog.recognition-complete", map[string]any{
		"request_id": "obs-1", "text": "a corridor", "read": "EXIT", "input_type": "video",
		"started_at": stamp(ms(0)), "ended_at": stamp(ms(0)),
		"frame": map[string]any{"sha256": digest, "space": "sight", "name": "a.jpg", "content_type": "image/jpeg", "at": stamp(ms(0))},
	}), ms(10))
	if err != nil {
		t.Fatal(err)
	}
	if f := ev.Percept.Frame; f == nil || f.SHA256 != digest || f.ContentType != "image/jpeg" {
		t.Fatalf("frame: %+v", ev.Percept)
	}

	ev, err = ParseEvent(fields(t, "/senses/sight", "sightrecog.recognition-complete", map[string]any{
		"request_id": "obs-2", "text": "x", "started_at": stamp(ms(0)),
		"frame": map[string]any{"sha256": strings.ToUpper(digest)},
	}), ms(10))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Percept.Frame != nil || ev.Percept.FrameError == "" {
		t.Fatalf("a bad sha256 is no frame: %+v", ev.Percept)
	}
	if !ev.Percept.Ended.Equal(ms(0)) {
		t.Fatalf("no ended_at is a moment: %v", ev.Percept.Ended)
	}
}

func TestParseStartAndIgnored(t *testing.T) {
	t.Parallel()
	ev, err := ParseEvent(fields(t, "/senses/hearing", "speechrecog.start-of-input", map[string]any{
		"request_id": "r-1", "started_at": stamp(ms(0)),
	}), ms(0))
	if err != nil || ev.Kind != Start || ev.RequestID != "r-1" {
		t.Fatalf("%+v %v", ev, err)
	}
	ev, err = ParseEvent(fields(t, "/senses/hearing", "speechrecog.session-closed", map[string]any{"reason": "idle"}), ms(0))
	if err != nil || ev.Kind != Ignored {
		t.Fatalf("%+v %v", ev, err)
	}
	// A body's act is a percept of channel body: whose it is, the mind
	// tells by its traceparent.
	ev, err = ParseEvent(fields(t, "/bodies/a", "body.act-complete", map[string]any{"tool": "speak_aloud",
		"args": map[string]any{"text": "hi"}, "started_at": stamp(ms(0)), "ended_at": stamp(ms(500))}), ms(0))
	if err != nil || ev.Kind != BodyAct || ev.Channel != "body" || ev.Percept.Text != `did speak_aloud {"text":"hi"}` ||
		!ev.Percept.Ended.Equal(ms(500)) {
		t.Fatalf("%+v %+v %v", ev, ev.Percept, err)
	}
	ev, _ = ParseEvent(fields(t, "/bodies/a", "body.act-complete", map[string]any{"tool": "x", "is_error": true, "error": "boom"}), ms(0))
	if ev.Percept.Text != "did x {} (failed: boom)" {
		t.Fatalf("%q", ev.Percept.Text)
	}
	if _, err := ParseEvent(fields(t, "/bodies/a", "body.act-complete", map[string]any{}), ms(0)); err == nil {
		t.Fatal("an act without its tool read")
	}
}

func TestParseMalformed(t *testing.T) {
	t.Parallel()
	cases := map[string]map[string]any{
		"no source":      {"ce_type": "x.recognition-complete", "ce_id": "1", "data": "{}"},
		"no id":          {"ce_type": "x.recognition-complete", "ce_source": "/s", "data": "{}"},
		"data not json":  {"ce_type": "x.recognition-complete", "ce_source": "/s", "ce_id": "1", "data": "{"},
		"no started_at":  {"ce_type": "x.recognition-complete", "ce_source": "/s", "ce_id": "1", "data": `{"text":"hi"}`},
		"source is root": {"ce_type": "x.recognition-complete", "ce_source": "/", "ce_id": "1", "data": "{}"},
	}
	for name, f := range cases {
		if _, err := ParseEvent(f, ms(0)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// today is the line of a brain with no form.
var today *Form

func TestLine(t *testing.T) {
	t.Parallel()
	cases := []struct {
		p    Percept
		want string
	}{
		{Percept{Channel: "hearing", Started: ms(0), Text: "stop", InputType: "speech"}, `[21:00:12.500 hearing] "stop"`},
		{Percept{Channel: "sight", Started: ms(0), Text: "a person in the corridor", InputType: "video"}, `[21:00:12.500 sight] a person in the corridor`},
		{Percept{Channel: "sight", Started: ms(0), Text: "a door", Read: "EXIT"}, `[21:00:12.500 sight] a door; read: "EXIT"`},
		{Percept{Channel: "hearing", Label: "voice 1", Started: ms(0), Text: "hi", InputType: "speech"}, `[21:00:12.500 hearing, voice 1] "hi"`},
		{Percept{Channel: "sight", Started: ms(0), Cause: "recognizer-error", Frame: &Frame{}}, `[21:00:12.500 sight] (no words: recognizer-error)`},
	}
	for _, tc := range cases {
		if got := today.Line(tc.p, nil); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}

func TestSources(t *testing.T) {
	t.Parallel()
	var s Sources
	at := func(ch, from, input string) string {
		return s.Label(Percept{Channel: ch, From: from, InputType: input})
	}
	cases := []struct{ ch, from, input, want string }{
		{"hearing", "", "speech", ""},
		{"hearing", "urn:zone:tavern:bard:", "speech", "bard"},
		{"hearing", "85705989", "speech", "voice 1"},
		{"hearing", "urn:zone:tavern:fire:", "speech", "fire"},
		{"hearing", "85705989", "speech", "voice 1"},
		{"hearing", "0000abcd", "speech", "voice 2"},
		{"hearing", "urn:zone:hall:bard:", "speech", "bard 2"},
		{"hearing", "urn:zone:tavern:bard:", "speech", "bard"},
		{"sight", "urn:dev:cam:", "frame", "cam"},
		{"sight", "1234", "video", "source 1"},
		{"hearing", "urn:x:voice 9:", "speech", "voice #9"}, // a name that would pass for a nameless voice
		{"hearing", "urn:zone:inn:bard:", "speech", "bard 3"},
		{"hearing", "urn:zone:hall:bard:", "speech", "bard 2"},
		{"hearing", "urn:x:fire 2:", "speech", "fire 2"},
		{"hearing", "urn:zone:hall:fire:", "speech", "fire 3"}, // fire 2 is somebody's own name
		{"hearing", "urn:a:voice:", "speech", "voice"},
		{"hearing", "urn:b:voice:", "speech", "voice #2"}, // not the nameless voice 2
	}
	for _, c := range cases {
		if got := at(c.ch, c.from, c.input); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.ch, c.from, got, c.want)
		}
	}

	// UNIT-162: a label is the source's, not the source's on a channel.
	var u Sources
	for _, c := range []struct{ ch, from, input, want string }{
		// The location seen: its things by their short names.
		{"sight", "urn:space:shop:interier:", "video", "interier"},
		{"sight", "urn:space:shop:bolvan:", "video", "bolvan"},
		// A body heard first, then seen: one label on both channels.
		{"hearing", "urn:body:lana-kane:", "speech", "lana-kane"},
		{"sight", "urn:body:lana-kane:", "video", "lana-kane"},
		// A body appearing in the location already seen keeps its short name…
		{"sight", "urn:body:cyril-figgis:", "video", "cyril-figgis"},
		// …unless a different source has it: the first keeps it, stably.
		{"sight", "urn:body:bolvan:", "video", "bolvan 2"},
		{"hearing", "urn:body:bolvan:", "speech", "bolvan 2"},
		{"hearing", "urn:space:shop:bolvan:", "speech", "bolvan"},
		{"sight", "urn:body:lana-kane:", "video", "lana-kane"},
		// A voice with no name is one number across channels too.
		{"hearing", "85705989", "speech", "voice 1"},
		{"sight", "85705989", "video", "voice 1"},
	} {
		if got := u.Label(Percept{Channel: c.ch, From: c.from, InputType: c.input}); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.ch, c.from, got, c.want)
		}
	}

	// A restarted brain numbers on after what its memory holds.
	var r Sources
	r.Recalled(sendersOf([]Entry{{Content: []Block{{Type: "text", Text: `[21:00:12.500 hearing, voice 3] "hi"`}}},
		{Content: []Block{{Type: "text", Text: `[21:00:13.000 hearing, bard] "x"`}}}}, "me"))
	if got := r.Label(Percept{Channel: "hearing", From: "abcd0001", InputType: "speech"}); got != "voice 4" {
		t.Fatalf("after recall of voice 3: %q", got)
	}
}

// UNIT-262: whom a label names is remembered: a brain made anew calls a named
// sender as its memory does, whichever it perceives first, and nobody else so.
func TestLabelsOutliveTheBrain(t *testing.T) {
	t.Parallel()
	const sofia, tokyo, kyiv = "urn:space:sofia:sign:", "urn:space:tokyo:sign:", "urn:space:kyiv:sign:"
	var s Sources
	var memory []Entry
	perceive := func(s *Sources, from string) string {
		p := Percept{Channel: "sight", From: from, InputType: "description"}
		p.Label = s.Label(p)
		note, _ := noteOf(p).block()
		memory = append(memory, Entry{Content: []Block{{Type: "text", Text: "x"}, note}})
		return p.Label
	}
	for _, c := range [][2]string{{sofia, "sign"}, {tokyo, "sign 2"}, {"85705989", "source 1"}} {
		if got := perceive(&s, c[0]); got != c[1] {
			t.Fatalf("%s: %q, want %q", c[0], got, c[1])
		}
	}
	if strings.Contains(string(memory[2].Content[1].Data), "85705989") {
		t.Fatalf("a sender with no name is not known again: %s", memory[2].Content[1].Data)
	}
	// Written before sources were noted: a label of nobody known.
	old, _ := json.Marshal(perceptNote{Sender: "door"})
	memory = append(memory, Entry{Content: []Block{{Type: "text", Text: "x"}, {Type: "data", Schema: perceptSchema, Data: old}}})

	var anew Sources
	anew.Recalled(sendersOf(memory, "me"))
	for _, c := range [][2]string{{kyiv, "sign 3"}, {tokyo, "sign 2"}, {sofia, "sign"}, {"85705989", "source 2"}, {"urn:space:sofia:door:", "door"}} {
		if got := perceive(&anew, c[0]); got != c[1] {
			t.Fatalf("made anew, %s: %q, want %q", c[0], got, c[1])
		}
	}
	anew.Recalled([]perceptNote{{Sender: "sign", Source: "urn:x:sign:"}, {Sender: "gate", Source: sofia}})
	if got := perceive(&anew, sofia); got != "sign" {
		t.Fatalf("recall changed a label given: %q", got)
	}
	if got := perceive(&anew, "urn:x:sign:"); got != "sign 4" {
		t.Fatalf("a label given twice: %q", got)
	}
}

func TestParseSource(t *testing.T) {
	t.Parallel()
	ev, err := ParseEvent(fields(t, "/bodies/a/hearing", "speechrecog.recognition-complete", map[string]any{
		"request_id": "r", "text": "hi", "source": "urn:zone:tavern:bard:", "started_at": "2026-11-29T06:21:38.862Z"}), ms(0))
	if err != nil || ev.Percept.From != "urn:zone:tavern:bard:" {
		t.Fatalf("%+v %v", ev.Percept, err)
	}
}

// A recognition with no words is told in a line from its input_type and its
// documented scalar fields (UNIT-219); arrays never go; a voice's embedding
// is empty; speech and sight with no words stay empty.
func TestToldWithoutWords(t *testing.T) {
	t.Parallel()
	cases := []struct {
		typ  string
		data map[string]any
		end  int
		want string
	}{
		{"dtmfrecog.recognition-complete", map[string]any{"input_type": "dtmf", "digits": "1234#"}, 900, `[21:00:12.500 hearing, source 1] dtmf: 1234#`},
		{"tonerecog.recognition-complete", map[string]any{"input_type": "tones", "tone": "busy", "cycles": 3,
			"cadence": []any{map[string]any{"hz": []any{425}}}}, 3000, `[21:00:12.500 hearing, source 1] tones: busy, 3 cycles`},
		{"levelrecog.recognition-complete", map[string]any{"input_type": "level", "finding": "silence", "level_dbfs": -70.0}, 4200, `[21:00:12.500 hearing, source 1] level: silence, 4.2s`},
		{"levelrecog.recognition-complete", map[string]any{"input_type": "level", "finding": "level", "level_dbfs": -38.04, "peak_dbfs": -30}, 1000, `[21:00:12.500 hearing, source 1] level: -38 dBFS (peak -30)`},
		{"soundrecog.recognition-complete", map[string]any{"input_type": "sound", "sound": "music", "score": 0.823, "peak_score": 0.9, "windows": 4, "model": "yamnet"}, 2000, `[21:00:12.500 hearing, source 1] sound: music 0.82`},
		{"qualityrecog.recognition-complete", map[string]any{"input_type": "quality", "lost": 3, "expected": 150, "received": 147, "jitter_ms": 12.4, "late": 0, "final": false}, 5000, `[21:00:12.500 hearing, source 1] quality: lost 3/150, jitter 12 ms`},
		{"smellrecog.recognition-complete", map[string]any{"input_type": "smell", "odour": "smoke", "ppm": 40, "strong": true, "trace": []any{1, 2}, "where": map[string]any{"x": 1}}, 0, `[21:00:12.500 hearing, source 1] smell: odour=smoke, ppm=40, strong=true`},
	}
	for _, tc := range cases {
		data := map[string]any{"request_id": "r", "source": "85705989", "completion_cause": "success",
			"started_at": stamp(ms(0)), "ended_at": stamp(ms(tc.end))}
		for k, v := range tc.data {
			data[k] = v
		}
		ev, err := ParseEvent(fields(t, "/bodies/a/hearing", tc.typ, data), ms(0))
		if err != nil {
			t.Fatal(err)
		}
		p := *ev.Percept
		if p.Empty() {
			t.Fatalf("%s: empty", tc.typ)
		}
		var s Sources
		p.Label = s.Label(p)
		if got := today.Line(p, nil); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
	for _, data := range []map[string]any{
		{"input_type": "voice", "model": "ecapa", "dim": 192, "embedding": []any{0.1, 0.2}},
		{"input_type": "speech", "confidence": 0.1},
		{"input_type": "video"},
		{"lost": 3},                            // no input type: nothing to tell it by
		{"input_type": "smell", "x": []any{1}}, // nothing scalar
	} {
		data["request_id"], data["started_at"] = "r", stamp(ms(0))
		ev, err := ParseEvent(fields(t, "/senses/hearing", "xrecog.recognition-complete", data), ms(0))
		if err != nil {
			t.Fatal(err)
		}
		if !ev.Percept.Empty() {
			t.Errorf("%v: told %q", data, ev.Percept.Told)
		}
	}
}
