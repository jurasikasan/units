package space

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/jackc/pgx/v5/pgxpool"
	apiv0 "github.com/modelcontextprotocol/registry/pkg/api/v0"
)

// The store's SQL against a real Postgres (SPACE_TEST_DATABASE_URL; check.sh
// starts one in docker).
func TestPGStore(t *testing.T) {
	dsn := os.Getenv("SPACE_TEST_DATABASE_URL")
	if dsn == "" {
		fmt.Println("SPACE_TEST_DATABASE_URL not set, SKIPPED: bash check.sh starts a Postgres and runs it")
		t.Skip("SPACE_TEST_DATABASE_URL not set, SKIPPED: bash check.sh starts a Postgres and runs it")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS things, absent, occupants, sources, locations`); err != nil {
		t.Fatal(err)
	}
	st, err := NewPGStore(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewPGStore(ctx, pool); err != nil {
		t.Fatalf("migrating twice is nothing: %v", err)
	}

	made, err := Seed(ctx, st, []Location{tavern(), {Name: "square", Title: "Square"}})
	same(t, "seeded", []any{made, err}, []any{[]string{"tavern", "square"}, error(nil)})
	made, _ = Seed(ctx, st, []Location{tavern()})
	same(t, "seeded again: nothing made", len(made), 0)
	l, err := st.Location(ctx, "tavern")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "sources kept in their order, with their descriptions", []string{l.Sources[0].Name, l.Sources[1].Name, l.Sources[0].Description},
		[]string{"bard", "painting", "a bard by the fire"})
	recs, err := Records(l.Name, l.Sources[0])
	same(t, "content kept as parts", []any{len(recs), err}, []any{2, error(nil)})
	ls, _ := st.Locations(ctx)
	same(t, "every location", []any{len(ls), ls[1].Name, len(ls[1].Sources)}, []any{2, "tavern", 2})
	if _, err := st.Location(ctx, "attic"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no attic: %v", err)
	}
	if _, err := st.PutLocation(ctx, tavern(), true); !errors.Is(err, ErrExists) {
		t.Fatalf("fresh on one there: %v", err)
	}

	a := Occupant{Name: "a", Location: "tavern", Body: "http://bodies:8080/bodies/a"}
	now, prev, err := st.PutOccupant(ctx, a)
	if err != nil || prev != nil || now.Entered.IsZero() {
		t.Fatalf("a comes in: %+v %+v %v", now, prev, err)
	}
	time.Sleep(10 * time.Millisecond)
	again, prev, _ := st.PutOccupant(ctx, a)
	same(t, "the same location again: entered kept, prev the same", []any{again.Entered.Equal(now.Entered), prev.Location}, []any{true, "tavern"})
	a.Location = "square"
	moved, prev, _ := st.PutOccupant(ctx, a)
	same(t, "moved: entered anew, prev where it was", []any{moved.Entered.After(now.Entered), prev.Location}, []any{true, "tavern"})
	a.Location = "attic"
	if _, _, err := st.PutOccupant(ctx, a); !errors.Is(err, ErrUnknownLocation) {
		t.Fatalf("an unknown location: %v", err)
	}
	occ, _ := st.Occupants(ctx)
	same(t, "who is where", []any{len(occ), occ[0].Location}, []any{1, "square"})
	gone, err := st.DeleteOccupant(ctx, "a")
	same(t, "a leaves", []any{gone.Location, err}, []any{"square", error(nil)})
	if _, err := st.DeleteOccupant(ctx, "a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("gone already: %v", err)
	}

	// UNIT-329: one that left is remembered where it was, and comes back there.
	ab, err := st.Absent(ctx, "a")
	same(t, "where it was", []any{ab.Location, ab.Body, ab.Left.IsZero(), err}, []any{"square", a.Body, false, error(nil)})
	if _, _, err := st.PutOccupant(ctx, Occupant{Name: "a", Location: "attic"}); !errors.Is(err, ErrUnknownLocation) {
		t.Fatalf("back to nowhere: %v", err)
	}
	came, prev, err := st.PutOccupant(ctx, Occupant{Name: "a"})
	same(t, "refused once, it is remembered still, and comes in there", []any{came.Location, came.Body, prev == nil, err}, []any{"square", a.Body, true, error(nil)})
	stays, _, _ := st.PutOccupant(ctx, Occupant{Name: "a"})
	same(t, "asked again: where it is, since when it was", stays, came)
	abs, _ := st.Absents(ctx)
	same(t, "nobody is absent", len(abs), 0)
	_, _ = st.DeleteOccupant(ctx, "a")
	_, _ = st.PutLocation(ctx, Location{Name: "shed", Title: "Shed"}, true)
	_, _, _ = st.PutOccupant(ctx, Occupant{Name: "a", Location: "shed"})
	_, _ = st.DeleteOccupant(ctx, "a")
	abs, _ = st.Absents(ctx)
	same(t, "left from elsewhere: that is where it was", []any{len(abs), abs[0].Location}, []any{1, "shed"})
	same(t, "a place only remembered is taken away", st.DeleteLocation(ctx, "shed"), error(nil))
	if _, _, err := st.PutOccupant(ctx, Occupant{Name: "a"}); !errors.Is(err, ErrUnknownLocation) {
		t.Fatalf("back to a place that is gone: %v", err)
	}
	same(t, "forgotten", st.Forget(ctx, "a"), error(nil))
	same(t, "once", st.Forget(ctx, "a"), ErrNotFound)
	if _, _, err := st.PutOccupant(ctx, Occupant{Name: "a", Body: a.Body}); !errors.Is(err, ErrUnknownLocation) {
		t.Fatalf("never here, and no place named: %v", err)
	}

	var srv apiv0.ServerJSON
	_ = json.Unmarshal([]byte(`{"name":"io.github.example/phone","version":"1","description":"A phone",
		"remotes":[{"type":"streamable-http","url":"http://phone:8080/mcp","headers":[{"name":"Authorization","isSecret":true}]}]}`), &srv)
	ph := Thing{ID: "phone", Appearance: json.RawMessage(`[{"type":"text","text":"a phone"},{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBO"}}]`), State: Whole, Location: "tavern", Server: &srv,
		Headers: map[string]string{"Authorization": "Bearer t"}}
	th, tprev, err := st.PutThing(ctx, ph)
	if err != nil || tprev != nil || th.Made.IsZero() {
		t.Fatalf("a thing made: %+v %+v %v", th, tprev, err)
	}
	kept1, _, _ := st.PutThing(ctx, ph)
	same(t, "written where it lies: since then still", kept1.Since.Equal(th.Since), true)
	lay := th.Since
	ph.Location, ph.HeldBy, ph.Headers = "", "a", nil
	th, tprev, err = st.PutThing(ctx, ph)
	same(t, "held now, headers kept, prev where it lay", []any{th.HeldBy, th.Location, th.Headers["Authorization"], tprev.Location, err},
		[]any{"a", "", "Bearer t", "tavern", error(nil)})
	since := th.Since
	ph.GivenBy = "b"
	same2, _, _ := st.PutThing(ctx, ph)
	same(t, "held still: since then, and who gave it", []any{same2.Since.Equal(since), same2.GivenBy}, []any{true, "b"})
	ph.HeldBy, ph.GivenBy = "b", ""
	other, _, _ := st.PutThing(ctx, ph)
	same(t, "in other hands: since now, given by nobody", []any{other.Since.After(since), other.GivenBy}, []any{true, ""})
	ph.HeldBy = "a"
	_, _, _ = st.PutThing(ctx, ph)
	var kept []Part
	_ = json.Unmarshal(th.Appearance, &kept)
	same(t, "appearance kept as parts", []any{len(kept), kept[0].Text, kept[1].ImageURL.URL}, []any{2, "a phone", "data:image/png;base64,iVBO"})
	same(t, "server.json kept through the registry's types", th.Server.Remotes[0].Headers[0].Name, "Authorization")
	if _, _, err := st.PutThing(ctx, Thing{ID: "rock", Appearance: Words("a rock"), State: Whole, Location: "square"}); err != nil {
		t.Fatal(err)
	}
	ts, _ := st.Things(ctx, ThingFilter{Location: "square"})
	same(t, "by location", []any{len(ts), ts[0].ID, ts[0].Server == nil}, []any{1, "rock", true})
	ts, _ = st.Things(ctx, ThingFilter{HeldBy: "a"})
	same(t, "by holder, though a left the world", []any{len(ts), ts[0].ID}, []any{1, "phone"})
	ts, _ = st.Things(ctx, ThingFilter{})
	same(t, "every one", len(ts), 2)
	if _, _, err := st.PutThing(ctx, Thing{ID: "key", Appearance: Words("a key"), State: Whole, Location: "attic"}); !errors.Is(err, ErrUnknownLocation) {
		t.Fatalf("a thing in an unknown location: %v", err)
	}
	ph.Location, ph.HeldBy = "tavern", ""
	back, _, err := st.PutThing(ctx, ph)
	same(t, "back where it lay: since now", []any{back.Since.After(lay), back.Made.Equal(th.Made), err}, []any{true, true, error(nil)})
	removed, err := st.DeleteThing(ctx, "phone")
	same(t, "removed", []any{removed.ID, err}, []any{"phone", error(nil)})
	if _, err := st.Thing(ctx, "phone"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removed already: %v", err)
	}

	// UNIT-275: a location taken away, its sources with it, when nobody is in
	// it and nothing lies in it; a thing held is nowhere.
	if _, _, err := st.PutOccupant(ctx, Occupant{Name: "b", Location: "tavern", Body: "http://bodies:8080/bodies/b"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.PutThing(ctx, Thing{ID: "lamp", Appearance: Words("a lamp"), State: Whole, Location: "tavern"}); err != nil {
		t.Fatal(err)
	}
	var in InUse
	if err := st.DeleteLocation(ctx, "tavern"); !errors.As(err, &in) {
		t.Fatalf("in use: %v", err)
	}
	same(t, "who and what is in it", in, InUse{Occupants: []string{"b"}, Things: []string{"lamp"}})
	if _, _, err := st.PutThing(ctx, Thing{ID: "lamp", Appearance: Words("a lamp"), State: Whole, HeldBy: "b"}); err != nil {
		t.Fatal(err)
	}
	_, _ = st.DeleteOccupant(ctx, "b")
	same(t, "nobody in it, its last thing held: taken away", st.DeleteLocation(ctx, "tavern"), error(nil))
	if err := st.DeleteLocation(ctx, "tavern"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("taken away already: %v", err)
	}
	if _, _, err := st.PutOccupant(ctx, Occupant{Name: "b", Location: "tavern", Body: "http://bodies:8080/bodies/b"}); !errors.Is(err, ErrUnknownLocation) {
		t.Fatalf("nobody comes into it: %v", err)
	}
	_, _ = st.DeleteThing(ctx, "lamp")
	// Somebody coming in as it goes: one or the other, never both.
	for range 20 {
		if _, err := st.PutLocation(ctx, Location{Name: "brief", Title: "Brief"}, false); err != nil {
			t.Fatal(err)
		}
		came := make(chan error)
		go func() {
			_, _, err := st.PutOccupant(ctx, Occupant{Name: "c", Location: "brief", Body: "http://bodies:8080/bodies/c"})
			came <- err
		}()
		went := st.DeleteLocation(ctx, "brief")
		if err := <-came; (err == nil) == (went == nil) || (err != nil && !errors.Is(err, ErrUnknownLocation)) || (went != nil && !errors.As(went, &in)) {
			t.Fatalf("came in: %v, taken away: %v", err, went)
		}
		_, _ = st.DeleteOccupant(ctx, "c")
	}
	_ = st.DeleteLocation(ctx, "brief")
	made, _ = Seed(ctx, st, []Location{tavern()})
	same(t, "a seed that still names it makes it again", made, []string{"tavern"})

	// UNIT-155: a things table made before, with descriptions, keeps each as
	// one text part of the thing's appearance.
	if _, err := pool.Exec(ctx, `DROP TABLE things;
		CREATE TABLE things (id text PRIMARY KEY, description text NOT NULL, state text NOT NULL,
		  location text REFERENCES locations (name), held_by text, server jsonb,
		  headers jsonb NOT NULL DEFAULT '{}', made_at timestamptz NOT NULL DEFAULT now(),
		  CHECK ((location IS NULL) <> (held_by IS NULL)));
		INSERT INTO things (id, description, state, location) VALUES ('rock', 'a grey rock', 'whole', 'square')`); err != nil {
		t.Fatal(err)
	}
	if _, err := NewPGStore(ctx, pool); err != nil {
		t.Fatalf("migrating descriptions: %v", err)
	}
	if _, err := NewPGStore(ctx, pool); err != nil {
		t.Fatalf("migrating again is nothing: %v", err)
	}
	rock, err := st.Thing(ctx, "rock")
	kept = nil
	_ = json.Unmarshal(rock.Appearance, &kept)
	same(t, "a description kept as one text part", []any{len(kept), kept[0].Type, kept[0].Text, err}, []any{1, "text", "a grey rock", error(nil)})

	// UNIT-261: a location made before the zone has none; one written keeps it.
	if _, err := pool.Exec(ctx, `ALTER TABLE locations DROP COLUMN timezone`); err != nil {
		t.Fatal(err)
	}
	if _, err := NewPGStore(ctx, pool); err != nil {
		t.Fatalf("migrating a table with no zone: %v", err)
	}
	sq, err := st.Location(ctx, "square")
	same(t, "a location made before has no zone", []any{sq.Timezone, err}, []any{"", error(nil)})
	sq.Timezone = "Europe/Kyiv"
	if _, err := st.PutLocation(ctx, sq, false); err != nil {
		t.Fatal(err)
	}
	sq, _ = st.Location(ctx, "square")
	ls, _ = st.Locations(ctx)
	same(t, "the zone kept, in both reads", []any{sq.Timezone, ls[0].Timezone, ls[1].Timezone}, []any{"Europe/Kyiv", "Europe/Kyiv", ""})
	if _, err := Seed(ctx, st, []Location{{Name: "cellar", Title: "Cellar", Timezone: "Asia/Tokyo"}}); err != nil {
		t.Fatal(err)
	}
	cellar, _ := st.Location(ctx, "cellar")
	same(t, "seeded with its zone", cellar.Timezone, "Asia/Tokyo")

	// UNIT-284: a location made before exits has none; written, they are kept
	// in their order, one to a place not there too, and written whole.
	if _, err := pool.Exec(ctx, `ALTER TABLE locations DROP COLUMN exits`); err != nil {
		t.Fatal(err)
	}
	if _, err := NewPGStore(ctx, pool); err != nil {
		t.Fatalf("migrating a table with no exits: %v", err)
	}
	sq, err = st.Location(ctx, "square")
	same(t, "a location made before has no exits", []any{len(sq.Exits), err}, []any{0, error(nil)})
	sq.Exits = []Exit{{Name: "well", To: "underworld", Appearance: Words("a dry well")}, {Name: "door", To: "tavern", Appearance: Words("a door")}}
	if _, err := st.PutLocation(ctx, sq, false); err != nil {
		t.Fatal(err)
	}
	sq, _ = st.Location(ctx, "square")
	ls, _ = st.Locations(ctx)
	well, _ := sq.exit("well")
	same(t, "exits kept, in both reads", []any{len(sq.Exits), sq.Exits[0].Name, sq.Exits[1].To, len(ls[1].Exits), len(ls[2].Exits)}, []any{2, "well", "tavern", 2, 0})
	same(t, "with what they look like", len(Observed("eye", "x:", well.Appearance)), 1)
	sq.Exits = nil
	if _, err := st.PutLocation(ctx, sq, false); err != nil {
		t.Fatal(err)
	}
	sq, _ = st.Location(ctx, "square")
	same(t, "and cleared", len(sq.Exits), 0)
}

// A body's stream read with space's group on a real Redis
// (SPACE_TEST_REDIS_ADDR; check.sh starts one in docker).
func TestStreams(t *testing.T) {
	addr := os.Getenv("SPACE_TEST_REDIS_ADDR")
	if addr == "" {
		fmt.Println("SPACE_TEST_REDIS_ADDR not set, SKIPPED: bash check.sh starts a Redis and runs it")
		t.Skip("SPACE_TEST_REDIS_ADDR not set, SKIPPED: bash check.sh starts a Redis and runs it")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	defer func() { _ = rdb.Close() }()
	rdb.Del(ctx, Stream("t1"), Stream("t2"))
	add := func(body, typ string) {
		rdb.XAdd(ctx, &redis.XAddArgs{Stream: Stream(body), Values: map[string]any{"ce_type": typ, "data": `{"organ":"ear"}`}})
	}
	add("t1", "body.made") // before space follows: not read

	s := &Streams{Client: rdb, Group: "space-test", Consumer: "space", Log: quiet()}
	var mu sync.Mutex
	var seen []string
	go s.Run(ctx, func(_ context.Context, body, typ string, data []byte) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, body+" "+typ+" "+string(data))
	})
	if err := s.Follow(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	add("t1", "body.sense-attached")
	add("t2", "body.made") // not followed
	wait := func(n int) []string {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			got := append([]string(nil), seen...)
			mu.Unlock()
			if len(got) >= n {
				return got
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %d entries: %v", n, seen)
		return nil
	}
	same(t, "read from when it was followed, its body named", wait(1), []string{`t1 body.sense-attached {"organ":"ear"}`})

	if err := s.Follow(ctx, "t2"); err != nil {
		t.Fatal(err)
	}
	add("t2", "body.let-go")
	same(t, "a stream followed later is read too", wait(2)[1], `t2 body.let-go {"organ":"ear"}`)
	s.Unfollow("t2")
	// A read begun before that still takes t2; once t1's next entry is in, every read is a later one.
	add("t1", "body.sense-detached")
	wait(3)
	add("t2", "body.made")
	add("t1", "body.let-go")
	got := wait(4)
	same(t, "unfollowed: not read", got[3], `t1 body.let-go {"organ":"ear"}`)
	// An entry is acknowledged once it was handled, which is when it is seen here.
	var left int64
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		pending, err := rdb.XPending(ctx, Stream("t1"), "space-test").Result()
		if err != nil {
			t.Fatal(err)
		}
		if left = pending.Count; left == 0 {
			break
		}
	}
	same(t, "each acknowledged", left, int64(0))

	// space restarted: the group is there from the run before, moved to the end.
	add("t1", "body.made")
	s2 := &Streams{Client: rdb, Group: "space-test", Consumer: "space", Log: quiet()}
	cancel()
	if err := s2.Follow(context.Background(), "t1"); err != nil {
		t.Fatal(err)
	}
	res, err := rdb.XReadGroup(context.Background(), &redis.XReadGroupArgs{Group: "space-test", Consumer: "space",
		Streams: []string{Stream("t1"), ">"}, Count: 10, Block: -1}).Result()
	if !errors.Is(err, redis.Nil) && (err != nil || len(res[0].Messages) != 0) {
		t.Fatalf("a restart follows from now, what was missed the reload covers: %v %v", res, err)
	}
}
