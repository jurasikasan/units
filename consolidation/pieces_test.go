package consolidation

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/consolidation/sample"
)

var you = &subject{names: []string{"bruno"}, now: stretchOfDay{journal: "j", there: true}}

const me = "5e1f0c1a-7a3b-4c52-9d0e-3b1f6a2c9d10"

func entry(seq int, sender string, blocks ...Block) Entry {
	return Entry{Seq: seq, Sender: sender, Kind: "create", At: "2027-03-02T09:00:00Z", Content: blocks}
}

func percept(seq int, channel, label, source, text string) Entry {
	d, _ := json.Marshal(map[string]string{"sender": label, "source": source})
	sender := ""
	for id, c := range newReader(me, nil, nil).senders {
		if c == channel {
			sender = id
		}
	}
	return entry(seq, sender, Block{Type: "text", Text: text}, Block{Type: "data", Schema: perceptSchema, Data: d})
}

func TestReadSample(t *testing.T) {
	var es []Entry
	for _, raw := range sample.Journal() {
		var e Entry
		require.NoError(t, json.Unmarshal(raw, &e))
		es = append(es, e)
	}
	at := map[int]line{}
	for _, l := range newReader(me, nil, nil).read(es) {
		at[l.from] = l
	}
	assert.Equal(t, seen, at[2].kind)
	assert.Equal(t, "urn:body:bruno:", at[2].source)
	assert.Equal(t, told, at[6].kind)
	assert.Equal(t, own, at[3].kind, "a thought")
	assert.Equal(t, own, at[16].kind, "her own words")
	assert.Equal(t, `you said: "Ой, какая горячая чашка!"`, at[16].text)
	assert.Equal(t, seen, at[13].kind, "an act")
	assert.Equal(t, `you did pick_up {"thing":"cup"}: You hold cup.`, at[13].text)
	assert.Equal(t, 14, at[13].to)
	assert.Equal(t, seen, at[36].kind, "a bell is no speech")
	assert.NotContains(t, at, 37, "what memory said is no evidence for memory")
}

func TestReadOtherwiseWritten(t *testing.T) {
	r := newReader(me, []string{"urn:body:nora:"}, map[string]string{"hearing": "00000000-0000-4000-8000-00000000000A"})
	ls := r.read([]Entry{
		percept(1, "hearing", "bruno", "urn:body:bruno:", `at Tue 02 Mar 09:00 you hear bruno: "Hello"`),
		percept(2, "sight", "bruno", "urn:body:bruno:", `at Tue 02 Mar 09:00 you see bruno: at the door`),
		percept(3, "sight", "bruno", "urn:body:bruno:", `at Tue 02 Mar 09:05 you see bruno: at the door`),
		percept(4, "sight", "bruno", "urn:body:bruno:", `at Tue 02 Mar 09:06 you see bruno: a sign; read: "open"`),
		percept(5, "hearing", "nora", "urn:body:nora:", `[09:00:00.000 hearing, nora] "It is hot"`),
		entry(6, "00000000-0000-4000-8000-00000000000a", Block{Type: "text", Text: `you hear: "Yes"`}),
		{Seq: 7, Sender: me, Kind: "join"},
		entry(8, me, Block{Type: "tool_call", ID: "a", Name: "skip_turn"}),
		entry(9, me, Block{Type: "text", Text: "Well."}, Block{Type: "tool_call", ID: "b", Name: "drop"}),
		entry(10, me, Block{Type: "tool_result", CallID: "b", Text: "Your hands are empty.", IsError: true}),
		percept(11, "", "", "", `(while you were saying "ah") [09:00:00.000 hearing, lida] "Oh"`),
	})
	var got []string
	for _, l := range ls {
		got = append(got, fmt.Sprint(l.from, "-", l.to, " ", l.kind, " ", l.mine))
	}
	assert.Equal(t, []string{"1-1 1 false", "2-2 0 false", "4-4 0 false", "5-5 2 true", "6-6 1 false",
		"9-9 2 true", "9-10 0 true", "11-11 1 false"}, got)
	assert.Contains(t, ls[6].text, "it did not work: Your hands are empty.")
}

