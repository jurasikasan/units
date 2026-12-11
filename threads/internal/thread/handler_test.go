package thread

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

// fakeRepo records what reached storage; the HTTP rules are what is tested
// here, the SQL in repository_test.go against a real Postgres.
type fakeRepo struct {
	appended []*Entry
	page     *Page
	filter   *Filter
	tpage    *ThreadPage
	threads  []Thread
	err      error
}

func (f *fakeRepo) CreateThread(context.Context, *Thread) error { return f.err }
func (f *fakeRepo) GetThread(context.Context, uuid.UUID) (*Thread, error) {
	return nil, f.err
}
func (f *fakeRepo) ListThreads(_ context.Context, fl Filter, p ThreadPage) ([]Thread, error) {
	f.filter = &fl
	f.tpage = &p
	if f.threads == nil {
		return []Thread{}, f.err
	}
	return f.threads, f.err
}
func (f *fakeRepo) DeleteThread(context.Context, uuid.UUID) error { return f.err }
func (f *fakeRepo) Append(_ context.Context, e *Entry) error {
	f.appended = append(f.appended, e)
	return f.err
}
func (f *fakeRepo) Entries(_ context.Context, _ uuid.UUID, p Page) ([]Entry, error) {
	f.page = &p
	return []Entry{}, f.err
}

func serve(repo *fakeRepo, method, path, body string) *httptest.ResponseRecorder {
	r := mux.NewRouter()
	RegisterRoutes(r, NewHandler(NewService(repo)))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

const tid = "/threads/11111111-1111-1111-1111-111111111111"

func TestAppendStatus(t *testing.T) {
	cases := []struct {
		name string
		body string
		err  error
		want int
	}{
		{"a create", `{"sender":"` + alice.String() + `","kind":"create","content":[{"type":"text","text":"hi"}]}`, nil, 201},
		{"a field the entry does not have", `{"sender":"` + alice.String() + `","kind":"join","role":"user"}`, nil, 400},
		{"a field a block does not have", `{"sender":"` + alice.String() + `","kind":"create","content":[{"type":"text","text":"hi","role":"user"}]}`, nil, 400},
		{"a join with content", `{"sender":"` + alice.String() + `","kind":"join","content":[{"type":"text","text":"hi"}]}`, nil, 400},
		{"no such thread", `{"sender":"` + alice.String() + `","kind":"join"}`, ErrNotFound, 404},
		{"a data block", `{"sender":"` + alice.String() + `","kind":"create","content":[{"type":"data","schema":"https://example.org/s/v1","data":{"a":1}}]}`, nil, 201},
		{"a data block without schema", `{"sender":"` + alice.String() + `","kind":"create","content":[{"type":"data","data":{"a":1}}]}`, nil, 400},
		{"a data block whose data is not an object", `{"sender":"` + alice.String() + `","kind":"create","content":[{"type":"data","schema":"https://example.org/s/v1","data":[1]}]}`, nil, 400},
		{"occurred, a moment", `{"sender":"` + alice.String() + `","kind":"join","occurred":{"start":"2026-11-27T21:00:12.5Z"}}`, nil, 201},
		{"occurred, a span", `{"sender":"` + alice.String() + `","kind":"join","occurred":{"start":"2026-11-27T21:00:12Z","end":"2026-11-27T21:00:13Z"}}`, nil, 201},
		{"occurred ending before it starts", `{"sender":"` + alice.String() + `","kind":"join","occurred":{"start":"2026-11-27T21:00:13Z","end":"2026-11-27T21:00:12Z"}}`, nil, 400},
		{"occurred without start", `{"sender":"` + alice.String() + `","kind":"join","occurred":{"end":"2026-11-27T21:00:12Z"}}`, nil, 400},
		{"occurred with a field it does not have", `{"sender":"` + alice.String() + `","kind":"join","occurred":{"start":"2026-11-27T21:00:12Z","at":"x"}}`, nil, 400},
		{"occurred not a time", `{"sender":"` + alice.String() + `","kind":"join","occurred":{"start":"yesterday"}}`, nil, 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(&fakeRepo{err: tc.err}, http.MethodPost, tid+"/entries", tc.body)
			require.Equal(t, tc.want, rec.Code, rec.Body.String())
		})
	}
}

// A join's content is stored as an empty list, not null: readers range over it.
func TestAppendStoresEmptyContentAsList(t *testing.T) {
	repo := &fakeRepo{}
	rec := serve(repo, http.MethodPost, tid+"/entries", `{"sender":"`+alice.String()+`","kind":"join"}`)
	require.Equal(t, 201, rec.Code)
	require.NotNil(t, repo.appended[0].Content)
	require.Contains(t, rec.Body.String(), `"content":[]`)
}

