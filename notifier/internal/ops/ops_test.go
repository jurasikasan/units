package ops

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sharedOps "github.com/jurasikasan/units/shared/ops"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newFolds(t *testing.T, cooldown time.Duration) (*Folds, *time.Time) {
	t.Helper()
	m := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: m.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	f := NewFolds(rdb, cooldown, "notifier:fold:")
	f.now = func() time.Time { return now }
	return f, &now
}

func ev(reason string) sharedOps.Event {
	return sharedOps.Event{Service: "router", Stage: "health", Reason: reason}
}

func allow(t *testing.T, f *Folds, e sharedOps.Event) (bool, int) {
	t.Helper()
	send, sup, err := f.Allow(context.Background(), e)
	require.NoError(t, err)
	return send, sup
}

func TestFolds(t *testing.T) {
	f, now := newFolds(t, 15*time.Minute)
	base := *now

	send, sup := allow(t, f, ev("k"))
	assert.True(t, send, "first occurrence always goes out")
	assert.Zero(t, sup)

	for i := 0; i < 5; i++ {
		*now = now.Add(time.Minute)
		send, _ = allow(t, f, ev("k"))
		assert.False(t, send, "occurrence inside the cooldown is swallowed")
	}

	send, _ = allow(t, f, ev("other"))
	assert.True(t, send)

	*now = base.Add(16 * time.Minute)
	send, sup = allow(t, f, ev("k"))
	assert.True(t, send, "cooldown expired, silence breaks")
	assert.Equal(t, 5, sup, "and carries how many were swallowed")

	*now = now.Add(20 * time.Minute)
	send, sup = allow(t, f, ev("k"))
	assert.True(t, send)
	assert.Zero(t, sup)
}

func TestFoldsZeroCooldownDisablesSuppression(t *testing.T) {
	f, _ := newFolds(t, 0)
	for i := 0; i < 3; i++ {
		send, sup := allow(t, f, ev("k"))
		assert.True(t, send)
		assert.Zero(t, sup)
	}
}

func TestFoldsForgetEntriesPastTheHorizon(t *testing.T) {
	f, now := newFolds(t, time.Minute)
	allow(t, f, ev("k"))
	*now = now.Add(30 * time.Second)
	allow(t, f, ev("k"))

	*now = now.Add(time.Hour)
	send, sup := allow(t, f, ev("k"))
	assert.True(t, send)
	assert.Zero(t, sup, "a fold older than ten cooldowns is gone, its count with it")
}

func TestFoldsAreSharedByTwoCopies(t *testing.T) {
	a, now := newFolds(t, time.Hour)
	b := NewFolds(a.rdb, time.Hour, "notifier:fold:")
	b.now = func() time.Time { return *now }

	send, _ := allow(t, a, ev("down"))
	assert.True(t, send, "copy a sends the failure")
	send, _ = allow(t, b, ev("down"))
	assert.False(t, send, "copy b folds the repeat into a's fold")
	send, _ = allow(t, a, ev("down"))
	assert.False(t, send)

	n, err := b.Resolve(context.Background(), "router", "health")
	require.NoError(t, err)
	assert.Equal(t, 2, n, "copy b's recovery counts what both folded")

	send, sup := allow(t, a, ev("down"))
	assert.True(t, send, "after the recovery in b, a sends the next failure at once")
	assert.Zero(t, sup)
}

func TestFoldsRacingCopiesSendOnce(t *testing.T) {
	a, _ := newFolds(t, time.Hour)
	var wg sync.WaitGroup
	var sent atomic.Int32
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := NewFolds(a.rdb, time.Hour, "notifier:fold:")
			if send, _, err := c.Allow(context.Background(), ev("down")); err == nil && send {
				sent.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.EqualValues(t, 1, sent.Load(), "one failure read by many copies at once goes out once")
}

func TestFoldsSendWhenRedisIsGone(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 100 * time.Millisecond})
	send, _, err := NewFolds(rdb, time.Hour, "x:").Allow(context.Background(), ev("down"))
	assert.Error(t, err)
	assert.True(t, send, "without Redis the alert still goes out")
}

func TestFormat(t *testing.T) {
	name := "agent@home"
	e := sharedOps.Event{
		Service: "classifier", Stage: "classify", Severity: sharedOps.SeverityError,
		Entity: "document", EntityID: "7f3a", Reason: "model returned prose instead of JSON",
	}

	got := Format(name, e, 0, 15*time.Minute)
	assert.True(t, strings.HasPrefix(got, name), "every message starts with the notifier name: %q", got)
	assert.Contains(t, got, "classifier / classify")
	assert.Contains(t, got, "document 7f3a")
	assert.Contains(t, got, "model returned prose instead of JSON")
	assert.NotContains(t, got, "more in the last", "no count when nothing was suppressed")

	got = Format(name, e, 6, 15*time.Minute)
	assert.True(t, strings.HasPrefix(got, name), "the name stays first once a count is appended: %q", got)
	assert.Contains(t, got, "(+6 more in the last 15m)")

	warn := e
	warn.Severity = sharedOps.SeverityWarn
	assert.Contains(t, Format(name, e, 0, time.Minute), "🔴")
	assert.Contains(t, Format(name, warn, 0, time.Minute), "🟡", "severity must be visible at a glance")
}

func TestFormatWithoutEntity(t *testing.T) {
	e := sharedOps.Event{Service: "notifier", Stage: "boot", Severity: sharedOps.SeverityError, Reason: "no chat id"}
	got := Format("worker@office", e, 0, time.Minute)
	assert.True(t, strings.HasPrefix(got, "worker@office"), "every message starts with the notifier name: %q", got)
	assert.Contains(t, got, "notifier / boot")
	assert.Contains(t, got, "no chat id")
}

func TestResolveEndsTheFoldOfThatServiceAndStageOnly(t *testing.T) {
	f, _ := newFolds(t, 15*time.Minute)

	down := sharedOps.Event{Service: "router", Stage: "health", Reason: "answers 503"}
	other := sharedOps.Event{Service: "router", Stage: "health", Reason: "refused"}
	elsewhere := sharedOps.Event{Service: "router", Stage: "chat", Reason: "answers 503"}
	for _, e := range []sharedOps.Event{down, other, elsewhere} {
		send, _ := allow(t, f, e)
		require.True(t, send)
	}
	allow(t, f, down)
	allow(t, f, down)
	allow(t, f, other)

	n, err := f.Resolve(context.Background(), "router", "health")
	require.NoError(t, err)
	assert.Equal(t, 3, n, "every reason of router/health folded so far")

	send, sup := allow(t, f, down)
	assert.True(t, send, "after the recovery the next failure goes out at once")
	assert.Zero(t, sup)
	send, _ = allow(t, f, elsewhere)
	assert.False(t, send, "another stage's fold is untouched")
}

func TestFormatResolved(t *testing.T) {
	e := sharedOps.Event{Service: "router", Stage: "health", Severity: sharedOps.SeverityResolved, Reason: "answers again"}
	assert.Equal(t, "home ✅ router / health\nanswers again", Format("home", e, 0, 15*time.Minute))
	assert.Contains(t, Format("home", e, 4, 15*time.Minute), "(4 more of the failure were folded and not sent)")
}