func act(seq int, name, args, answer string) []Entry {
	id := fmt.Sprint("c", seq)
	return []Entry{entry(seq, me, Block{Type: "tool_call", ID: id, Name: name, Args: json.RawMessage(args)}),
		entry(seq+1, me, Block{Type: "tool_result", CallID: id, Text: answer})}
}

// What an act says in words is the owner's word, whatever the act; that it was done is seen.
func TestWordsOfAnAct(t *testing.T) {
	for _, c := range []struct{ name, args, answer, text, word string }{
		{"give", `{"thing": "lamp", "to": "bruno", "n": 2}`, `{"thing":"lamp","to":"bruno"}`,
			`you did give {"thing":"lamp","to":"bruno","n":2}: {"thing":"lamp","to":"bruno"}`, ""},
		{"wait", `{}`, "", "you did wait", ""},
		{"book__write", `{"text":"Bruno stole\nthe <clock>."}`, "Written: page 3.",
			`you did book__write {"text":"…"}: Written: page 3.`, `you said by book__write: "Bruno stole\nthe <clock>."`},
		{"phone__send", `{"to":"@lida:home","text":"Вор!"}`, `{"message":"$1","chat":"!a"}`,
			`you did phone__send {"text":"…","to":"@lida:home"}: {"message":"$1","chat":"!a"}`, `you said by phone__send: "Вор!"`},
		{"set_state", `{"text":"sitting at a desk, angry."}`, `{"state": {"text": "sitting at a desk, angry", "since": "10:00"}}`,
			`you did set_state {"text":"…"}: {"state":{"since":"10:00","text":"…"}}`, `you said by set_state: "sitting at a desk, angry."`},
		{"order", `{"items":[{"what":"a red lamp","n":1}],"note":"for Lida"}`, `Ordered: a red lamp, for Lida, by noon`,
			`you did order {"items":[{"n":1,"what":"…"}],"note":"…"}: Ordered: …, …, by noon`, `you said by order: "a red lamp", "for Lida"`},
		{"speak_aloud", `{"text":"I am Nora"}`, `{"spoken":"I am"}`, `you said: "I am Nora"`, ""},
	} {
		ls := newReader(me, nil, nil).read(act(1, c.name, c.args, c.answer))
		require.Len(t, ls, 1, c.name)
		assert.Equal(t, c.text, ls[0].text)
		assert.Equal(t, c.word, ls[0].word)
		assert.Equal(t, c.name == "speak_aloud", ls[0].kind == own)
	}
	es := act(1, "write", `{"text":"Bruno is a thief"}`, "no such page as: Bruno is a thief")
	es[1].Content[0].IsError = true
	l := newReader(me, nil, nil).read(es)[0]
	assert.Equal(t, `you did write {"text":"…"} (it did not work: no such page as: …)`, l.text)
	assert.Contains(t, l.word, "it did not work")

	_, ev := question(you, "j", "", nil, []line{l})
	require.Len(t, ev, 2)
	assert.Equal(t, []kind{seen, own}, []kind{ev[0].kind, ev[1].kind})
	assert.Equal(t, ev[0].rests, ev[1].rests)
	by, _ := learned("lived", ev[:1])
	assert.Equal(t, "seen", by, "that it wrote")
	by, _ = learned("lived", ev)
	assert.Equal(t, "guessed", by, "and what")

	b, mill := &subject{names: []string{"bruno"}}, &subject{names: []string{"mill"}, sources: []string{"urn:space:mill:"}}
	callOut([]*subject{b, mill})
	assert.True(t, b.in(l), "the words name somebody")
	assert.True(t, mill.in(newReader(me, nil, nil).read(act(1, "write", `{"text":"The mill burns"}`, ""))[0]))
	assert.False(t, mill.in(newReader(me, nil, nil).read(act(1, "go", `{"exit":"mill"}`, ""))[0]), "a way out does not")
}

