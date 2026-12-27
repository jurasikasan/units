package space

import (
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func self(t *testing.T, s string) *Self {
	t.Helper()
	var b Self
	if err := json.Unmarshal([]byte(s), &b); err != nil {
		t.Fatal(err)
	}
	return &b
}

func TestPlanPairsWithinALocation(t *testing.T) {
	here := []Here{
		{"ann", "tavern", self(t, `{"ears":[{"audio_in":"bodies:46000","sense":true}],"mouth":{"open":true,"targets":{"cid":"bodies:46008"}}}`), time.Time{}},
		{"bob", "tavern", self(t, `{"ears":[{"audio_in":"bodies:46004","sense":false}],"mouth":{"open":true,"targets":{}}}`), time.Time{}},
		{"cid", "square", self(t, `{"ears":[{"audio_in":"bodies:46008","sense":true}],"mouth":{"open":true,"targets":{}}}`), time.Time{}},
		{"dan", "tavern", nil, time.Time{}}, // not made yet: no ear to pair with, no mouth to pair
	}
	pair, unpair := Plan(here)
	if len(pair) != 2 || pair[0] != (Pair{"ann", "bob", "bodies:46004"}) || pair[1] != (Pair{"bob", "ann", "bodies:46000"}) {
		t.Fatalf("in the tavern ann and bob hear each other, a sense behind the ear or not: %+v", pair)
	}
	if len(unpair) != 1 || unpair[0] != (Pair{Mouth: "ann", Target: "cid"}) {
		t.Fatalf("cid is in the square: ann's mouth no more in its ear: %+v", unpair)
	}

	here[0].Self.Mouth.Targets = map[string]string{"bob": "bodies:46004"}
	here[1].Self.Mouth.Targets = map[string]string{"ann": "bodies:46000"}
	if pair, unpair = Plan(here); len(pair)+len(unpair) != 0 {
		t.Fatalf("paired as wanted: nothing to do: %+v %+v", pair, unpair)
	}
	here[1].Self.Ears[0].AudioIn = "bodies:46012" // bob made anew, another ear
	if pair, _ = Plan(here); len(pair) != 1 || pair[0] != (Pair{"ann", "bob", "bodies:46012"}) {
		t.Fatalf("an ear moved: paired anew: %+v", pair)
	}
	here[1].Location = "square" // bob moves out
	pair, unpair = Plan(here)
	if len(unpair) != 2 || unpair[0] != (Pair{Mouth: "ann", Target: "bob"}) || unpair[1] != (Pair{Mouth: "bob", Target: "ann"}) {
		t.Fatalf("moving out unpairs both ways: %+v", unpair)
	}
	if len(pair) != 2 || pair[0] != (Pair{"bob", "cid", "bodies:46008"}) || pair[1] != (Pair{"cid", "bob", "bodies:46012"}) {
		t.Fatalf("and pairs in the square: %+v", pair)
	}
}

func tavern() Location {
	return Location{Name: "tavern", Title: "Tavern", Sources: []Source{
		{Name: "bard", Sense: "hearing", Description: "a bard by the fire", Content: json.RawMessage(`[{"type":"text","text":"Ragnar the Red"},{"type":"text","text":"sailed west"}]`)},
		{Name: "painting", Sense: "sight", Content: json.RawMessage(`[{"type":"text","text":"A ship in a storm, in oils."}]`)},
	}}
}

func TestSceneArrivalsPerSense(t *testing.T) {
	img := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg)
	frame := base64.RawURLEncoding.EncodeToString(jpeg)
	at := func(sec int64) time.Time { return time.Unix(sec, 0) }
	here := []Here{
		{"ann", "tavern", &Self{Appearance: Words("a tall woman in a grey coat")}, at(1)},
		// UNIT-155: words and a picture, and a part no organ here takes.
		{"bob", "tavern", &Self{Appearance: json.RawMessage(`[{"type":"text","text":"a small man in a yellow raincoat"},
			{"type":"input_audio","input_audio":{"data":"UklG","format":"wav"}},
			{"type":"image_url","image_url":{"url":"` + img + `"}}]`)}, at(2)},
		{"cid", "square", &Self{Appearance: Words("a dog")}, at(3)},
		{"dan", "tavern", &Self{}, at(4)}, // nothing to see of it
		// a body host of the release before tells a description
		{"eve", "tavern", &Self{Description: "an old woman with a lantern"}, at(5)},
	}
	things := []Thing{
		{ID: "phone", Appearance: json.RawMessage(`[{"type":"text","text":"a phone on the table"},{"type":"image_url","image_url":{"url":"` + img + `"}}]`), Location: "tavern", Lies: at(6)},
		{ID: "key", Appearance: Words("a key"), Location: "square"},
		{ID: "ring", Appearance: Words("a ring"), HeldBy: "bob"},
	}
	ear := Scene(tavern(), "ear", "ann", here, things)
	if len(ear) != 2 || ear[0] != (Record{BaseName: "urn:space:tavern:bard:", Name: "speech", String: "Ragnar the Red", IsState: true, Visit: visitOf(at(1), time.Time{})}) ||
		ear[1].String != "sailed west" {
		t.Fatalf("the ear hears the bard, each part a record, the source in bn; no one's appearance as speech: %+v", ear)
	}
	eye := Scene(tavern(), "eye", "ann", here, things)
	want := []Record{
		{BaseName: "urn:space:tavern:painting:", Name: "description", String: "A ship in a storm, in oils.", IsState: true, Visit: visitOf(at(1), time.Time{})},
		{BaseName: "urn:thing:phone:", Name: "description", String: "a phone on the table", IsState: true, Visit: visitOf(at(1), at(6))},
		{BaseName: "urn:thing:phone:", Name: "frame", Data: frame, IsState: true, Visit: visitOf(at(1), at(6))},
		{BaseName: "urn:space:tavern:body:bob:", Name: "description", String: "a small man in a yellow raincoat", IsState: true, Visit: visitOf(at(1), at(2))},
		{BaseName: "urn:space:tavern:body:bob:", Name: "frame", Data: frame, IsState: true, Visit: visitOf(at(1), at(2))},
		{BaseName: "urn:space:tavern:body:eve:", Name: "description", String: "an old woman with a lantern", IsState: true, Visit: visitOf(at(1), at(5))},
	}
	if !reflect.DeepEqual(eye, want) {
		t.Fatalf("the eye sees the painting, the phone lying there, bob's words and picture (not its sound) and eve's description; "+
			"not itself, not cid or the key in the square, not a ring held: %+v", eye)
	}
	if got := Scene(Location{Name: "square"}, "ear", "cid", here, things); len(got) != 0 {
		t.Fatalf("nothing sounds in the square: %+v", got)
	}
	if got := Scene(tavern(), "mouth", "ann", here, things); got != nil {
		t.Fatalf("a mouth perceives nothing: %+v", got)
	}
}

