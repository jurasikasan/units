package body

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// UNIT-220: a let-go body's stream stays readable for the host's retention,
// then expires; a body made again under that name before then keeps it;
// with no retention it stays for ever.
func TestALetGoBodysStreamExpires(t *testing.T) {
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
