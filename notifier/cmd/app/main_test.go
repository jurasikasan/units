package main

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jurasikasan/units/notifier/internal/ops"
	sharedOps "github.com/jurasikasan/units/shared/ops"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeSender struct {
	mu   sync.Mutex
	sent []string
	err  error
}

func (f *fakeSender) Send(_ context.Context, text string) error {
	if f.err != nil {
		return f.err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, text)
	return nil
}

func (f *fakeSender) got() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}

func (f *fakeSender) count(sub string) int {
	n := 0
	for _, s := range f.got() {
		if strings.Contains(s, sub) {
			n++
		}
	}
	return n
}

func unreachableRedis() *redis.Client {
	return redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: time.Second})
}

func newRedis(t *testing.T) *redis.Client {
	t.Helper()
	m := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: m.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// newCopy is one notifier copy, as main would build it.
func newCopy(rdb *redis.Client, consumer string, out sender) *notifier {
	return &notifier{
		rdb:         rdb,
		out:         out,
		folds:       ops.NewFolds(rdb, time.Hour, foldPrefix),
		cooldown:    time.Hour,
		minSeverity: sharedOps.SeverityError,
		name:        "home",
		version:     "v1.2.3",
		consumer:    consumer,
		claimIdle:   200 * time.Millisecond,
		startWindow: time.Minute,
	}
}

// start runs a copy until the test ends or stop is called.
func start(t *testing.T, n *notifier) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); n.run(ctx) }()
	stop = func() { cancel(); <-done }
	t.Cleanup(stop)
	return sync.OnceFunc(stop)
}

func publish(t *testing.T, rdb *redis.Client, values map[string]any) string {
	t.Helper()
	id, err := rdb.XAdd(context.Background(), &redis.XAddArgs{Stream: sharedOps.Stream, Values: values}).Result()
	require.NoError(t, err)
	return id
}

