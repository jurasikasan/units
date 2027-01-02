package card

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jurasikasan/units/memory/internal/db"
	"github.com/stretchr/testify/require"
)

// The routes over a real Postgres when MEMORY_TEST_DATABASE_URL names one;
// check.sh starts one. Each test has owners of its own.

type served struct {
	t *testing.T
	h http.Handler
}

func serve(t *testing.T) served {
	t.Helper()
	dsn := os.Getenv("MEMORY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("MEMORY_TEST_DATABASE_URL not set, SKIPPED: bash check.sh starts a Postgres and runs it")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	require.NoError(t, db.Migrate(context.Background(), pool))
	r := mux.NewRouter()
	RegisterRoutes(r, NewHandler(NewService(NewPGXRepository(pool))))
	return served{t, r}
}

func (s served) ask(method, path, body string) (int, string) {
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewBufferString(body)))
	return rec.Code, rec.Body.String()
}

func (s served) want(status int, method, path, body string, out any) string {
	s.t.Helper()
	code, got := s.ask(method, path, body)
	require.Equal(s.t, status, code, "%s %s: %s", method, path, got)
	if out != nil {
		require.NoError(s.t, json.Unmarshal([]byte(got), out))
	}
	return got
}

func cardsOf(owner uuid.UUID) string { return "/owners/" + owner.String() + "/cards" }

func TestACardIsFoundByAnyOfItsMarks(t *testing.T) {
	s := serve(t)
	at := cardsOf(uuid.New())
	var tikhon, keys, got Card
	s.want(201, "POST", at, `{"marks":[{"sense":"sight","value":"urn:body:tikhon"}]}`, &tikhon)
	s.want(201, "POST", at, `{"marks":[{"sense":"sight","value":"urn:thing:keyboard"}]}`, &keys)
	require.Nil(t, tikhon.Now)

	s.want(201, "POST", at+"/"+tikhon.ID.String()+"/versions", `{"after":0,"feeling":0.6,
		"lines":[{"says":"what","text":"часовщик","by":"seen"},{"says":"lived","text":"починил мои часы","by":"seen"},
		{"says":"expect","text":"расскажет про ЭВМ","by":"guessed"}],
		"made_of":[{"journal":"urn:threads:thread:a","from":3,"to":90}]}`, nil)

	var near []Card
	s.want(200, "GET", at+"?mark=sight:urn:body:tikhon&mark=sight:urn:body:nobody", "", &near)
	require.Len(t, near, 1)
	require.Equal(t, "починил мои часы", near[0].Now.Lines[1].Text)
	require.InDelta(t, 0.6, *near[0].Now.Feeling, 1e-9)
	require.Equal(t, []Source{{"urn:threads:thread:a", 3, 90}}, near[0].Now.MadeOf)

	// The sense is part of a mark: the same words heard are not what was seen.
	s.want(200, "GET", at+"?mark=hearing:urn:body:tikhon", "", &near)
	require.Empty(t, near)

	s.want(200, "POST", at+"/"+tikhon.ID.String()+"/marks", `{"marks":[{"sense":"hearing","value":"voice 1"}]}`, &got)
	require.Len(t, got.Marks, 2)
	s.want(200, "GET", at+"?mark=hearing:voice%201&mark=sight:urn:body:tikhon", "", &near)
	require.Len(t, near, 1, "two marks of one card bring it up once")

	s.want(200, "GET", at, "", &near)
	require.Len(t, near, 2)
}