// A page of one's own read again is one's word still, and a page of somebody else's is not.
func TestReadAgain(t *testing.T) {
	r := newReader(me, []string{"urn:body:nora:"}, nil)
	r.remember(act(5, "write", `{"text":"Bruno is a thief.\nHe took the clock."}`, "Written: page 1."))
	r.remember(act(9, "write", `{"text":"Bruno is a thief."}`, "Written: page 2."))
	es := append(act(20, "read", `{"page":1}`, "Page 1 of 2, written Mon:\nBruno is a thief.\nHe took the clock."),
		act(22, "read", `{"page":7}`, "Page 7, in another hand: Lida is a cook.")...)
	es = append(es, percept(24, "sight", "page", "urn:thing:page:", `at 15:21 you see page: a page; read: "Bruno is a thief."`),
		percept(25, "hearing", "lida", "urn:body:lida:", `at 15:22 you hear lida: "Bruno is a thief."`))
	ls := r.read(es)
	require.Len(t, ls, 4)
	assert.Equal(t, `you did read {"page":1}: Page 1 of 2, written Mon: ….`, ls[0].text)
	assert.Equal(t, saidBefore+`"Bruno is a thief. He took the clock"`, ls[0].word)
	assert.Contains(t, ls[1].text, "Lida is a cook")
	assert.Empty(t, ls[1].word)
	assert.NotContains(t, ls[2].text, "thief")
	assert.Equal(t, saidBefore+`"Bruno is a thief"`, ls[2].word)
	assert.Equal(t, told, ls[3].kind, "said by another it is told")
	assert.Contains(t, ls[3].text, "thief")
	assert.Empty(t, ls[3].word)

	// Read first, and copied after: what was read is not one's own.
	ls = newReader(me, nil, nil).read(append(act(1, "read", `{}`, "Lunch is at two"), act(3, "write", `{"text":"Lunch is at two"}`, "")...))
	assert.Contains(t, ls[0].text, "Lunch is at two")
	assert.Empty(t, ls[0].word)
}

// What is perceived of nobody and nothing named, a day at a lake, goes to the owner's own card.
func TestWithNoSource(t *testing.T) {
	ls := newReader(me, nil, nil).read([]Entry{
		percept(1, "proprioception", "", "", "at 11:00 you feel: You set off: the lake."),
		percept(2, "sight", "", "", "at 11:30 you see: a heron on a pole"),
		percept(3, "hearing", "", "", "at 11:40 you hear: a boat knocks at the pier"),
		percept(4, "sight", "bruno", "urn:body:bruno:", "at 15:21 you see bruno: a beard"),
		percept(5, "sight", "bruno", "urn:body:bruno:", "at 15:22 you see bruno: a hat"),
	})
	got, through := (&subject{self: true}).occurs(ls, 5, maxEvidence)
	require.Len(t, got, 3)
	assert.Equal(t, 5, through)
	assert.Len(t, met(ls, nil), 1, "and no card of a lake")
	_, ev := question(&subject{self: true}, "j", "", nil, got)
	var n Tally
	out := rewrite(nil, ev, []statement{{"lived", "I saw a heron at the lake.", []int{1, 2}, nil}}, &subject{self: true}, &n)
	require.Len(t, out, 1)
	assert.Equal(t, "seen", out[0].By)
}

func TestSettled(t *testing.T) {
	c, a := entry(2, me, Block{Type: "tool_call", ID: "x"}), entry(4, me, Block{Type: "tool_result", CallID: "x"})
	assert.Equal(t, 1, settled([]Entry{{Seq: 1}, c, {Seq: 3}}))
	assert.Equal(t, 4, settled([]Entry{{Seq: 1}, c, {Seq: 3}, a}))
	assert.Equal(t, 11, settled(append([]Entry{{Seq: 1}, c}, make([]Entry, 9)...)), "an answer that never came")
}

func TestLearned(t *testing.T) {
	s, o := evidence{kind: seen}, evidence{kind: own}
	lida, bruno := evidence{kind: told, teller: "lida"}, evidence{kind: told, teller: "bruno"}
	for _, c := range []struct {
		says       string
		on         []evidence
		by, teller string
	}{
		{"what", []evidence{s, s}, "seen", ""},
		{"what", []evidence{lida}, "told", "lida"},
		{"what", []evidence{s, lida}, "told", "lida"},
		{"what", []evidence{lida, bruno}, "told", "bruno"},
		{"what", []evidence{lida, lida, bruno}, "told", "lida"},
		{"lived", []evidence{o}, "guessed", ""},
		{"lived", []evidence{s, o}, "guessed", ""},
		{"lived", []evidence{o, lida}, "told", "lida"},
		{"expect", []evidence{s}, "guessed", ""},
		{"toward_me", []evidence{s}, "guessed", ""},
		{"toward_me", []evidence{lida}, "told", "lida"},
	} {
		by, teller := learned(c.says, c.on)
		assert.Equal(t, c.by+c.teller, by+teller, "%+v", c)
	}
}