// occurred is kept as the writer's instant, said in UTC, and returned.
func TestAppendKeepsOccurredInUTC(t *testing.T) {
	repo := &fakeRepo{}
	rec := serve(repo, http.MethodPost, tid+"/entries", `{"sender":"`+alice.String()+
		`","kind":"join","occurred":{"start":"2026-11-27T23:00:12.5+02:00","end":"2026-11-27T21:00:13Z"}}`)
	require.Equal(t, 201, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"occurred":{"start":"2026-11-27T21:00:12.5Z","end":"2026-11-27T21:00:13Z"}`)
	require.Equal(t, time.UTC, repo.appended[0].Occurred.Start.Location())
}

func TestAppendWithoutOccurredReturnsNone(t *testing.T) {
	rec := serve(&fakeRepo{}, http.MethodPost, tid+"/entries", `{"sender":"`+alice.String()+`","kind":"join"}`)
	require.Equal(t, 201, rec.Code)
	require.NotContains(t, rec.Body.String(), "occurred")
}

func TestEntriesPage(t *testing.T) {
	cases := []struct {
		query string
		want  *Page // nil: refused with 400
	}{
		{"", &Page{Limit: 100}},
		{"?after=7&limit=5", &Page{After: 7, Limit: 5}},
		{"?before=7", &Page{Before: 7, Limit: 100}},
		{"?tail=true&limit=20", &Page{Tail: true, Limit: 20}},
		{"?tail=false", &Page{Limit: 100}},
		{"?after=1&before=9", nil},
		{"?tail=true&after=1", nil},
		{"?before=0", nil},
		{"?limit=0", nil},
		{"?limit=1001", nil},
		{"?after=x", nil},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			repo := &fakeRepo{}
			rec := serve(repo, http.MethodGet, tid+"/entries"+tc.query, "")
			if tc.want == nil {
				require.Equal(t, 400, rec.Code, rec.Body.String())
				require.Nil(t, repo.page)
				return
			}
			require.Equal(t, 200, rec.Code, rec.Body.String())
			require.Equal(t, *tc.want, *repo.page)
		})
	}
}

func TestBadIDs(t *testing.T) {
	require.Equal(t, 400, serve(&fakeRepo{}, http.MethodGet, "/threads/nope", "").Code)
	require.Equal(t, 400, serve(&fakeRepo{}, http.MethodGet, "/threads?member=nope", "").Code)
	require.Equal(t, 404, serve(&fakeRepo{err: ErrNotFound}, http.MethodDelete, tid, "").Code)
	require.Equal(t, 204, serve(&fakeRepo{}, http.MethodDelete, tid, "").Code)
}

// A data block comes back as written: its schema and its object, untouched.
func TestAppendReturnsDataBlockAsWritten(t *testing.T) {
	repo := &fakeRepo{}
	block := `{"type":"data","schema":"https://example.org/s/v1","data":{"route":"tested","calls":[1,2],"ok":true}}`
	rec := serve(repo, http.MethodPost, tid+"/entries", `{"sender":"`+alice.String()+`","kind":"create","content":[`+block+`]}`)
	require.Equal(t, 201, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"content":[`+block+`]`)
	require.Equal(t, "https://example.org/s/v1", repo.appended[0].Content[0].Schema)
}

// ?name= reaches storage as written; absent or empty, it does not narrow.
func TestListByName(t *testing.T) {
	repo := &fakeRepo{}
	require.Equal(t, 200, serve(repo, http.MethodGet, "/threads?name=rt-1%20a", "").Code)
	require.NotNil(t, repo.filter.Name)
	require.Equal(t, "rt-1 a", *repo.filter.Name)
	require.Equal(t, 200, serve(repo, http.MethodGet, "/threads?name=", "").Code)
	require.Nil(t, repo.filter.Name)
}

// idle_before, limit and after reach storage as asked; what is malformed is
// a 400 before storage is asked anything.
func TestListIdleAndPage(t *testing.T) {
	repo := &fakeRepo{}
	require.Equal(t, 200, serve(repo, http.MethodGet, "/threads", "").Code)
	require.Nil(t, repo.filter.IdleBefore)
	require.Equal(t, ThreadPage{Limit: DefaultThreadLimit + 1}, *repo.tpage)

	repo = &fakeRepo{}
	rec := serve(repo, http.MethodGet, "/threads?idle_before=2026-09-12T10:00:00%2B02:00&limit=5", "")
	require.Equal(t, 200, rec.Code, rec.Body.String())
	require.True(t, repo.filter.IdleBefore.Equal(time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)))
	require.Equal(t, 6, repo.tpage.Limit)
	require.Empty(t, rec.Header().Get("Link"))

	for _, q := range []string{"idle_before=yesterday", "limit=0", "limit=1001", "limit=x", "after=nope", "after=bm9wZQ"} {
		repo := &fakeRepo{}
		require.Equal(t, 400, serve(repo, http.MethodGet, "/threads?"+q, "").Code, q)
		require.Nil(t, repo.tpage, q)
	}
}

// One thread more than the limit means a next page: a Link header that keeps
// the filters and carries the last thread's cursor, which reaches storage.
func TestListLinksTheNextPage(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 30, 0, 123456000, time.UTC)
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	repo := &fakeRepo{threads: []Thread{{ID: a, CreatedAt: at}, {ID: b, CreatedAt: at}, {ID: c, CreatedAt: at}}}
	rec := serve(repo, http.MethodGet, "/threads?name=x&limit=2", "")
	require.Equal(t, 200, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), c.String())
	link := rec.Header().Get("Link")
	require.Regexp(t, `^</threads\?after=[A-Za-z0-9_-]+&limit=2&name=x>; rel="next"$`, link)

	next := strings.TrimPrefix(strings.SplitN(link, ">", 2)[0], "<")
	repo = &fakeRepo{}
	require.Equal(t, 200, serve(repo, http.MethodGet, next, "").Code)
	require.Equal(t, &ThreadKey{CreatedAt: at, ID: b}, repo.tpage.After)
	require.Equal(t, "x", *repo.filter.Name)
}