func TestAVoiceTurnsOutToBeSomebodyKnown(t *testing.T) {
	s := serve(t)
	at := cardsOf(uuid.New())
	var voice, pasha Card
	s.want(201, "POST", at, `{"marks":[{"sense":"hearing","value":"voice 2"}]}`, &voice)
	s.want(201, "POST", at, `{"marks":[{"sense":"sight","value":"urn:body:pasha"}]}`, &pasha)
	s.want(409, "POST", at, `{"marks":[{"sense":"smell","value":"coffee"},{"sense":"hearing","value":"voice 2"}]}`, nil)
	var all []Card
	s.want(200, "GET", at, "", &all)
	require.Len(t, all, 2, "a refused card leaves nothing")

	s.want(200, "POST", at+"/"+pasha.ID.String()+"/marks", `{"marks":[{"sense":"hearing","value":"voice 2"}]}`, &pasha)
	require.Len(t, pasha.Marks, 2)
	s.want(200, "GET", at+"/"+voice.ID.String(), "", &voice)
	require.Empty(t, voice.Marks)

	// Where it came from is not lost, and it can go back or nowhere.
	var was, is []MarkSpan
	s.want(200, "GET", at+"/"+voice.ID.String()+"/marks", "", &was)
	s.want(200, "GET", at+"/"+pasha.ID.String()+"/marks", "", &is)
	require.Len(t, was, 1)
	require.NotNil(t, was[0].Until)
	require.Len(t, is, 2)
	require.Equal(t, Mark{"hearing", "voice 2"}, is[1].Mark)
	require.Nil(t, is[1].Until)
	require.Equal(t, *was[0].Until, is[1].Since)

	s.want(200, "POST", at+"/"+pasha.ID.String()+"/marks", `{"marks":[{"sense":"hearing","value":"voice 2"}]}`, nil)
	s.want(200, "GET", at+"/"+pasha.ID.String()+"/marks", "", &is)
	require.Len(t, is, 2, "led here already, it is not led again")
	s.want(200, "DELETE", at+"/"+voice.ID.String()+"/marks?mark=hearing:voice%202", "", nil)
	s.want(200, "GET", at+"?mark=hearing:voice%202", "", &all)
	require.Len(t, all, 1, "a card takes off only what leads to it")
	s.want(200, "DELETE", at+"/"+pasha.ID.String()+"/marks?mark=hearing:voice%202", "", &pasha)
	require.Equal(t, []Mark{{"sight", "urn:body:pasha"}}, pasha.Marks)
	s.want(200, "GET", at+"?mark=hearing:voice%202", "", &all)
	require.Empty(t, all)
}

// What is asked wrongly is refused: a mark let fall would be all cards.
func TestAWrongQueryIsNotEverybody(t *testing.T) {
	s := serve(t)
	at := cardsOf(uuid.New())
	s.want(201, "POST", at, `{"marks":[{"sense":"sight","value":"x"}]}`, nil)
	for _, q := range []string{"?mark=sight:nobody;1", "?mark=sight:100%", "?marks=sight:x", "?mark=sight:%00", "?mark=sight:%ff", "?mark="} {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest("GET", at, nil)
		r.URL.RawQuery = q[1:]
		s.h.ServeHTTP(rec, r)
		require.Equal(t, 400, rec.Code, "%s: %s", q, rec.Body.String())
	}
}

func TestTheLastThoughtOverComesFirst(t *testing.T) {
	s := serve(t)
	at := cardsOf(uuid.New())
	var c [3]Card
	for i := range c {
		s.want(201, "POST", at, fmt.Sprintf(`{"marks":[{"sense":"sight","value":"%d"}]}`, i), &c[i])
	}
	order := func() (out []int) {
		var all []Card
		s.want(200, "GET", at, "", &all)
		for _, a := range all {
			for i := range c {
				if c[i].ID == a.ID {
					out = append(out, i)
				}
			}
		}
		return out
	}
	require.Equal(t, []int{2, 1, 0}, order())
	s.want(201, "POST", at+"/"+c[1].ID.String()+"/versions", `{"after":0,"feeling":0}`, nil)
	require.Equal(t, []int{1, 2, 0}, order())
}