func failure(service string) map[string]any {
	return map[string]any{"service": service, "stage": "health", "severity": "error", "reason": "answers 503"}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRunSendsExactlyOneStartupMessageBeforeReadingTheStream(t *testing.T) {
	sent := &fakeSender{}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	newCopy(unreachableRedis(), "a", sent).run(ctx)

	got := sent.got()
	if len(got) != 1 {
		t.Fatalf("start sent %d message(s), want exactly one: %q", len(got), got)
	}
	msg := got[0]
	if !strings.Contains(msg, "home") {
		t.Errorf("startup message %q does not name the instance", msg)
	}
	if !strings.Contains(msg, "v1.2.3") {
		t.Errorf("startup message %q does not carry the version", msg)
	}
}

func TestRunStartupSendErrorIsLoggedAndDoesNotStopTheService(t *testing.T) {
	var logBuf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(old)

	sent := &fakeSender{err: errors.New("telegram down")}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	newCopy(unreachableRedis(), "a", sent).run(ctx)

	if len(sent.got()) != 0 {
		t.Fatalf("the refused message must not be retried or queued, got %q", sent.got())
	}
	out := logBuf.String()
	if !strings.Contains(out, "telegram down") {
		t.Errorf("startup send error was not logged; log output: %q", out)
	}

	if !strings.Contains(out, "waiting for stream") {
		t.Errorf("the service stopped before reaching the stream loop; log output: %q", out)
	}
}

func TestOneStartMessagePerVersionWhateverTheCopies(t *testing.T) {
	rdb := newRedis(t)
	out := &fakeSender{}
	ctx := context.Background()

	newCopy(rdb, "a", out).announce(ctx)
	newCopy(rdb, "b", out).announce(ctx)
	if got := out.count("🟢 started (v1.2.3)"); got != 1 {
		t.Fatalf("two copies of one version told %d start(s): %q", got, out.got())
	}

	next := newCopy(rdb, "a", out)
	next.version = "v1.2.4"
	next.announce(ctx)
	if got := out.count("🟢 started (v1.2.4)"); got != 1 {
		t.Fatalf("a new version is told: %q", out.got())
	}

	alone := newCopy(rdb, "c", out)
	alone.startWindow = 0
	alone.announce(ctx)
	if got := out.count("🟢 started (v1.2.3)"); got != 2 {
		t.Fatalf("with no start window every copy tells its own: %q", out.got())
	}
}

func TestTwoCopiesSendEachEventOnce(t *testing.T) {
	rdb := newRedis(t)
	out := &fakeSender{}
	start(t, newCopy(rdb, "a", out))
	start(t, newCopy(rdb, "b", out))

	services := []string{"router", "ingest", "mail", "speech", "space", "threads"}
	for _, s := range services {
		publish(t, rdb, failure(s))
	}
	waitFor(t, "every failure", func() bool { return len(out.got()) >= 1+len(services) })
	time.Sleep(500 * time.Millisecond) // past a claim round: nothing goes out twice

	if got := out.count("🟢 started"); got != 1 {
		t.Errorf("two copies told %d starts: %q", got, out.got())
	}
	for _, s := range services {
		if got := out.count("🔴 " + s + " / health"); got != 1 {
			t.Errorf("%s sent %d times: %q", s, got, out.got())
		}
	}
	pending, err := rdb.XPending(context.Background(), sharedOps.Stream, redisGroup).Result()
	require.NoError(t, err)
	assert.Zero(t, pending.Count, "every message acknowledged")
}

func TestAStoppedCopysUnsentEventsAreSentByTheOtherAfterClaimIdle(t *testing.T) {
	rdb := newRedis(t)
	ctx := context.Background()
	require.NoError(t, rdb.XGroupCreateMkStream(ctx, sharedOps.Stream, redisGroup, "0").Err())
	for _, s := range []string{"router", "ingest", "mail"} {
		publish(t, rdb, failure(s))
	}

	// a copy reads them and stops before sending: they stay pending with it
	read, err := rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group: redisGroup, Consumer: "stopped", Streams: []string{sharedOps.Stream, ">"}, Count: 10,
	}).Result()
	require.NoError(t, err)
	require.Len(t, read[0].Messages, 3)
	readAt := time.Now()

	out := &fakeSender{}
	b := newCopy(rdb, "b", out)
	start(t, b)
	waitFor(t, "the stopped copy's events", func() bool { return out.count("🔴") == 3 })
	assert.GreaterOrEqual(t, time.Since(readAt), b.claimIdle, "taken over only once idle for CLAIM_IDLE")

	pending, err := rdb.XPending(ctx, sharedOps.Stream, redisGroup).Result()
	require.NoError(t, err)
	assert.Zero(t, pending.Count, "the claimed messages are acknowledged after sending")
}

func TestAFailureAndItsRecoveryFoldAcrossCopies(t *testing.T) {
	rdb := newRedis(t)
	out := &fakeSender{}
	a, b := newCopy(rdb, "a", out), newCopy(rdb, "b", out)
	ctx := context.Background()
	down := sharedOps.Event{Service: "router", Stage: "health", Severity: sharedOps.SeverityError, Reason: "answers 503"}
	back := sharedOps.Event{Service: "router", Stage: "health", Severity: sharedOps.SeverityResolved, Reason: "answers again"}

	a.deliver(ctx, down) // sent by a
	b.deliver(ctx, down) // folded, in b
	a.deliver(ctx, down) // folded, in a
	b.deliver(ctx, back) // the recovery, read by b, counts both
	a.deliver(ctx, down) // the fold is over: sent at once

	got := out.got()
	require.Len(t, got, 3, "want down, back, down; got %q", got)
	assert.Contains(t, got[1], "✅ router / health")
	assert.Contains(t, got[1], "2 more of the failure were folded", "b's recovery counts what a and b folded")
	assert.Contains(t, got[2], "🔴 router / health")
}