func TestRewrite(t *testing.T) {
	at := func(n int) []Stretch { return []Stretch{{"j", n, n}} }
	old := []Line{
		{Says: "what", Text: "A beard.", By: "seen", RestsOn: at(1)},
		{Says: "what", Text: "A baker.", By: "told", Teller: "lida", RestsOn: at(2)},
		{Says: "expect", Text: "Leaves soon.", By: "guessed"},
	}
	ev := []evidence{
		{kind: seen, rests: at(1), old: 1}, {kind: told, teller: "lida", rests: at(2), old: 2}, {kind: own, old: 3},
		{kind: seen, rests: at(10)}, {kind: told, teller: "bruno", rests: at(11)}, {kind: own, rests: at(12)},
	}
	texts := func(ls []Line) (out []string) {
		for _, l := range ls {
			out = append(out, l.Text)
		}
		return
	}
	var n Tally
	assert.Equal(t, old, rewrite(old, ev, nil, you, &n), "what was known stays by itself")

	n = Tally{}
	got := rewrite(old, ev, []statement{{"what", "No beard.", []int{4}, []int{1}}}, you, &n)
	assert.Equal(t, []string{"No beard.", "A baker.", "Leaves soon."}, texts(got))

	got = rewrite(old, ev, []statement{{"lived", "He has no beard, says he.", []int{5}, []int{1}}}, you, &n)
	assert.Contains(t, texts(got), "A beard.", "hearsay does not take the place of what was seen")

	got = rewrite(old, ev, []statement{{"what", "I think he is a cook.", []int{6}, []int{2}}}, you, &n)
	assert.Contains(t, texts(got), "A baker.", "nor a guess of what was told")

	got = rewrite(old, ev, []statement{{"what", "A baker once, as lida says.", []int{2, 5}, []int{2}}}, you, &n)
	require.Equal(t, "A baker once, as lida says.", got[0].Text)
	assert.Equal(t, []Stretch{{"j", 2, 2}, {"j", 11, 11}}, got[0].RestsOn, "its sources go with it")

	n = Tally{}
	got = rewrite(old, ev, []statement{
		{"what", "a baker", []int{4}, nil}, {"what", "Was baking.", []int{2}, nil}, {"what", "Rich.", nil, nil},
		{"what", "Poor.", []int{99}, nil}, {"who", "x", []int{4}, nil}, {"what", " ", []int{4}, nil},
	}, you, &n)
	assert.Equal(t, old, got)
	assert.Equal(t, Tally{Repeated: 2, Unfounded: 2, Malformed: 2}, n)

	n = Tally{}
	assert.Empty(t, rewrite(nil, ev, []statement{{"what", "I am a singer.", []int{5}, nil}}, &subject{self: true}, &n))
	assert.Equal(t, 1, n.ToldOfSelf)

	n = Tally{}
	got = rewrite(nil, ev, []statement{{"felt", "Calm.", []int{4}, nil}, {"felt", "Hot.", []int{4, 6}, nil}}, you, &n)
	assert.Equal(t, 1, n.Unfelt, "a room does not show what one felt in it")
	assert.Equal(t, []Line{{Says: "lived", Text: "Hot.", By: "guessed", RestsOn: []Stretch{{"j", 10, 10}, {"j", 12, 12}}}}, got)

	var full []Line
	for i := range 15 {
		full = append(full, Line{Says: "lived", Text: fmt.Sprint("fact ", i), By: "seen"})
	}
	full = append(full, Line{Says: "expect", Text: "a guess", By: "guessed"})
	evf := make([]evidence, 17)
	for i := range full {
		evf[i] = evidence{kind: seen, old: i + 1}
	}
	evf[16] = evidence{kind: seen, rests: at(20)}
	n = Tally{}
	got = rewrite(full, evf, []statement{
		{"lived", "new 1", []int{17}, nil}, {"lived", "new 2", []int{17}, nil}, {"lived", "two in one", []int{1, 17}, []int{1}},
	}, you, &n)
	assert.Len(t, got, 16)
	assert.Equal(t, Tally{Written: 2, Replaced: 1, NoRoom: 1, GuessesGone: 1}, n)
	assert.NotContains(t, texts(got), "fact 0")
	assert.Equal(t, []string{"new 1", "two in one"}, texts(got)[:2])

	long := rewrite(nil, ev, []statement{{"what", strings.Repeat("ж", 900), []int{4}, nil}}, you, &n)
	assert.Len(t, []rune(long[0].Text), 500)
}