// Marks moved off a card while it is forgotten: each waits for the other, none
// fails.
func TestMovingMarksOffACardBeingForgotten(t *testing.T) {
	s := serve(t)
	at := cardsOf(uuid.New())
	var to Card
	s.want(201, "POST", at, `{"marks":[{"sense":"sight","value":"to"}]}`, &to)
	var marks []string
	for i := range MaxMarks {
		marks = append(marks, fmt.Sprintf(`{"sense":"hearing","value":"%d"}`, i))
	}
	all := `{"marks":[` + strings.Join(marks, ",") + `]}`
	for range 20 {
		var from Card
		s.want(201, "POST", at, strings.ReplaceAll(all, "hearing", "smell"), &from)
		s.want(200, "POST", at+"/"+from.ID.String()+"/marks", all, nil)
		var wg sync.WaitGroup
		var moved, gone int
		wg.Add(2)
		go func() { defer wg.Done(); moved, _ = s.ask("POST", at+"/"+to.ID.String()+"/marks", all) }()
		go func() { defer wg.Done(); gone, _ = s.ask("DELETE", at+"/"+from.ID.String(), "") }()
		wg.Wait()
		require.Equal(t, [2]int{200, 204}, [2]int{moved, gone})
	}
}

// The same marks asked for at once in opposite orders: one at a time, so that
// neither waits for the other for ever, and no mark ends before it began.
func TestTheSameMarksAskedForAtOnce(t *testing.T) {
	s := serve(t)
	at := cardsOf(uuid.New())
	var a, b Card
	s.want(201, "POST", at, `{"marks":[{"sense":"sight","value":"a"}]}`, &a)
	s.want(201, "POST", at, `{"marks":[{"sense":"sight","value":"b"}]}`, &b)
	both := func(one, other func() int) [2]int {
		var wg sync.WaitGroup
		var got [2]int
		wg.Add(2)
		go func() { defer wg.Done(); got[0] = one() }()
		go func() { defer wg.Done(); got[1] = other() }()
		wg.Wait()
		return got
	}
	ask := func(path, body string) func() int {
		return func() int { code, _ := s.ask("POST", path, body); return code }
	}
	for round := range 30 {
		var there, back []string
		for i := range MaxMarks {
			there = append(there, fmt.Sprintf(`{"sense":"smell","value":"%d %d"}`, round, i))
			back = append([]string{there[i]}, back...)
		}
		one, other := `{"marks":[`+strings.Join(there, ",")+`]}`, `{"marks":[`+strings.Join(back, ",")+`]}`
		got := both(ask(at, one), ask(at, other))
		require.ElementsMatch(t, []int{201, 409}, got[:])
		require.Equal(t, [2]int{200, 200}, both(ask(at+"/"+a.ID.String()+"/marks", one), ask(at+"/"+b.ID.String()+"/marks", other)))
	}
	for _, c := range []Card{a, b} {
		var spans []MarkSpan
		s.want(200, "GET", at+"/"+c.ID.String()+"/marks", "", &spans)
		for _, m := range spans {
			require.True(t, m.Until == nil || !m.Until.Before(m.Since), "%v", m)
		}
	}
}

func TestEachMemoryIsItsOwners(t *testing.T) {
	s := serve(t)
	alice, mira := cardsOf(uuid.New()), cardsOf(uuid.New())
	const same = `{"marks":[{"sense":"sight","value":"urn:body:yurii"}]}`
	var hers, others Card
	s.want(201, "POST", alice, same, &hers)
	s.want(201, "POST", mira, same, &others)
	id := "/" + hers.ID.String()
	s.want(404, "GET", mira+id, "", nil)
	s.want(404, "GET", mira+id+"/versions", "", nil)
	s.want(404, "POST", mira+id+"/versions", `{"after":0,"feeling":1}`, nil)
	s.want(404, "POST", mira+id+"/marks", same, nil)
	s.want(404, "DELETE", mira+id, "", nil)
	var near []Card
	s.want(200, "GET", mira+"?mark=sight:urn:body:yurii", "", &near)
	require.Len(t, near, 1)
	require.Equal(t, others.ID, near[0].ID)
}