func TestParseAutoClaimReadsBothReplyShapes(t *testing.T) {
	// Redis 6.2: a deleted entry comes as nil; Redis 7: a third element names it
	reply62 := []interface{}{"0-0", []interface{}{
		[]interface{}{"1-0", []interface{}{"service", "router"}},
		[]interface{}{"2-0", nil},
	}}
	next, msgs, gone, err := parseAutoClaim(reply62)
	require.NoError(t, err)
	assert.Equal(t, "0-0", next)
	require.Len(t, msgs, 1)
	assert.Equal(t, "router", msgs[0].Values["service"])
	assert.Equal(t, []string{"2-0"}, gone)

	reply7 := []interface{}{"3-0", []interface{}{}, []interface{}{"2-0"}}
	next, msgs, gone, err = parseAutoClaim(reply7)
	require.NoError(t, err)
	assert.Equal(t, "3-0", next)
	assert.Empty(t, msgs)
	assert.Empty(t, gone)
}

func TestFanoutSendsToEveryChannelEvenWhenOneRefuses(t *testing.T) {
	tg := &fakeSender{err: errors.New("telegram down")}
	mail := &fakeSender{}
	out := fanout{{"telegram", tg}, {"mail", mail}}

	err := out.Send(context.Background(), "home 🔴 router / health\nanswers 503")
	if err == nil || !strings.Contains(err.Error(), "telegram: telegram down") {
		t.Fatalf("the refusal is not named by its channel: %v", err)
	}
	if len(mail.sent) != 1 {
		t.Fatalf("mail did not get the message when telegram refused: %q", mail.sent)
	}
}

func TestDeliverSendsARecoveryWhateverTheMinSeverityAndEndsTheFold(t *testing.T) {
	out := &fakeSender{}
	n := newCopy(newRedis(t), "a", out)
	n.minSeverity = sharedOps.SeverityWarn
	down := sharedOps.Event{Service: "router", Stage: "health", Severity: sharedOps.SeverityWarn, Reason: "slow"}
	back := sharedOps.Event{Service: "router", Stage: "health", Severity: sharedOps.SeverityResolved, Reason: "fast again"}

	// with min severity warn: down, folded repeat, back, down again at once
	for _, e := range []sharedOps.Event{down, down, back, down} {
		n.deliver(context.Background(), e)
	}
	got := out.got()
	if len(got) != 3 {
		t.Fatalf("want down, back, down; got %q", got)
	}
	if !strings.Contains(got[1], "✅ router / health") || !strings.Contains(got[1], "1 more") {
		t.Errorf("the recovery does not say what is back and what was folded: %q", got[1])
	}

	// with min severity error the warn is not sent, the recovery still is
	out = &fakeSender{}
	n = newCopy(newRedis(t), "a", out)
	n.deliver(context.Background(), down)
	n.deliver(context.Background(), back)
	if got := out.got(); len(got) != 1 || !strings.Contains(got[0], "fast again") {
		t.Fatalf("want only the recovery; got %q", got)
	}
}

func TestChannelsFromEnv(t *testing.T) {
	for _, k := range []string{"TELEGRAM_TOKEN", "TELEGRAM_CHAT_ID", "SMTP_HOST", "SMTP_FROM", "SMTP_TO"} {
		t.Setenv(k, "")
	}
	if _, err := channelsFromEnv(); err == nil {
		t.Error("no channel at all must be an error")
	}

	t.Setenv("SMTP_HOST", "mail.example.org")
	if _, err := channelsFromEnv(); err == nil {
		t.Error("a half-configured mail channel must be an error, not silently off")
	}

	t.Setenv("SMTP_FROM", "n@example.org")
	t.Setenv("SMTP_TO", "a@example.org, b@example.org")
	out, err := channelsFromEnv()
	if err != nil || out.names() != "mail" {
		t.Fatalf("mail alone: %v %q", err, out.names())
	}

	t.Setenv("TELEGRAM_TOKEN", "t")
	t.Setenv("TELEGRAM_CHAT_ID", "1")
	out, err = channelsFromEnv()
	if err != nil || out.names() != "telegram,mail" {
		t.Fatalf("both: %v %q", err, out.names())
	}
}