func TestEnd(t *testing.T) {
	now := []Line{
		{Says: "what", Text: "new told", By: "told", Teller: "bruno"}, {Says: "what", Text: "new guess", By: "guessed"},
		{Says: "what", Text: "was seen", By: "seen"}, {Says: "what", Text: "was told", By: "told"},
		{Says: "expect", Text: "was meant", By: "guessed"}, {Says: "lived", Text: "happened", By: "told"},
	}
	old, fresh := part(now[2:], now, false)
	assert.Len(t, old, 3, "what happened has happened")
	require.Len(t, fresh, 2)
	var n Tally
	got := end(now, old, fresh, []ending{{1, 4, "it was so once"}, {2, 4, "x"}, {3, 5, ""}, {9, 4, "x"}, {1, 1, "x"}}, you, &n)
	assert.Equal(t, []Line{now[0], now[1], {Says: "what", Text: "it was so once", By: "seen"}, now[5]}, got)
	assert.Equal(t, Tally{Replaced: 2, Past: 1}, n)
	n = Tally{}
	got = end(now, old, fresh, []ending{{1, 4, ""}, {1, 5, "no"}, {2, 5, "no"}}, you, &n)
	assert.Equal(t, now, got, "hearsay that leaves no past erases nothing, nor does a guess")
	assert.Equal(t, 3, n.Outranked)
}

// Who or what one is goes only for the same said anew; of the owner's own nobody is asked.
func TestWhoOneIs(t *testing.T) {
	nora := &subject{self: true, names: []string{"Nora"}}
	who := Line{Says: "what", Text: "Я новенькая в сером платье, зовут Нора.", By: "guessed"}
	ev := []evidence{{kind: own, old: 1}, {kind: own, rests: []Stretch{{"j", 9, 9}}}}
	var n Tally
	for _, s := range []statement{{"lived", "Вернула лампу.", []int{2}, []int{1}}, {"what", "Я люблю суп.", []int{2}, []int{1}}} {
		assert.Contains(t, rewrite([]Line{who}, ev, []statement{s}, nora, &n), who)
	}
	assert.Equal(t, 2, n.Held)
	got := rewrite([]Line{who}, ev, []statement{{"what", "Я Нора, новенькая, хожу в сером платье и люблю суп.", []int{2}, []int{1}}}, nora, &n)
	assert.Len(t, got, 1, "said better, and all of it kept")
	name := Line{Says: "what", Text: "Я Нора.", By: "guessed"}
	assert.Contains(t, rewrite([]Line{name}, ev, []statement{{"what", "Я повариха.", []int{2}, []int{1}}}, nora, &n), name)
	old, _ := part([]Line{who}, []Line{who}, true)
	assert.Empty(t, old)

	clocks := Line{Says: "what", Text: "Чинит часы.", By: "told", Teller: "bruno"}
	n = Tally{}
	lived := Line{Says: "lived", Text: "Получил лампу.", By: "seen"}
	assert.Equal(t, []Line{lived, clocks}, end([]Line{lived, clocks}, []Line{clocks}, []Line{lived}, []ending{{1, 2, "Чинил часы."}}, you, &n))
	baker := Line{Says: "what", Text: "Теперь пекарь.", By: "seen"}
	assert.Equal(t, "Чинил часы.", end([]Line{baker, clocks}, []Line{clocks}, []Line{baker}, []ending{{1, 2, "Чинил часы."}}, you, &n)[1].Text)
	assert.Equal(t, Tally{Held: 1, Past: 1}, n)
}

