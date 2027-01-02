package recollection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
)

var (
	quietLog = slog.New(slog.NewTextHandler(io.Discard, nil))
	owner    = uuid.MustParse("00000000-0000-0000-0000-0000000a11ce")
	start    = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
)

// shelf is a memory: cards by the marks that lead to them.
type shelf struct {
	cards map[Mark]string // JSON
	asked [][]Mark
	err   error
}

func (s *shelf) ByMarks(_ context.Context, _ uuid.UUID, marks []Mark) ([]Card, error) {
	s.asked = append(s.asked, marks)
	if s.err != nil {
		return nil, s.err
	}
	var out []Card
	for _, m := range marks {
		if raw, ok := s.cards[m]; ok {
			var c Card
			if err := json.Unmarshal([]byte(raw), &c); err != nil {
				panic(err)
			}
			if !slices.ContainsFunc(out, func(o Card) bool { return o.ID == c.ID }) {
				out = append(out, c)
			}
		}
	}
	return out, nil
}

type bench struct {
	*mind
	shelf *shelf
	told  []Recollection
	at    time.Time
	fail  error
}

func newBench() *bench {
	b := &bench{shelf: &shelf{cards: map[Mark]string{}}, at: start}
	b.mind = &mind{owner: owner, memory: b.shelf, away: 10 * time.Minute, askEvery: time.Minute, log: quietLog, counts: &Counts{},
		now: func() time.Time { return b.at }, near: map[string]*meeting{}, by: map[string]string{},
		tell: func(_ context.Context, r Recollection) error {
			if b.fail != nil {
				return b.fail
			}
			b.told = append(b.told, r)
			return nil
		}}
	return b
}

// after is a percept d after the last one; what was told of it.
func (b *bench) after(d time.Duration, sense, value string) []Recollection {
	b.at = b.at.Add(d)
	n := len(b.told)
	b.perceive(context.Background(), Percept{Mark: Mark{sense, value}, At: b.at, Traceparent: "tp"})
	return b.told[n:]
}

func card(id string, number int, lines string) string {
	return fmt.Sprintf(`{"id":%q,"now":{"number":%d,"name":"Tikhon","lines":[%s]}}`, id, number, lines)
}

const tikhon = "urn:body:tikhon:"

var mends = `{"says":"what","text":"mends clocks","by":"seen"}`

func TestACardComesOnMeetingNotAtEachWord(t *testing.T) {
	b := newBench()
	b.shelf.cards[Mark{"sight", tikhon}] = card("c1", 1, mends)
	got := b.after(0, "sight", tikhon)
	if len(got) != 1 || got[0].Source != tikhon || got[0].Traceparent != "tp" || !slices.Equal(got[0].Cards, []CardRef{{"c1", 1}}) {
		t.Fatalf("on meeting: %+v", got)
	}
	first := got[0]
	for range 50 {
		if got := b.after(time.Second, "sight", tikhon); len(got) != 0 {
			t.Fatalf("told at a word: %+v", got)
		}
	}
	if n := len(b.shelf.asked); n != 2 { // of him and of herself
		t.Fatalf("memory was asked %d times in a minute", n)
	}
	// While he is there memory is asked again, and the same is told on the same
	// visit: a repeat to a mind that still has it.
	got = b.after(10*time.Second, "sight", tikhon)
	if len(got) != 1 || got[0].Visit != first.Visit || got[0].Text != first.Text {
		t.Fatalf("a minute later: %+v, first %+v", got, first)
	}
	// A card thought over comes otherwise, on the same visit.
	b.shelf.cards[Mark{"sight", tikhon}] = card("c1", 2, mends+`,{"says":"expect","text":"will ask for tea","by":"guessed"}`)
	got = b.after(time.Minute, "sight", tikhon)
	if len(got) != 1 || got[0].Text == first.Text || got[0].Visit != first.Visit || got[0].Cards[0].Version != 2 {
		t.Fatalf("a changed card: %+v", got)
	}
	// Away for no longer than makes an absence, it is the same meeting; longer, another.
	if got = b.after(10*time.Minute, "sight", tikhon); len(got) != 1 || got[0].Visit != first.Visit {
		t.Fatalf("back soon: %+v", got)
	}
	if got = b.after(10*time.Minute+time.Second, "sight", tikhon); len(got) != 1 || got[0].Visit == first.Visit {
		t.Fatalf("back after an absence: %+v", got)
	}
}

