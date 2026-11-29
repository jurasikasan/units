package task

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

// "X also waits for Y" was said with the whole-set PUT in the lab, and X's
// other link dropped without a word (UNIT-156). Adding one leaves the others.
func TestAddDependencyKeepsTheRestOfTheSet(t *testing.T) {
	ctx := context.Background()
	fake := newFakeRepo()
	svc := &Service{repo: fake}

	x := seed(fake, "ABC-149", StatusTodo)
	old := seed(fake, "ABC-148", StatusTodo)
	added := seed(fake, "ABC-155", StatusTodo)
	_, err := svc.SetDependencies(ctx, x.ID, DependenciesRequest{DependsOn: []string{old.ID.String()}})
	require.NoError(t, err)

	got, err := svc.AddDependency(ctx, x.ID, DependencyRequest{DependsOn: added.ID.String()})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{old.ID, added.ID}, got.DependsOn, "the old link stays, the new one is added")

	// Said twice, it is the same state: no error, no duplicate.
	got, err = svc.AddDependency(ctx, x.ID, DependencyRequest{DependsOn: added.ID.String()})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{old.ID, added.ID}, got.DependsOn)
}

func TestAddDependencyRefusesWhatThePutRefuses(t *testing.T) {
	ctx := context.Background()
	fake := newFakeRepo()
	svc := &Service{repo: fake}
	x := seed(fake, "ABC-1", StatusTodo)

	_, err := svc.AddDependency(ctx, x.ID, DependencyRequest{DependsOn: "ABC-2"})
	require.True(t, errors.Is(err, ErrInvalid), "a handle is not a UUID here: %v", err)

	_, err = svc.AddDependency(ctx, uuid.New(), DependencyRequest{DependsOn: x.ID.String()})
	require.True(t, errors.Is(err, ErrNotFound), "%v", err)
}

// The add goes through the same path as the PUT, so work in progress given
// an open dependency is parked by it too.
func TestAddDependencyParksWorkInProgress(t *testing.T) {
	ctx := context.Background()
	fake := newFakeRepo()
	svc := &Service{repo: fake, events: &recorder{}}

	executor := "executor"
	x := seed(fake, "ABC-5", StatusInProgress)
	x.Assignee = &executor
	blocker := seed(fake, "ABC-4", StatusTodo)

	got, err := svc.AddDependency(ctx, x.ID, DependencyRequest{DependsOn: blocker.ID.String()})
	require.NoError(t, err)
	require.Equal(t, StatusTodo, got.Status)
	require.Equal(t, executor, *got.Assignee)
}

func TestRemoveDependencyKeepsTheRestOfTheSet(t *testing.T) {
	ctx := context.Background()
	fake := newFakeRepo()
	svc := &Service{repo: fake}

	x := seed(fake, "ABC-1", StatusTodo)
	a := seed(fake, "ABC-2", StatusTodo)
	b := seed(fake, "ABC-3", StatusTodo)
	_, err := svc.SetDependencies(ctx, x.ID, DependenciesRequest{DependsOn: []string{a.ID.String(), b.ID.String()}})
	require.NoError(t, err)

	got, err := svc.RemoveDependency(ctx, x.ID, a.ID)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{b.ID}, got.DependsOn)

	// Not there any more: the same state, not an error, so a retry is safe.
	got, err = svc.RemoveDependency(ctx, x.ID, a.ID)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{b.ID}, got.DependsOn)

	_, err = svc.RemoveDependency(ctx, uuid.New(), a.ID)
	require.True(t, errors.Is(err, ErrNotFound), "%v", err)
}

// Over HTTP against the real schema: one link added and removed by its own
// verb, and a ring closed by an add refused as the PUT refuses it.
func TestLiveOneDependencyOverHTTP(t *testing.T) {
	svc := liveService(t)
	ctx := context.Background()
	_, err := svc.CreateProject(ctx, CreateProjectRequest{Key: "ABC", Name: "a project"})
	require.NoError(t, err)
	newTask := func(goal string) *Task {
		t.Helper()
		got, err := svc.Create(ctx, CreateRequest{
			ProjectKey: "ABC", Goal: goal, AcceptanceCriteria: "it is done", Reporter: "ann",
		})
		require.NoError(t, err)
		return got
	}
	a, b, c := newTask("a"), newTask("b"), newTask("c")

	r := mux.NewRouter()
	RegisterRoutes(r, NewHandler(svc))
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/tasks/"+path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	// a waits for b, then also for c.
	rec := call(http.MethodPost, a.ID.String()+"/dependencies", `{"depends_on":"`+b.ID.String()+`"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = call(http.MethodPost, a.ID.String()+"/dependencies", `{"depends_on":"`+c.ID.String()+`"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got, err := svc.Get(ctx, a.ID)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{b.ID, c.ID}, got.DependsOn)

	// c waiting for a would close a → c → a: refused, nothing written.
	rec = call(http.MethodPost, c.ID.String()+"/dependencies", `{"depends_on":"`+a.ID.String()+`"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "depend on itself")
	got, err = svc.Get(ctx, c.ID)
	require.NoError(t, err)
	require.Empty(t, got.DependsOn)

	// A link to nothing is the caller's mistake.
	rec = call(http.MethodPost, a.ID.String()+"/dependencies", `{"depends_on":"`+uuid.NewString()+`"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

	// a stops waiting for b; c stays.
	rec = call(http.MethodDelete, a.ID.String()+"/dependencies/"+b.ID.String(), "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got, err = svc.Get(ctx, a.ID)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{c.ID}, got.DependsOn)
}