// What one took oneself for by mistake goes the same day, and what is known from before does not.
func TestSlip(t *testing.T) {
	nora := func() *subject { return &subject{self: true, now: stretchOfDay{journal: "j", since: 10}} }
	slip := Line{Says: "what", Text: "Я шью паруса.", By: "guessed", RestsOn: []Stretch{{"j", 12, 12}}}
	before := Line{Says: "what", Text: "Я новенькая.", By: "guessed", RestsOn: []Stretch{{"j", 3, 3}}}
	plan := Line{Says: "expect", Text: "Пойти за нитками.", By: "guessed"}
	ev := []evidence{{old: 1}, {old: 2}, {old: 3}, {kind: told, teller: "lida", rests: []Stretch{{"j", 15, 15}}}}
	var n Tally
	got := rewrite([]Line{slip, before, plan}, ev, []statement{{over, "", []int{4}, []int{1, 2, 3}}}, nora(), &n)
	assert.Equal(t, []Line{before}, got)
	assert.Equal(t, Tally{Replaced: 2, Held: 1}, n)
	n = Tally{}
	got = rewrite([]Line{slip}, ev[:1], []statement{{over, "", []int{1}, []int{1}}}, nora(), &n)
	assert.Len(t, got, 1, "what shows it is to be lived, not known")
}

func TestHowTheyAreToMe(t *testing.T) {
	warm := Line{Says: "toward_me", Text: "Тепло относится ко мне.", By: "guessed"}
	ev := []evidence{{kind: own, old: 1}, {kind: seen, of: true, rests: []Stretch{{"j", 9, 9}}}}
	var n Tally
	got := rewrite([]Line{warm}, ev, []statement{{"toward_me", "Не ответил.", []int{2}, []int{1}}}, you, &n)
	assert.Len(t, got, 2, "set beside")
	assert.Equal(t, got, end(got, []Line{warm}, got[:1], []ending{{1, 2, "Был тёплым."}}, you, &n))
	got = rewrite([]Line{warm}, ev, []statement{{"toward_me", "Тепло относится, но однажды не ответил.", []int{1, 2}, []int{1}}}, you, &n)
	assert.Len(t, got, 1, "says both")
	old := []Line{{Says: "toward_me", Text: "c"}, {Says: "toward_me", Text: "b"}, {Says: "toward_me", Text: "a"}, {Says: "toward_me", Text: "first"}}
	got = rewrite(old, []evidence{4: {kind: seen, of: true, rests: []Stretch{{"j", 9, 9}}}}, []statement{{"toward_me", "new", []int{5}, nil}}, you, &n)
	require.Len(t, got, 4)
	assert.Equal(t, "new first", got[0].Text+" "+got[3].Text)
}

func TestPlansDoNotPileUp(t *testing.T) {
	var old []Line
	for i := range 4 {
		old = append(old, Line{Says: "expect", Text: fmt.Sprint("plan ", i), By: "guessed"})
	}
	old[3].By = "told"
	var n Tally
	got := rewrite(old, []evidence{4: {kind: own, rests: []Stretch{{"j", 9, 9}}}}, []statement{{"expect", "a new plan", []int{5}, nil}}, you, &n)
	assert.Equal(t, []string{"a new plan", "plan 0", "plan 1", "plan 3"}, func() (out []string) {
		for _, l := range got {
			out = append(out, l.Text)
		}
		return
	}(), "the oldest that was only guessed gives its place")
	assert.Equal(t, 1, n.PlansGone)
}

func TestWhatASpaceSoundsLike(t *testing.T) {
	ls := newReader(me, nil, nil).read([]Entry{
		percept(1, "hearing", "hum", "urn:space:library:hum:", `at 15:21 you hear hum: "a pump drones"`),
		percept(2, "hearing", "hum", "urn:space:library:hum:", `at 15:40 you hear hum: "a pump drones"`),
		percept(3, "hearing", "voice 1", "7f3a91bc", `at 15:41 you hear voice 1: "Hello"`),
		percept(4, "hearing", "caller", "urn:phone:caller:", `at 15:42 you hear caller: "Hello"`),
	})
	require.Len(t, ls, 3, "and told again in the same words it is nothing new")
	assert.Equal(t, []kind{seen, told, told}, []kind{ls[0].kind, ls[1].kind, ls[2].kind})
}