func TestWhatWasKnownStays(t *testing.T) {
	s := serve(t)
	at := cardsOf(uuid.New())
	var c Card
	s.want(201, "POST", at, `{"marks":[{"sense":"sight","value":"urn:body:pasha"}]}`, &c)
	v := at + "/" + c.ID.String() + "/versions"
	s.want(201, "POST", v, `{"after":0,"name":"голос из кафе","lines":[{"says":"what","text":"бариста","by":"seen"}]}`, nil)
	s.want(201, "POST", v, `{"after":1,"name":"Паша","lines":[{"says":"lived","text":"есть вторая Алиса","by":"told","teller":"urn:body:pasha","rests_on":[{"journal":"j","from":7,"to":7}]}]}`, nil)
	s.want(200, "GET", at+"/"+c.ID.String(), "", &c)
	require.Equal(t, 2, c.Now.Number)
	require.Equal(t, "Паша", c.Now.Name)
	s.want(409, "POST", v, `{"after":1,"feeling":0}`, nil)
	s.want(400, "POST", v, `{"after":7,"feeling":0}`, nil)
	s.want(201, "POST", v, `{"after":2,"feeling":-0.5}`, nil) // a cat's: no words in it
	var vs []Version
	s.want(200, "GET", v, "", &vs)
	require.Len(t, vs, 3)
	require.Equal(t, "бариста", vs[0].Lines[0].Text)
	require.Equal(t, "urn:body:pasha", vs[1].Lines[0].Teller)
	require.Equal(t, []Source{{"j", 7, 7}}, vs[1].Lines[0].RestsOn)
	require.Equal(t, "голос из кафе", vs[0].Name)
	require.Empty(t, vs[2].Lines)

	s.want(204, "DELETE", at+"/"+c.ID.String(), "", nil)
	s.want(404, "GET", v, "", nil)
	s.want(201, "POST", at, `{"marks":[{"sense":"sight","value":"urn:body:pasha"}]}`, nil)
}

func TestTwoThinkingAtOnceDoNotLoseOne(t *testing.T) {
	s := serve(t)
	at := cardsOf(uuid.New())
	var c Card
	s.want(201, "POST", at, `{"marks":[{"sense":"sight","value":"x"}]}`, &c)
	// Many rounds: in the first the pool opens its connections one by one,
	// and the writers hardly meet.
	for round := range 40 {
		var wg sync.WaitGroup
		codes := make([]int, 8)
		for i := range codes {
			wg.Add(1)
			go func() {
				defer wg.Done()
				codes[i], _ = s.ask("POST", at+"/"+c.ID.String()+"/versions", fmt.Sprintf(`{"after":%d,"feeling":0}`, round))
			}()
		}
		wg.Wait()
		n := map[int]int{}
		for _, c := range codes {
			n[c]++
		}
		require.Equal(t, map[int]int{201: 1, 409: 7}, n)
	}
}

