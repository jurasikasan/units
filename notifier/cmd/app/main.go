package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jurasikasan/units/notifier/internal/mail"
	"github.com/jurasikasan/units/notifier/internal/ops"
	"github.com/jurasikasan/units/notifier/internal/telegram"
	sharedOps "github.com/jurasikasan/units/shared/ops"

	sharedRedis "github.com/jurasikasan/units/shared/redis"

	"github.com/go-redis/redis/v8"
)

var version = "dev"

const (
	redisGroup = "notifier_group"

	consumerName = "notifier_1"
)

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	name := os.Getenv("NOTIFIER_NAME")
	if name == "" {
		log.Fatal("NOTIFIER_NAME is required (for example agent@home)")
	}

	out, err := channelsFromEnv()
	if err != nil {
		log.Fatal(err)
	}

	cooldown, err := time.ParseDuration(getEnv("NOTIFIER_COOLDOWN", "15m"))
	if err != nil {
		log.Fatalf("NOTIFIER_COOLDOWN: %v", err)
	}
	minSeverity := sharedOps.Severity(getEnv("NOTIFIER_MIN_SEVERITY", string(sharedOps.SeverityError)))

	rdb := sharedRedis.GetRedisClient(ctx)
	limiter := ops.NewLimiter(cooldown)

	log.Printf("notifier: name=%s channels=%s stream=%s cooldown=%s min_severity=%s",
		name, out.names(), sharedOps.Stream, cooldown, minSeverity)
	run(ctx, rdb, out, limiter, cooldown, minSeverity, name, version)
}

// channelsFromEnv builds the channels that are configured: Telegram, mail, or
// both. Each is optional, at least one is required, and a half-configured one
// is an error rather than silently off.
func channelsFromEnv() (fanout, error) {
	var out fanout

	token, chatID := os.Getenv("TELEGRAM_TOKEN"), os.Getenv("TELEGRAM_CHAT_ID")
	switch {
	case token != "" && chatID != "":
		out = append(out, channel{"telegram", telegram.New(token, chatID, os.Getenv("TELEGRAM_API_BASE"))})
	case token != "" || chatID != "":
		return nil, fmt.Errorf("TELEGRAM_TOKEN and TELEGRAM_CHAT_ID go together")
	}

	host, from, to := os.Getenv("SMTP_HOST"), os.Getenv("SMTP_FROM"), os.Getenv("SMTP_TO")
	switch {
	case host != "" && from != "" && to != "":
		var rcpts []string
		for _, r := range strings.Split(to, ",") {
			if r = strings.TrimSpace(r); r != "" {
				rcpts = append(rcpts, r)
			}
		}
		out = append(out, channel{"mail", mail.New(mail.Config{
			Host:     host,
			Port:     getEnv("SMTP_PORT", "587"),
			User:     os.Getenv("SMTP_USER"),
			Password: os.Getenv("SMTP_PASSWORD"),
			From:     from,
			To:       rcpts,
		})})
	case host != "" || from != "" || to != "":
		return nil, fmt.Errorf("SMTP_HOST, SMTP_FROM and SMTP_TO go together")
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("no channel: set TELEGRAM_TOKEN and TELEGRAM_CHAT_ID, or SMTP_HOST, SMTP_FROM and SMTP_TO, or both")
	}
	return out, nil
}

type sender interface {
	Send(ctx context.Context, text string) error
}

type channel struct {
	name string
	sender
}

// fanout sends every message to every channel. One refusing does not keep
// the message from the others; each failure is named by its channel.
type fanout []channel

func (f fanout) Send(ctx context.Context, text string) error {
	var errs []error
	for _, c := range f {
		if err := c.Send(ctx, text); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.name, err))
		}
	}
	return errors.Join(errs...)
}

func (f fanout) names() string {
	var n []string
	for _, c := range f {
		n = append(n, c.name)
	}
	return strings.Join(n, ",")
}

func run(ctx context.Context, rdb *redis.Client, tg sender, limiter *ops.Limiter, cooldown time.Duration, minSeverity sharedOps.Severity, name, version string) {

	if err := tg.Send(ctx, fmt.Sprintf("%s 🟢 started (%s)", name, version)); err != nil {
		log.Printf("startup message: %v", err)
	}

	for {
		_, err := rdb.XGroupCreateMkStream(ctx, sharedOps.Stream, redisGroup, "0").Result()
		if err == nil || err.Error() == "BUSYGROUP Consumer Group name already exists" {
			break
		}
		if ctx.Err() != nil {
			return
		}
		log.Printf("waiting for stream %s (retrying in 2s): %v", sharedOps.Stream, err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}

	for {
		select {
		case <-ctx.Done():
			log.Println("notifier: context cancelled, stopping")
			return
		default:
		}

		streams, err := rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group:    redisGroup,
			Consumer: consumerName,
			Streams:  []string{sharedOps.Stream, ">"},
			Count:    10,
			Block:    0,
		}).Result()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("read %s: %v", sharedOps.Stream, err)
			time.Sleep(time.Second)
			continue
		}

		for _, s := range streams {
			for _, msg := range s.Messages {
				handle(ctx, rdb, tg, limiter, cooldown, minSeverity, name, msg)
			}
		}
	}
}

func handle(ctx context.Context, rdb *redis.Client, tg sender, limiter *ops.Limiter,
	cooldown time.Duration, minSeverity sharedOps.Severity, name string, msg redis.XMessage) {
	defer func() {
		if err := rdb.XAck(ctx, sharedOps.Stream, redisGroup, msg.ID).Err(); err != nil {
			log.Printf("ack %s: %v", msg.ID, err)
		}
	}()

	defer func() {
		if r := recover(); r != nil {
			log.Printf("recovered handling %s: %v", msg.ID, r)
		}
	}()

	e, err := sharedOps.FromValues(msg.Values)
	if err != nil {
		log.Printf("dropping %s: %v", msg.ID, err)
		return
	}
	deliver(ctx, tg, limiter, cooldown, minSeverity, name, e)
}

// deliver decides what one event becomes. A recovery always goes out, whatever
// the minimum severity, and ends the fold of its service and stage; a failure
// goes out when severe enough and not folded into an earlier one.
func deliver(ctx context.Context, tg sender, limiter *ops.Limiter,
	cooldown time.Duration, minSeverity sharedOps.Severity, name string, e sharedOps.Event) {
	var text string
	switch {
	case e.Severity == sharedOps.SeverityResolved:
		text = ops.Format(name, e, limiter.Resolve(e.Service, e.Stage), cooldown)
	case minSeverity == sharedOps.SeverityError && e.Severity != sharedOps.SeverityError:
		return
	default:
		send, suppressed := limiter.Allow(e.DedupeKey())
		if !send {
			return
		}
		text = ops.Format(name, e, suppressed, cooldown)
	}
	if err := tg.Send(ctx, text); err != nil {
		log.Printf("send %s/%s: %v", e.Service, e.Stage, err)
	}
}