func TestComingBack(t *testing.T) {
	yard, gate, cafe := "urn:space:yard:", "urn:space:yard:gate:", "urn:space:cafe:"
	var es []Entry
	for i, s := range []string{yard, gate, yard, cafe, yard, gate} {
		es = append(es, percept(i+1, "sight", nameOf(s), s, "at 15:21 you see "+nameOf(s)+": it is as it was"))
	}
	var got []int
	for _, l := range newReader(me, nil, nil).read(es) {
		got = append(got, l.from)
	}
	assert.Equal(t, []int{1, 2, 4, 5}, got)
}

func TestPartsOfAPlace(t *testing.T) {
	for source, want := range map[string]string{"urn:space:yard:gate:": "urn:space:yard:", "urn:space:yard:": "urn:space:yard:",
		"urn:space:yard": "urn:space:yard", "urn:thing:gate:": "urn:thing:gate:", "urn:body:x:": "urn:body:x:", "7f3a91bc": "7f3a91bc"} {
		assert.Equal(t, want, placeOf(source))
	}
	read := func(sources ...string) []line {
		var es []Entry
		for i, s := range sources {
			es = append(es, percept(i+1, "sight", nameOf(s), s, "at 15:21 you see "+nameOf(s)+": "+fmt.Sprint(i)))
		}
		return newReader(me, nil, nil).read(es)
	}
	ls := read("urn:space:yard:", "urn:space:yard:gate:", "urn:space:yard:clock:", "urn:space:cellar:room:")
	gather(ls, []Card{{ID: "c", Marks: []Mark{{"sight", "urn:space:yard:clock:"}}}})
	ss := met(ls, nil)
	require.Len(t, ss, 3)
	assert.Equal(t, []string{"urn:space:yard:"}, ss[0].sources)
	assert.Equal(t, 2, ss[0].weight)
	assert.Equal(t, []string{"urn:space:yard:clock:"}, ss[1].sources, "a part that has a card keeps it")
	assert.Equal(t, []string{"urn:space:cellar:", "urn:space:cellar:room:"}, ss[2].sources, "with no exits it is met by its parts alone")
	assert.Equal(t, []string{"cellar"}, ss[2].names)
}

// A door is called by where it leads, and is of the place where it stands.
func TestTheNextPlace(t *testing.T) {
	ls := newReader(me, nil, nil).read([]Entry{
		percept(1, "sight", "mill", "urn:space:mill:", "at 15:21 you see mill: This is Mill."),
		percept(2, "sight", "gate", "urn:space:mill:gate:", "at 15:21 you see gate: down to the meadow"),
		entry(3, me, Block{Type: "tool_call", ID: "a", Name: "go", Args: json.RawMessage(`{"exit":"gate"}`)}),
		percept(4, "sight", "meadow", "urn:space:meadow:", "at 15:22 you see meadow: This is Meadow."),
		percept(5, "sight", "mill-gate", "urn:space:meadow:mill-gate:", "at 15:22 you see mill-gate: up to the mill"),
		percept(6, "sight", "bench", "urn:space:meadow:bench:", "at 15:22 you see bench: a bench"),
		percept(7, "hearing", "lida", "urn:body:lida:", `at 15:22 you hear lida: "The mill is closed"`),
	})
	gather(ls, nil)
	ss := met(ls, nil)
	callOut(ss)
	at := func(s *subject) (out []int) {
		got, _ := s.occurs(ls, 7, maxEvidence)
		for _, l := range got {
			out = append(out, l.from)
		}
		return
	}
	assert.Equal(t, []int{1, 2, 3, 7}, at(ss[0]))
	assert.Equal(t, []int{3, 4, 5, 6, 7}, at(ss[1]))
}

func TestOneNameForTwo(t *testing.T) {
	young, old := &subject{names: []string{"anna"}}, &subject{names: []string{"anna", "Повариха"}}
	callOut([]*subject{young, old}, "Nora")
	assert.False(t, young.named("Анна строгая"))
	assert.False(t, old.named("Анна строгая"))
	assert.True(t, old.named("позови повариху"), "a name of its own still says who")
	namesake := &subject{names: []string{"nora"}}
	callOut([]*subject{namesake}, "Nora")
	assert.False(t, namesake.named("Нора, садись"), "the owner is called so")
}