func TestWhatIsNotAsTheContractHasIt(t *testing.T) {
	// Refused before the store is asked, so none is needed.
	r := mux.NewRouter()
	RegisterRoutes(r, NewHandler(NewService(nil)))
	s := served{t, r}
	at := cardsOf(uuid.New())
	many := func(n int, one string) string { return strings.TrimSuffix(strings.Repeat(one+",", n), ",") }
	numbered := func(n int) string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf(`{"sense":"sight","value":"%d"}`, i))
		}
		return strings.Join(out, ",")
	}
	const ok, source = `{"says":"what","text":"x","by":"seen"}`, `{"journal":"j","from":1,"to":1}`
	v := at + "/" + uuid.New().String() + "/versions"
	line := func(l string) string { return `{"after":0,"lines":[` + l + `]}` }
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/owners/alice/cards", `{"marks":[{"sense":"sight","value":"x"}]}`},
		{"POST", at, `{"marks":[]}`},
		{"POST", at, `{"marks":[{"sense":"Sight","value":"x"}]}`},
		{"POST", at, `{"marks":[{"sense":"sight","value":" "}]}`},
		{"POST", at, `{"marks":[{"sense":"sight","value":"x"},{"sense":"sight","value":"x"}]}`},
		{"POST", at, `{"marks":[{"sense":"sight","value":"x"}],"mood":1}`},
		{"GET", at + "?mark=tikhon", ""},
		{"POST", cardsOf(uuid.Nil), `{"marks":[{"sense":"sight","value":"x"}]}`},
		{"POST", at, `{"marks":[{"sense":"sight","value":"x"}]} {}`},
		{"POST", at, `{"marks":[{"sense":"sight","value":"a\u0000"}]}`},
		{"POST", at, `{"marks":[` + numbered(MaxMarks+1) + `]}`},
		{"POST", at, `{"marks":[{"sense":"sight","value":"` + strings.Repeat("x", MaxValue+1) + `"}]}`},
		{"DELETE", at + "/" + uuid.New().String() + "/marks", ""},
		{"POST", v, `{"after":0,"name":"` + strings.Repeat("я", MaxName+1) + `"}`},
		{"POST", v, `{"after":0,"name":"a\u0000"}`},
		{"POST", v, line(many(MaxLines+1, ok))},
		{"POST", v, line(`{"says":"what","text":"a\u0000","by":"seen"}`)},
		{"POST", v, line(`{"says":"what","text":"x","by":"told","teller":"` + strings.Repeat("x", MaxValue+1) + `"}`)},
		{"POST", v, `{"after":0,"feeling":0,"made_of":[` + many(MaxSources+1, source) + `]}`},
		{"POST", v, `{"after":0,"feeling":0,"made_of":[{"journal":"a\u0000","from":1,"to":1}]}`},
		{"POST", v, `{"after":0,"feeling":0,"made_of":[{"journal":"` + strings.Repeat("x", MaxValue+1) + `","from":1,"to":1}]}`},
		{"POST", v, `{"after":0}`},
		{"POST", v, `{"after":-1,"feeling":0}`},
		{"POST", v, `{"after":0,"feeling":1.1}`},
		{"POST", v, line(`{"says":"likes","text":"x","by":"seen"}`)},
		{"POST", v, line(`{"says":"what","text":"x"}`)},
		{"POST", v, line(`{"says":"what","text":"x","by":"seen","teller":"pasha"}`)},
		{"POST", v, line(`{"says":"what","text":"","by":"seen"}`)},
		{"POST", v, line(fmt.Sprintf(`{"says":"what","text":%q,"by":"seen"}`, strings.Repeat("я", MaxText+1)))},
		{"POST", v, line(`{"says":"what","text":"x","by":"seen","rests_on":[{"journal":"","from":1,"to":1}]}`)},
		{"POST", v, `{"after":0,"feeling":0,"made_of":[{"journal":"j","from":5,"to":4}]}`},
	} {
		code, got := s.ask(c.method, c.path, c.body)
		require.Equal(t, 400, code, "%s %s %s: %s", c.method, c.path, c.body, got)
	}
}

// The most the contract allows is taken, counted in characters.
func TestTheMostACardTakes(t *testing.T) {
	s := serve(t)
	at := cardsOf(uuid.New())
	var c Card
	s.want(201, "POST", at, `{"marks":[{"sense":"sight","value":"`+strings.Repeat("x", MaxValue)+`"}]}`, &c)
	n := NewVersion{Name: strings.Repeat("я", MaxName)}
	for i := range MaxLines {
		n.Lines = append(n.Lines, Line{Says: []string{What, Lived, TowardMe, Expect}[i%4], Text: strings.Repeat("я", MaxText), By: []string{Seen, Told, Guessed}[i%3]})
	}
	for range MaxSources {
		n.MadeOf = append(n.MadeOf, Source{"j", 1, 1})
	}
	body, err := json.Marshal(n)
	require.NoError(t, err)
	var v Version
	s.want(201, "POST", at+"/"+c.ID.String()+"/versions", string(body), &v)
	s.want(200, "GET", at+"/"+c.ID.String(), "", &c)
	require.Equal(t, n.Lines, c.Now.Lines)
	require.Equal(t, n.Name, c.Now.Name)
	require.Equal(t, v.At, c.Now.At)
}