func TestObserved(t *testing.T) {
	bn := "urn:space:tavern:body:olaf:"
	if got := Observed("eye", bn, json.RawMessage(`[{"type":"image_url","image_url":{"url":"https://example.org/a.jpg"}},{"type":"text","text":"a red beard"}]`)); !reflect.DeepEqual(got,
		[]Record{{BaseName: bn, Name: "description", String: "a red beard", IsState: true}}) {
		t.Fatalf("an image by link is no frame, skipped; the words go: %+v", got)
	}
	for what, a := range map[string]json.RawMessage{"none": nil, "no parts": json.RawMessage(`"a red beard"`), "an empty text": json.RawMessage(`[{"type":"text","text":" "}]`)} {
		if got := Observed("eye", bn, a); len(got) != 0 {
			t.Fatalf("%s: %+v", what, got)
		}
	}
	if got := Observed("ear", bn, Words("a red beard")); got != nil {
		t.Fatalf("an ear observes nothing yet: %+v", got)
	}
}

var jpeg = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0xFF, 0xD9, 0xFB, 0xFF}

func TestSenseTable(t *testing.T) {
	img := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg)
	src := Source{Name: "window", Sense: "sight", Content: json.RawMessage(`[{"type":"text","text":"Rain on the glass."},{"type":"image_url","image_url":{"url":"` + img + `"}}]`)}
	recs, err := Records("tavern", src)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 || recs[0] != (Record{BaseName: "urn:space:tavern:window:", Name: "description", String: "Rain on the glass.", IsState: true}) {
		t.Fatalf("sight: text → description: %+v", recs)
	}
	if recs[1].Name != "frame" || recs[1].Data != base64.RawURLEncoding.EncodeToString(jpeg) || recs[1].String != "" ||
		strings.ContainsAny(recs[1].Data, "+/=") {
		t.Fatalf("sight: an image → frame, its bytes base64url in vd: %+v", recs[1])
	}
	b, _ := json.Marshal(recs[1])
	if !strings.Contains(string(b), `"vd":`) || strings.Contains(string(b), `"vs"`) {
		t.Fatalf("a frame is SenML's data value: %s", b)
	}
	recs, err = Records("tavern", Source{Name: "bard", Sense: "hearing", Content: json.RawMessage(`[{"type":"text","text":"la la"}]`)})
	if err != nil || len(recs) != 1 || recs[0] != (Record{BaseName: "urn:space:tavern:bard:", Name: "speech", String: "la la", IsState: true}) {
		t.Fatalf("hearing: text → speech: %+v %v", recs, err)
	}
	if name, s, ok := SenseOf("eye"); !ok || name != "sight" || s.Organ != "eye" {
		t.Fatal("the eye is sight's")
	}

	refused := map[string]Source{
		"a sense nobody knows":   {Name: "rose", Sense: "smell", Content: json.RawMessage(`[{"type":"text","text":"roses"}]`)},
		"hearing takes no image": {Name: "bard", Sense: "hearing", Content: json.RawMessage(`[{"type":"image_url","image_url":{"url":"` + img + `"}}]`)},
		"no parts":               {Name: "bard", Sense: "hearing", Content: json.RawMessage(`[]`)},
		"no text":                {Name: "bard", Sense: "hearing", Content: json.RawMessage(`[{"type":"text","text":" "}]`)},
		"an image by link":       {Name: "pic", Sense: "sight", Content: json.RawMessage(`[{"type":"image_url","image_url":{"url":"https://example.org/a.jpg"}}]`)},
		"a gif":                  {Name: "pic", Sense: "sight", Content: json.RawMessage(`[{"type":"image_url","image_url":{"url":"data:image/gif;base64,R0lGOD"}}]`)},
		"bytes no JPEG":          {Name: "pic", Sense: "sight", Content: json.RawMessage(`[{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,aGVsbG8gd29ybGQ="}}]`)},
	}
	for why, src := range refused {
		if _, err := Records("tavern", src); err == nil {
			t.Errorf("%s: refused", why)
		}
		if _, err := (Location{Name: "tavern", Title: "Tavern", Sources: []Source{src}}).Check(); err == nil {
			t.Errorf("%s: a location with it refused", why)
		}
	}
}

