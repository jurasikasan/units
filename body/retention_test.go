package body

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// UNIT-220: a let-go body's stream stays readable for the host's retention,
// then expires; a body made again under that name before then keeps it;
// with no retention it stays for ever.
func TestALetGoBodysStreamExpires(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	ctx := context.Background()
	for _, c := range []struct {
		name      string
		retention time.Duration
	}{{"day", time.Hour}, {"brief", 300 * time.Millisecond}, {"forever", 0}} {
		r := startHost(t, rdb, "bodies_"+c.name, HostConfig{StreamRetention: c.retention})
		r.srv = httptest.NewServer(r.host.Handler())
		stream := StreamFor(c.name)
		put := func() {
			if code, raw := do(t, http.MethodPut, r.srv.URL+"/bodies/"+c.name, Spec{}); code != http.StatusCreated {
				t.Fatalf("%s: PUT %d %s", c.name, code, raw)
			}
		}
		let := func() {
			if code, raw := do(t, http.MethodDelete, r.srv.URL+"/bodies/"+c.name, nil); code != http.StatusNoContent {
				t.Fatalf("%s: DELETE %d %s", c.name, code, raw)
			}
		}
		put()
		let()
		ttl := rdb.PTTL(ctx, stream).Val()
		if l := lifeOf(t, rdb, stream); len(l) != 2 || l[1] != bodyLetGo {
			t.Fatalf("%s: still readable after let-go: %v", c.name, l)
		}
		switch c.name {
		case "day":
			if ttl <= 59*time.Minute || ttl > time.Hour {
				t.Fatalf("day: ttl %s", ttl)
			}
			put() // made again before it expired: its stream is kept, all of it
			if ttl := rdb.PTTL(ctx, stream).Val(); ttl != -1 {
				t.Fatalf("day: made again, ttl %s", ttl)
			}
			if l := lifeOf(t, rdb, stream); len(l) != 3 {
				t.Fatalf("day: made again: %v", l)
			}
		case "brief":
			eventually(t, "brief: gone", func() bool { return rdb.Exists(ctx, stream).Val() == 0 })
		case "forever":
			if ttl != -1 {
				t.Fatalf("forever: ttl %s", ttl)
			}
		}
		r.stop()
	}
}

// UNIT-222: every write to a body's stream — its life, an organ's event, a
// percept republished — trims it to about the host's cap (MAXLEN ~: whole
// nodes of Redis's, so a little above it); with no cap it keeps all.
func TestABodysStreamIsCapped(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	ctx := context.Background()
	const writes = 300
	for _, c := range []struct {
		name   string
		maxLen int64
	}{{"capped", 10}, {"uncapped", 0}} {
		r := startHost(t, rdb, "bodies_"+c.name, HostConfig{StreamMaxLen: c.maxLen})
		r.srv = httptest.NewServer(r.host.Handler())
		if code, raw := do(t, http.MethodPut, r.srv.URL+"/bodies/"+c.name, Spec{}); code != http.StatusCreated {
			t.Fatalf("%s: PUT %d %s", c.name, code, raw)
		}
		r.host.mu.Lock()
		b := r.host.bodies[c.name].body
		r.host.mu.Unlock()
		hearing := &sense{channel: "hearing"}
		for i := 0; i < writes; i++ {
			b.record(ctx, organOpened, map[string]any{"organ": "ear"})
			if err := b.republish(ctx, hearing, map[string]any{"ce_id": fmt.Sprint(i), "ce_type": "levelrecog.recognition-complete", "data": "{}"}); err != nil {
				t.Fatal(err)
			}
		}
		n := rdb.XLen(ctx, StreamFor(c.name)).Val()
		switch {
		case c.maxLen > 0 && (n < c.maxLen || n > c.maxLen+200):
			t.Fatalf("%s: %d entries after %d writes, cap %d", c.name, n, 2*writes+1, c.maxLen)
		case c.maxLen == 0 && n != 2*writes+1:
			t.Fatalf("%s: %d entries after %d writes", c.name, n, 2*writes+1)
		}
		r.stop()
	}
}
