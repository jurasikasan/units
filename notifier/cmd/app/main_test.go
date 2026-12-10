package main

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/jurasikasan/units/notifier/internal/ops"
	sharedOps "github.com/jurasikasan/units/shared/ops"

	"github.com/go-redis/redis/v8"
)

type fakeSender struct {
	sent []string
	err  error
}

func (f *fakeSender) Send(_ context.Context, text string) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, text)
	return nil
}

func unreachableRedis() *redis.Client {
	return redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: time.Second})
}

func TestRunSendsExactlyOneStartupMessageBeforeReadingTheStream(t *testing.T) {
	sent := &fakeSender{}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	run(ctx, unreachableRedis(), sent, ops.NewLimiter(time.Minute), time.Minute,
		sharedOps.SeverityError, "agent", "v1.2.3")

	if len(sent.sent) != 1 {
		t.Fatalf("start sent %d message(s), want exactly one: %q", len(sent.sent), sent.sent)
	}
	msg := sent.sent[0]
	if !strings.Contains(msg, "agent") {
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

	run(ctx, unreachableRedis(), sent, ops.NewLimiter(time.Minute), time.Minute,
		sharedOps.SeverityError, "agent", "v1.2.3")

	if len(sent.sent) != 0 {
		t.Fatalf("the refused message must not be retried or queued, got %q", sent.sent)
	}
	out := logBuf.String()
	if !strings.Contains(out, "telegram down") {
		t.Errorf("startup send error was not logged; log output: %q", out)
	}

	if !strings.Contains(out, "waiting for stream") {
		t.Errorf("the service stopped before reaching the stream loop; log output: %q", out)
	}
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
	l := ops.NewLimiter(time.Hour)
	down := sharedOps.Event{Service: "router", Stage: "health", Severity: sharedOps.SeverityWarn, Reason: "slow"}
	back := sharedOps.Event{Service: "router", Stage: "health", Severity: sharedOps.SeverityResolved, Reason: "fast again"}

	// with min severity warn: down, folded repeat, back, down again at once
	for _, e := range []sharedOps.Event{down, down, back, down} {
		deliver(context.Background(), out, l, time.Hour, sharedOps.SeverityWarn, "home", e)
	}
	if len(out.sent) != 3 {
		t.Fatalf("want down, back, down; got %q", out.sent)
	}
	if !strings.Contains(out.sent[1], "✅ router / health") || !strings.Contains(out.sent[1], "1 more") {
		t.Errorf("the recovery does not say what is back and what was folded: %q", out.sent[1])
	}

	// with min severity error the warn is not sent, the recovery still is
	out.sent = nil
	deliver(context.Background(), out, ops.NewLimiter(time.Hour), time.Hour, sharedOps.SeverityError, "home", down)
	deliver(context.Background(), out, ops.NewLimiter(time.Hour), time.Hour, sharedOps.SeverityError, "home", back)
	if len(out.sent) != 1 || !strings.Contains(out.sent[0], "fast again") {
		t.Fatalf("want only the recovery; got %q", out.sent)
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