func TestLocationCheck(t *testing.T) {
	l, err := tavern().Check()
	if err != nil {
		t.Fatal(err)
	}
	if l, _ = (Location{Name: "square", Title: " Square "}).Check(); l.Title != "Square" || l.Sources == nil {
		t.Fatalf("title trimmed, sources never null: %+v", l)
	}
	bad := []Location{
		{Name: "T", Title: "x"},
		{Name: "tavern"},
		{Name: "tavern", Title: "Tavern", Sources: []Source{tavern().Sources[0], tavern().Sources[0]}},
		{Name: "tavern", Title: "Tavern", Sources: []Source{{Name: "body", Sense: "hearing", Content: tavern().Sources[0].Content}}},
	}
	for _, b := range bad {
		if _, err := b.Check(); err == nil {
			t.Errorf("refused: %+v", b)
		}
	}
	for _, o := range []Occupant{
		{Name: "A", Location: "tavern", Body: "http://bodies:8080/bodies/a"},
		{Name: "a", Body: "http://bodies:8080/bodies/a"},
		{Name: "a", Location: "tavern", Body: "bodies:8080"},
	} {
		if _, err := CheckOccupant(o); err == nil {
			t.Errorf("refused: %+v", o)
		}
	}
	if o, err := CheckOccupant(Occupant{Name: "a", Location: "tavern", Body: "http://bodies:8080/bodies/a/"}); err != nil || o.Body != "http://bodies:8080/bodies/a" {
		t.Fatalf("a body's URL taken, its trailing slash dropped: %+v %v", o, err)
	}
}