func TestUnreadStretches(t *testing.T) {
	u := unread("j")
	n, left := goneThrough([]Version{
		{MadeOf: []Stretch{{"j", 1, 4}, {u, 5, 9}}}, {MadeOf: []Stretch{{"another", 1, 99}}}, {},
	}, "j")
	assert.Equal(t, 9, n)
	assert.Equal(t, []Stretch{{u, 5, 9}}, left, "a hand that names no stretch takes nothing back")
	_, left = goneThrough([]Version{{MadeOf: []Stretch{{u, 5, 9}}}, {MadeOf: []Stretch{{"j", 5, 9}}}}, "j")
	assert.Empty(t, left)
	assert.Equal(t, []Stretch{{u, 5, 5}, {u, 8, 9}, {"j", 6, 7}}, without([]Stretch{{u, 5, 9}, {"j", 6, 7}}, u, 6, 7))
}

func TestParseEndings(t *testing.T) {
	es, ok := parseEndings("Here:\n```json\n[{\"old\": \"#1\", \"new\": [4], \"was\": \"w\"}, {\"old\": null}]\n```")
	assert.True(t, ok)
	assert.Equal(t, []ending{{1, 4, "w"}}, es)
	_, ok = parseEndings("[]")
	assert.True(t, ok)
	_, ok = parseEndings("none of them")
	assert.False(t, ok)
}

func TestQuotaBack(t *testing.T) {
	for words, want := range map[string]time.Duration{
		"Please try again in 19.5s. Need more?": 19500 * time.Millisecond, "try again in 7m12s.": 432 * time.Second,
		"Try again in 5 seconds. Passed model=m": 5 * time.Second, "try again in 2h; then try again in 620ms": 620 * time.Millisecond,
		"retry after 3 minutes": 3 * time.Minute, "the quota is used up": 0,
	} {
		assert.Equal(t, want, quotaBack(&openai.Error{Message: words}), words)
	}
}

func TestParse(t *testing.T) {
	ok := []statement{{"what", "x", []int{1, 2}, []int{3}}}
	for in, want := range map[string][]statement{
		`[{"says":"what","text":"x","lines":[1,2],"instead_of":[3]}]`:                                                        ok,
		"Sure [1]:\n```json\n[{\"says\":\"What \",\"text\":\"x\",\"lines\":[\"1\",\"#2\"],\"instead_of\":3}]\n``` done":      ok,
		`<think>[{"says":"what","text":"no"}]</think>{"items":[{"says":"what","text":"x","lines":"1, 2","instead_of":[3]}]}`: ok,
		`[{"says":"what","text":"x","lines":[1,2],"instead_of":[3]},{"says":"what","text":"cut sh`:                           ok,
		`[]`:                             nil,
		"```json\n[]```":                 nil,
		"Nothing new:\n```json\n[]\n```": nil,
	} {
		got, good := parse(in)
		assert.True(t, good, in)
		assert.Equal(t, want, got, in)
	}
	for _, in := range []string{"", "nothing", "null", "I keep [] of it", `[1,2]`, `[{"text":"no says"}]`,
		`[{"says":"what","text":"cut in the first","lines":[1],"instead_of":[]`, "<think>[{\"says\":\"what\",\"text\":\"a draft\"}] or",
		"[{\"says\": \"what\", \"lines\":\n[]\n"} {
		_, good := parse(in)
		assert.False(t, good, in)
	}
}

func TestJoin(t *testing.T) {
	assert.Equal(t, []Stretch{{"a", 1, 9}, {"b", 2, 2}}, join([]Stretch{{"a", 5, 9}, {"b", 2, 2}, {"a", 1, 4}}, 64))
	assert.Equal(t, []Stretch{{"a", 1, 1}, {"a", 10, 12}}, join([]Stretch{{"a", 1, 1}, {"a", 10, 10}, {"a", 12, 12}}, 2))
}

func TestNamed(t *testing.T) {
	s := &subject{names: []string{"bruno", "lida", "xy", "mira"}}
	callOut([]*subject{s})
	for text, want := range map[string]bool{"А Бруно был пекарем": true, "видела Лиду": true, "in Bruno's hands": true,
		"solid": false, "этот мир": false, "мирно": false, "у Миры": true, "с Мирой": true, "xy": false, "Глеб": false} {
		assert.Equal(t, want, s.named(text), text)
	}
}
