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

	// Shared by every copy reading one stream: the folds, and who has
	// announced a version.
	foldPrefix    = "notifier:fold:"
	startedPrefix = "notifier:started:"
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

	cooldown := durationEnv("NOTIFIER_COOLDOWN", "15m")
	claimIdle := durationEnv("NOTIFIER_CLAIM_IDLE", "1m")
	startWindow := durationEnv("NOTIFIER_START_WINDOW", "1m")
	minSeverity := sharedOps.Severity(getEnv("NOTIFIER_MIN_SEVERITY", string(sharedOps.SeverityError)))
	consumer := os.Getenv("NOTIFIER_CONSUMER")
	if consumer == "" {
		if consumer, err = os.Hostname(); err != nil || consumer == "" {
			log.Fatalf("NOTIFIER_CONSUMER is empty and the host name unknown: %v", err)
		}
	}

	rdb := sharedRedis.GetRedisClient(ctx)

	n := &notifier{
		rdb:         rdb,
		out:         out,
		folds:       ops.NewFolds(rdb, cooldown, foldPrefix),
		cooldown:    cooldown,
		minSeverity: minSeverity,
		name:        name,
		version:     version,
		consumer:    consumer,
		claimIdle:   claimIdle,
		startWindow: startWindow,
	}
	log.Printf("notifier: name=%s channels=%s stream=%s consumer=%s cooldown=%s claim_idle=%s min_severity=%s",
		name, out.names(), sharedOps.Stream, consumer, cooldown, claimIdle, minSeverity)
	n.run(ctx)
}

func durationEnv(key, fallback string) time.Duration {
	d, err := time.ParseDuration(getEnv(key, fallback))
	if err != nil {
		log.Fatalf("%s: %v", key, err)
	}
	return d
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

// notifier is one copy. Several copies may read one stream: each reads under
// its own consumer name, claims what a stopped copy read and did not send,
// and folds into state kept in Redis, so each event is sent once.
type notifier struct {
	rdb         *redis.Client
	out         sender
	folds       *ops.Folds
	cooldown    time.Duration
	minSeverity sharedOps.Severity
	name        string
	version     string

	consumer    string        // this copy's name in the group
	claimIdle   time.Duration // a message pending this long elsewhere is taken over; 0, never
	startWindow time.Duration // one start message per version within it; 0, every copy tells its own
}

func (n *notifier) run(ctx context.Context) {
	n.announce(ctx)

	for {
		_, err := n.rdb.XGroupCreateMkStream(ctx, sharedOps.Stream, redisGroup, "0").Result()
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

	// Claims run at start and then every half CLAIM_IDLE, between reads: a
	// read blocks no longer than that.
	var block, claimEvery time.Duration
	if n.claimIdle > 0 {
		claimEvery = max(n.claimIdle/2, 10*time.Millisecond)
		block = claimEvery
	}
	var lastClaim time.Time

	for {
		select {
		case <-ctx.Done():
			log.Println("notifier: context cancelled, stopping")
			return
		default:
		}

		if claimEvery > 0 && time.Since(lastClaim) >= claimEvery {
			n.claim(ctx)
			lastClaim = time.Now()
		}

		streams, err := n.rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group:    redisGroup,
			Consumer: n.consumer,
			Streams:  []string{sharedOps.Stream, ">"},
			Count:    10,
			Block:    block,
		}).Result()
		if errors.Is(err, redis.Nil) {
			continue
		}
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
				n.handle(ctx, msg)
			}
		}
	}
}

// announce sends the start message, once per version and name within the
// start window, however many copies start: the first to set the key tells.
// Without Redis to ask, it tells anyway.
func (n *notifier) announce(ctx context.Context) {
	if n.startWindow > 0 {
		key := startedPrefix + n.name + ":" + n.version
		first, err := n.rdb.SetNX(ctx, key, n.consumer, n.startWindow).Result()
		switch {
		case err != nil:
			log.Printf("start message: cannot ask who told it (%v), telling", err)
		case !first:
			log.Printf("start of %s already told by another copy", n.version)
			return
		}
	}
	if err := n.out.Send(ctx, fmt.Sprintf("%s 🟢 started (%s)", n.name, n.version)); err != nil {
		log.Printf("startup message: %v", err)
	}
}

