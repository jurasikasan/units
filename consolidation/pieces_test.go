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
	assert.Equal(t, old, rewrite(old, ev, nil, false, &n), "what was known stays by itself")

	n = Tally{}
	got := rewrite(old, ev, []statement{{"what", "No beard.", []int{4}, []int{1}}}, false, &n)
	assert.Equal(t, []string{"No beard.", "A baker.", "Leaves soon."}, texts(got))

	got = rewrite(old, ev, []statement{{"lived", "He has no beard, says he.", []int{5}, []int{1}}}, false, &n)
	assert.Contains(t, texts(got), "A beard.", "hearsay does not take the place of what was seen")

	got = rewrite(old, ev, []statement{{"what", "I think he is a cook.", []int{6}, []int{2}}}, false, &n)
	assert.Contains(t, texts(got), "A baker.", "nor a guess of what was told")

	got = rewrite(old, ev, []statement{{"what", "A baker once, as lida says.", []int{2, 5}, []int{2}}}, false, &n)
	require.Equal(t, "A baker once, as lida says.", got[0].Text)
	assert.Equal(t, []Stretch{{"j", 2, 2}, {"j", 11, 11}}, got[0].RestsOn, "its sources go with it")

	n = Tally{}
	got = rewrite(old, ev, []statement{
		{"what", "a baker", []int{4}, nil}, {"what", "Was baking.", []int{2}, nil}, {"what", "Rich.", nil, nil},
		{"what", "Poor.", []int{99}, nil}, {"who", "x", []int{4}, nil}, {"what", " ", []int{4}, nil},
	}, false, &n)
	assert.Equal(t, old, got)
	assert.Equal(t, Tally{Repeated: 2, Unfounded: 2, Malformed: 2}, n)

	n = Tally{}
	assert.Empty(t, rewrite(nil, ev, []statement{{"what", "I am a singer.", []int{5}, nil}}, true, &n))
	assert.Equal(t, 1, n.ToldOfSelf)

	n = Tally{}
	got = rewrite(nil, ev, []statement{{"felt", "Calm.", []int{4}, nil}, {"felt", "Hot.", []int{4, 6}, nil}}, false, &n)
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
	}, false, &n)
	assert.Len(t, got, 16)
	assert.Equal(t, Tally{Written: 2, Replaced: 1, NoRoom: 1, GuessesGone: 1}, n)
	assert.NotContains(t, texts(got), "fact 0")
	assert.Equal(t, []string{"new 1", "two in one"}, texts(got)[:2])

	long := rewrite(nil, ev, []statement{{"what", strings.Repeat("ж", 900), []int{4}, nil}}, false, &n)
	assert.Len(t, []rune(long[0].Text), 500)
}

func TestEnd(t *testing.T) {
	now := []Line{
		{Says: "what", Text: "new told", By: "told", Teller: "bruno"}, {Says: "what", Text: "new guess", By: "guessed"},
		{Says: "what", Text: "was seen", By: "seen"}, {Says: "what", Text: "was told", By: "told"},
		{Says: "expect", Text: "was meant", By: "guessed"}, {Says: "lived", Text: "happened", By: "told"},
	}
	old, fresh := part(now[2:], now)
	assert.Len(t, old, 3, "what happened has happened")
	require.Len(t, fresh, 2)
	var n Tally
	got := end(now, old, fresh, []ending{{1, 4, "it was so once"}, {2, 4, "x"}, {3, 5, ""}, {9, 4, "x"}, {1, 1, "x"}}, &n)
	assert.Equal(t, []Line{now[0], now[1], {Says: "what", Text: "it was so once", By: "seen"}, now[5]}, got)
	assert.Equal(t, Tally{Replaced: 2, Past: 1}, n)
	n = Tally{}
	got = end(now, old, fresh, []ending{{1, 4, ""}, {1, 5, "no"}, {2, 5, "no"}}, &n)
	assert.Equal(t, now, got, "hearsay that leaves no past erases nothing, nor does a guess")
	assert.Equal(t, 3, n.Outranked)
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
		`[]`:                             nil,
		"```json\n[]```":                 nil,
		"Nothing new:\n```json\n[]\n```": nil,
	} {
		got, good := parse(in)
		assert.True(t, good, in)
		assert.Equal(t, want, got, in)
	}
	for _, in := range []string{"", "nothing", "null", "I keep [] of it", `[1,2]`, `[{"text":"no says"}]`,
		`[{"says":"what","text":"cut short","lines":[1],"instead_of":[]},{"says":"wh`,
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
	s := &subject{names: []string{"bruno", "lida", "xy"}}
	for text, want := range map[string]bool{"А Бруно был пекарем": true, "видела Лиду": true, "in Bruno's hands": true,
		"solid": false, "xy": false, "Глеб": false} {
		assert.Equal(t, want, s.named(text), text)
	}
}