func TestAnAbsenceShorterThanTheAskingIsOneStill(t *testing.T) {
	b := newBench()
	b.away = 10 * time.Second
	b.shelf.cards[Mark{"sight", tikhon}] = card("c1", 1, mends)
	first := b.after(0, "sight", tikhon)
	if got := b.after(11*time.Second, "sight", tikhon); len(got) != 1 || got[0].Visit == first[0].Visit {
		t.Fatalf("%+v", got)
	}
}

func TestAnotherSenseAsksAtOnceByBoth(t *testing.T) {
	b := newBench()
	b.after(0, "hearing", tikhon)
	b.shelf.cards[Mark{"sight", tikhon}] = card("c1", 1, mends)
	if got := b.after(time.Second, "sight", tikhon); len(got) != 1 {
		t.Fatalf("seen after heard: %+v", got)
	}
	if last := b.shelf.asked[len(b.shelf.asked)-1]; !slices.Equal(last, []Mark{{"hearing", tikhon}, {"sight", tikhon}}) {
		t.Fatalf("asked by %v", last)
	}
}

func TestSeenAndHeardAtOnceComesOnce(t *testing.T) {
	b := newBench()
	b.shelf.cards[Mark{"sight", tikhon}] = card("c1", 1, mends)
	b.shelf.cards[Mark{"hearing", tikhon}] = card("c1", 1, mends)
	b.after(0, "sight", tikhon)
	if got := b.after(time.Millisecond, "hearing", tikhon); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	if got := b.after(time.Minute, "hearing", tikhon); len(got) != 1 {
		t.Fatalf("a minute later: %+v", got)
	}
}

func TestAMemoryThatAnswersWithAnErrorIsAnError(t *testing.T) {
	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "[]", 500) }))
	defer door.Close()
	if _, err := (HTTPMemory{door.URL, door.Client()}).ByMarks(context.Background(), owner, []Mark{{"sight", tikhon}}); err == nil {
		t.Fatal("no error")
	}
}

func TestOneCardByTwoSourcesComesOnce(t *testing.T) {
	b := newBench()
	b.shelf.cards[Mark{"hearing", "print:7"}] = card("c1", 1, mends)
	b.shelf.cards[Mark{"sight", tikhon}] = card("c1", 1, mends)
	if got := b.after(0, "hearing", "print:7"); len(got) != 1 {
		t.Fatal(got)
	}
	if got := b.after(time.Second, "sight", tikhon); len(got) != 0 {
		t.Fatalf("the same card by another mark: %+v", got)
	}
	// The mark no longer leads to it: it is told under who it is of.
	delete(b.shelf.cards, Mark{"hearing", "print:7"})
	b.after(time.Minute, "hearing", "print:7")
	if got := b.after(time.Second, "sight", tikhon); len(got) != 1 || got[0].Source != tikhon {
		t.Fatalf("%+v", got)
	}
	// Two cards by one source are one recollection.
	b.shelf.cards[Mark{"hearing", tikhon}] = card("c2", 1, `{"says":"what","text":"hums","by":"seen"}`)
	got := b.after(time.Second, "hearing", tikhon)
	if len(got) != 1 || len(got[0].Cards) != 2 || !strings.Contains(got[0].Text, "hums") || !strings.Contains(got[0].Text, "clocks") {
		t.Fatalf("%+v", got)
	}
}

func TestTheHolderGoneTheCardComesByAnother(t *testing.T) {
	b := newBench()
	b.shelf.cards[Mark{"hearing", "print:7"}] = card("c1", 1, mends)
	b.shelf.cards[Mark{"sight", tikhon}] = card("c1", 1, mends)
	b.after(0, "hearing", "print:7")
	for range 10 {
		if got := b.after(time.Minute, "sight", tikhon); len(got) != 0 {
			t.Fatalf("%+v", got)
		}
	}
	if got := b.after(time.Minute, "sight", tikhon); len(got) != 1 {
		t.Fatalf("the voice long gone: %+v", got)
	}
}