// claim takes over every message of the group pending longer than CLAIM_IDLE
// with any consumer, this one included (a previous life under the same name),
// and handles it. go-redis v8's XAutoClaim expects the two-element reply of
// Redis 6.2 and fails on Redis 7's three, so the reply is read here.
func (n *notifier) claim(ctx context.Context) {
	start := "0-0"
	for ctx.Err() == nil {
		res, err := n.rdb.Do(ctx, "XAUTOCLAIM", sharedOps.Stream, redisGroup, n.consumer,
			n.claimIdle.Milliseconds(), start, "COUNT", 10).Result()
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("claim %s: %v", sharedOps.Stream, err)
			}
			return
		}
		next, msgs, gone, err := parseAutoClaim(res)
		if err != nil {
			log.Printf("claim %s: %v", sharedOps.Stream, err)
			return
		}
		for _, id := range gone {
			n.ack(ctx, id)
		}
		for _, msg := range msgs {
			log.Printf("claimed %s, idle over %s", msg.ID, n.claimIdle)
			n.handle(ctx, msg)
		}
		if next == "0-0" || next == start {
			return
		}
		start = next
	}
}

// parseAutoClaim reads XAUTOCLAIM's reply: the next start, the entries, and
// (Redis 6.2) entries deleted from the stream, which come as nil and are
// returned as gone so they can be acknowledged. Redis 7 drops those from the
// pending list itself and names them in a third element, ignored here.
func parseAutoClaim(res interface{}) (next string, msgs []redis.XMessage, gone []string, err error) {
	parts, ok := res.([]interface{})
	if !ok || len(parts) < 2 {
		return "", nil, nil, fmt.Errorf("XAUTOCLAIM reply %T of unexpected shape", res)
	}
	if next, ok = parts[0].(string); !ok {
		return "", nil, nil, fmt.Errorf("XAUTOCLAIM next start is %T", parts[0])
	}
	entries, ok := parts[1].([]interface{})
	if !ok {
		return "", nil, nil, fmt.Errorf("XAUTOCLAIM entries are %T", parts[1])
	}
	for _, e := range entries {
		pair, ok := e.([]interface{})
		if !ok || len(pair) != 2 {
			continue
		}
		id, _ := pair[0].(string)
		if id == "" {
			continue
		}
		fields, ok := pair[1].([]interface{})
		if !ok {
			gone = append(gone, id)
			continue
		}
		values := make(map[string]interface{}, len(fields)/2)
		for i := 0; i+1 < len(fields); i += 2 {
			k, _ := fields[i].(string)
			values[k] = fields[i+1]
		}
		msgs = append(msgs, redis.XMessage{ID: id, Values: values})
	}
	return next, msgs, gone, nil
}

func (n *notifier) ack(ctx context.Context, id string) {
	if err := n.rdb.XAck(ctx, sharedOps.Stream, redisGroup, id).Err(); err != nil {
		log.Printf("ack %s: %v", id, err)
	}
}

// handle delivers one message and acknowledges it after the send, sent or
// refused: a copy stopped before the acknowledgement leaves it pending for
// another to claim.
func (n *notifier) handle(ctx context.Context, msg redis.XMessage) {
	defer n.ack(ctx, msg.ID)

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
	n.deliver(ctx, e)
}

// deliver decides what one event becomes. A recovery always goes out, whatever
// the minimum severity, and ends the fold of its service and stage; a failure
// goes out when severe enough and not folded into an earlier one.
func (n *notifier) deliver(ctx context.Context, e sharedOps.Event) {
	var text string
	switch {
	case e.Severity == sharedOps.SeverityResolved:
		suppressed, err := n.folds.Resolve(ctx, e.Service, e.Stage)
		if err != nil {
			log.Print(err)
		}
		text = ops.Format(n.name, e, suppressed, n.cooldown)
	case n.minSeverity == sharedOps.SeverityError && e.Severity != sharedOps.SeverityError:
		return
	default:
		send, suppressed, err := n.folds.Allow(ctx, e)
		if err != nil {
			log.Print(err)
		}
		if !send {
			return
		}
		text = ops.Format(n.name, e, suppressed, n.cooldown)
	}
	if err := n.out.Send(ctx, text); err != nil {
		log.Printf("send %s/%s: %v", e.Service, e.Stage, err)
	}
}
