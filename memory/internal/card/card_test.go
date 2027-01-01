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
// check.sh starts one when docker is there. Each test has owners of its own.

type served struct {
	t *testing.T
	h http.Handler
}

func serve(t *testing.T) served {
	t.Helper()
	dsn := os.Getenv("MEMORY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("MEMORY_TEST_DATABASE_URL not set")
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
	s.want(201, "POST", at, `{"name":"Тихон","marks":[{"sense":"sight","value":"urn:body:tikhon"}]}`, &tikhon)
	s.want(201, "POST", at, `{"name":"keyboard","marks":[{"sense":"sight","value":"urn:thing:keyboard"}]}`, &keys)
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
	s.want(201, "POST", v, `{"after":0,"lines":[{"says":"what","text":"бариста","by":"seen"}]}`, nil)
	s.want(201, "POST", v, `{"after":1,"lines":[{"says":"lived","text":"есть вторая Алиса","by":"told","teller":"urn:body:pasha","rests_on":[{"journal":"j","from":7,"to":7}]}]}`, nil)
	s.want(409, "POST", v, `{"after":1,"feeling":0}`, nil)
	s.want(400, "POST", v, `{"after":7,"feeling":0}`, nil)
	s.want(201, "POST", v, `{"after":2,"feeling":-0.5}`, nil) // a cat's: no words in it
	var vs []Version
	s.want(200, "GET", v, "", &vs)
	require.Len(t, vs, 3)
	require.Equal(t, "бариста", vs[0].Lines[0].Text)
	require.Equal(t, "urn:body:pasha", vs[1].Lines[0].Teller)
	require.Equal(t, []Source{{"j", 7, 7}}, vs[1].Lines[0].RestsOn)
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
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = s.ask("POST", at+"/"+c.ID.String()+"/versions", `{"after":0,"feeling":0}`)
		}()
	}
	wg.Wait()
	n := map[int]int{}
	for _, c := range codes {
		n[c]++
	}
	require.Equal(t, map[int]int{201: 1, 409: 7}, n)
}

func TestWhatIsNotAsTheContractHasIt(t *testing.T) {
	// Refused before the store is asked, so none is needed.
	r := mux.NewRouter()
	RegisterRoutes(r, NewHandler(NewService(nil)))
	s := served{t, r}
	at := cardsOf(uuid.New())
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