func TestOneselfComesWithWhateverIsPerceived(t *testing.T) {
	b := newBench()
	b.shelf.cards[Mark{"self", owner.String()}] = card("me", 1, `{"says":"what","text":"I keep a cafe","by":"seen"}`)
	got := b.after(0, "sight", "urn:thing:cup:")
	if len(got) != 1 || got[0].Source != sourceSelf || !strings.HasPrefix(got[0].Text, "What you remember of yourself,") {
		t.Fatalf("%+v", got)
	}
	if got = b.after(time.Second, "sight", "urn:space:kitchen:"); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestACrowdComesByParts(t *testing.T) {
	b := newBench()
	who := func(i int) string { return fmt.Sprintf("urn:body:b%d:", i) }
	for i := range 9 {
		b.shelf.cards[Mark{"sight", who(i)}] = card(who(i), 1, mends)
	}
	look := func() (n int) {
		for i := range 9 {
			n += len(b.after(0, "sight", who(i)))
		}
		return n
	}
	if n := look(); n != atOnce {
		t.Fatalf("%d at once", n)
	}
	b.at = b.at.Add(atOnceIn)
	if n := look(); n != 9-atOnce {
		t.Fatalf("%d of the rest", n)
	}
}

func TestMemoryAwayRecallsNothingAndComesBack(t *testing.T) {
	b := newBench()
	b.shelf.cards[Mark{"sight", tikhon}] = card("c1", 1, mends)
	b.shelf.err = errors.New("down")
	for range 4 {
		if got := b.after(time.Second, "sight", tikhon); len(got) != 0 {
			t.Fatal(got)
		}
	}
	if n := len(b.shelf.asked); n != 1 {
		t.Fatalf("memory down was asked %d times", n)
	}
	b.shelf.err = nil
	if got := b.after(memoryRest, "sight", tikhon); len(got) != 1 {
		t.Fatalf("memory is back: %+v", got)
	}
	// One not told for Redis's sake is told at the next percept.
	c := newBench()
	c.shelf.cards, c.fail = b.shelf.cards, errors.New("down")
	c.after(0, "sight", tikhon)
	c.fail = nil
	if got := c.after(time.Second, "sight", tikhon); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestHowItWasLearnedIsInTheWords(t *testing.T) {
	read := func(raw string) Card {
		var c Card
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := read(`{"id":"c","now":{"number":3,"name":"Pasha","feeling":0.5,"lines":[
		{"says":"what","text":"makes coffee","by":"seen"},
		{"says":"lived","text":"mixed me up with another Alice.","by":"seen"},
		{"says":"what","text":"was a sailor","by":"told","teller":"urn:body:mira:"},
		{"says":"what","text":"owes money","by":"told"},
		{"says":"what","text":"has a cat","by":"told","teller":"85705989"},
		{"says":"toward_me","text":"warm","by":"guessed"},
		{"says":"expect","text":"will\n pour tea?","by":"guessed"}]}}`)
	want := "What you remember of Pasha, from before, not from now: You saw: makes coffee. " +
		"You saw (what was): mixed me up with another Alice. mira told you: was a sailor. You were told: owes money. " +
		"You were told: has a cat. You guess (toward you): warm. You guess (what to expect): will pour tea? Pleasant to you."
	if got := c.words(false); got != want {
		t.Fatalf("\n%s\n%s", got, want)
	}
	for raw, want := range map[string]string{
		`{"id":"c"}`: "",
		`{"id":"c","now":{"number":1,"name":"","lines":[],"feeling":0}}`:                            "",
		`{"id":"c","now":{"number":1,"name":"","lines":[],"feeling":-0.9}}`:                         "What you remember, from before, not from now: Unpleasant to you.",
		`{"id":"c","now":{"number":1,"name":"Vera","lines":[]}}`:                                    "You remember of Vera from before, only the name.",
		`{"id":"c","now":{"number":1,"name":"","lines":[{"says":"what","text":"x","by":"other"}]}}`: "What you remember, from before, not from now: You recall: x.",
	} {
		if got := read(raw).words(false); got != want {
			t.Fatalf("%s\n%s\n%s", raw, got, want)
		}
	}
	long := strings.Repeat("я", 400)
	line := `{"says":"what","text":"` + long + `","by":"seen"}`
	got := read(card("c", 1, line+","+line+","+line)).words(false)
	if strings.Count(got, long) != 2 || !strings.HasSuffix(got, "There is more you do not recall now.") {
		t.Fatal(got)
	}
}

func TestWhatMarksNobodyIsPassedOver(t *testing.T) {
	entry := func(source, typ, data string) map[string]any {
		return map[string]any{"ce_source": source, "ce_type": typ, "ce_traceparent": "tp", "data": data}
	}
	const done = "speechrecog.recognition-complete"
	p, ok := ParsePercept(entry("/bodies/a/hearing", done, `{"source":"urn:body:tikhon:","started_at":"2027-01-01T12:00:00Z","ended_at":"2027-01-01T12:00:03Z"}`))
	if !ok || p.Mark != (Mark{"hearing", tikhon}) || !p.At.Equal(start.Add(3*time.Second)) || p.Traceparent != "tp" {
		t.Fatalf("%+v %v", p, ok)
	}
	if p, ok = ParsePercept(entry("/bodies/a/hearing", "speechrecog.start-of-input", `{"source":"urn:body:tikhon:","started_at":"2027-01-01T12:00:00Z"}`)); !ok || !p.At.Equal(start) {
		t.Fatalf("who begins to speak: %+v %v", p, ok)
	}
	at := `,"started_at":"2027-01-01T12:00:00Z"}`
	for _, e := range []map[string]any{
		entry("/bodies/a", "body.act-complete", `{"source":"urn:body:a:"`+at),
		entry("/bodies/a/hearing", done, `{"source":"85705989"`+at),
		entry("/bodies/a/hearing", done, `{"text":"hi"`+at),
		entry("/bodies/a/hearing", done, `{"source":"urn:body:tikhon:"}`),
		entry("/bodies/a/hearing", done, `{`),
		entry("/senses/recollection", typeRecognition, `{"source":"urn:body:tikhon:"`+at),
		entry("/bodies/a/hearing", done, `{"source":"`+strings.Repeat("x", 513)+`"`+at),
		entry("/bodies/a/hearing", done, `{"source":"a\u0000"`+at),
		{},
	} {
		if p, ok := ParsePercept(e); ok {
			t.Fatalf("%v is %+v", e, p)
		}
	}
}

// The whole way over a real Redis when RECOLLECTION_TEST_REDIS_ADDR names one;
// check.sh starts one.
func TestOverRedis(t *testing.T) {
	addr := os.Getenv("RECOLLECTION_TEST_REDIS_ADDR")
	if addr == "" {
		fmt.Println("RECOLLECTION_TEST_REDIS_ADDR not set, SKIPPED: bash check.sh starts a Redis and runs it")
		t.Skip("RECOLLECTION_TEST_REDIS_ADDR not set, SKIPPED: bash check.sh starts a Redis and runs it")
	}
	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slices.Contains(r.URL.Query()["mark"], "sight:"+tikhon) {
			_, _ = fmt.Fprint(w, "["+card("c1", 4, mends)+"]")
			return
		}
		_, _ = fmt.Fprint(w, "[]")
	}))
	defer door.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	name := "t" + uuid.NewString()[:8]
	svc := NewService(ctx, Config{Redis: rdb, Memory: HTTPMemory{URL: door.URL, Client: door.Client()},
		Away: time.Hour, AskEvery: time.Hour, MaxSessions: 2, Log: quietLog})
	seen := func(stream, source string) {
		t.Helper()
		if err := rdb.XAdd(ctx, &redis.XAddArgs{Stream: stream, Values: map[string]any{"ce_type": "sightrecog.recognition-complete",
			"ce_source": "/bodies/a/sight", "ce_traceparent": "00-1", "data": `{"source":"` + source + `","started_at":"2027-01-01T12:00:00Z"}`}}).Err(); err != nil {
			t.Fatal(err)
		}
	}
	told := func(stream string, n int) []redis.XMessage {
		t.Helper()
		var all []redis.XMessage
		for range 100 {
			if all, _ = rdb.XRange(ctx, stream, "-", "+").Result(); len(all) >= n {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if len(all) != n {
			t.Fatalf("%s has %d entries, not %d", stream, len(all), n)
		}
		return all
	}

	body := "body_" + name + "_events"
	seen(body, tikhon) // before it is open: not followed
	events, err := svc.Open(ctx, name, owner.String(), nil)
	if err != nil || events != "recollection_"+name+"_events" {
		t.Fatal(events, err)
	}
	// Another follows the same stream from later on.
	if _, err = svc.Open(ctx, name+"b", owner.String(), []string{body, body}); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Open(ctx, name+"c", owner.String(), nil); !errors.Is(err, ErrCapacity) {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	told(events, 0)
	seen(body, tikhon)
	got := told(events, 1)[0].Values
	told(StreamFor(name+"b"), 1)
	var data map[string]any
	if err = json.Unmarshal([]byte(got["data"].(string)), &data); err != nil {
		t.Fatal(err)
	}
	if got["ce_source"] != "/senses/recollection" || got["ce_type"] != "recollectionrecog.recognition-complete" ||
		got["ce_subject"] != owner.String() || got["ce_traceparent"] != "00-1" {
		t.Fatalf("%v", got)
	}
	if data["source"] != tikhon || data["is_state"] != true || data["urgency"] != "low" || data["visit"] == "" ||
		data["started_at"] != data["ended_at"] || !strings.Contains(data["text"].(string), "You saw: mends clocks.") {
		t.Fatalf("%v", data)
	}

	// The same opened again goes on: nothing is met anew. Another opening is anew.
	if _, err = svc.Open(ctx, name, owner.String(), []string{body}); err != nil {
		t.Fatal(err)
	}
	seen(body, tikhon)
	time.Sleep(300 * time.Millisecond)
	told(events, 1)
	if _, err = svc.Open(ctx, name, owner.String(), []string{body, name + "_other"}); err != nil {
		t.Fatal(err)
	}
	seen(name+"_other", tikhon)
	told(events, 2)
	if v := svc.Sessions(); len(v) != 2 || v[0].Name != name || v[0].Told != 1 {
		t.Fatalf("%+v", v)
	}

	if err = svc.Close(ctx, name); err != nil {
		t.Fatal(err)
	}
	seen(body, "urn:body:new:")
	if ttl := rdb.TTL(ctx, events).Val(); ttl <= 0 || ttl > retention {
		t.Fatal(ttl)
	}
	if err = svc.Close(ctx, name); !errors.Is(err, ErrUnknownSession) {
		t.Fatal(err)
	}
	if _, err = svc.Open(ctx, name, owner.String(), nil); err != nil || rdb.TTL(ctx, events).Val() != -1 {
		t.Fatal(err, rdb.TTL(ctx, events).Val())
	}
}

func TestWhatIsOpenedWrongly(t *testing.T) {
	s := &Service{cfg: Config{MaxSessions: 1}, sessions: map[string]*session{}}
	for _, c := range []struct {
		name, owner string
		senses      []string
	}{
		{"", owner.String(), nil}, {"Ann", owner.String(), nil}, {"ann", "ann", nil}, {"ann", uuid.Nil.String(), nil},
		{"ann", owner.String(), []string{""}}, {"ann", owner.String(), []string{"a b"}},
	} {
		if _, err := s.Open(context.Background(), c.name, c.owner, c.senses); !errors.Is(err, ErrBadArgument) {
			t.Fatalf("%+v: %v", c, err)
		}
	}
}

func TestEntriesInOrder(t *testing.T) {
	for _, c := range [][2]string{{"0-0", "1-0"}, {"9-0", "10-0"}, {"5-9", "5-10"}} {
		if !before(c[0], c[1]) || before(c[1], c[0]) || before(c[0], c[0]) {
			t.Fatal(c)
		}
	}
}
