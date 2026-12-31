// Command space knows where bodies are and makes them perceive by it:
// locations with their sources on its own Postgres, occupants put in them,
// mouths paired within a location, and what is there sent to each perceiving
// organ — on the bodies' own events, read off their streams.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jurasikasan/units/shared/events"
	sharedredis "github.com/jurasikasan/units/shared/redis"
	"github.com/jurasikasan/units/space"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	every, err := time.ParseDuration(envOr("SPACE_RECONCILE", "30s"))
	if err != nil || every <= 0 {
		die(log, "SPACE_RECONCILE is a duration", err)
	}

	hands, err := strconv.Atoi(envOr("SPACE_HANDS", strconv.Itoa(space.DefaultHands)))
	if err != nil || hands < 0 {
		die(log, "SPACE_HANDS is how many things one holds, 0 for no bound", err)
	}

	speech := envOr("SPACE_SPEECH", "sound")
	if speech != "sound" && speech != "words" {
		die(log, "SPACE_SPEECH is sound or words, not "+speech, nil)
	}

	sound := envOr("SPACE_SOUND", "always")
	if sound != "always" && sound != "tapped" {
		die(log, "SPACE_SOUND is always or tapped, not "+sound, nil)
	}
	if sound == "tapped" && speech != "words" {
		die(log, "SPACE_SOUND=tapped needs SPACE_SPEECH=words: with neither sound nor words nobody hears anybody", nil)
	}

	pool, err := pgxpool.New(ctx, mustEnv("DATABASE_URL"))
	if err != nil {
		die(log, "postgres", err)
	}
	defer pool.Close()
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		die(log, "postgres unreachable", err)
	}
	store, err := space.NewPGStore(ctx, pool)
	if err != nil {
		die(log, "postgres", err)
	}
	if f := envOr("SEED_FILE", ""); f != "" {
		seed(ctx, log, store, f)
	}

	rdb := sharedredis.GetRedisClient(ctx)
	streams := &space.Streams{Client: rdb, Group: envOr("SPACE_GROUP", "space"), Consumer: "space", Log: log}
	pub := events.Redis{Client: rdb, Stream: space.EventsStream, Source: space.EventsSource}
	world := space.NewWorld(store, pub, streams, log)
	world.Hands = hands
	world.InWords = speech == "words"
	world.SoundTapped = sound == "tapped"

	go func() {
		// A restart is a hard reload: everything paired, what is there sent
		// to every occupant's every perceiving organ.
		if err := world.Reload(ctx); err != nil {
			log.Error("reload failed: occupants unread", "err", err.Error())
		}
		go streams.Run(ctx, world.BodyEvent)
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				world.Reconcile(ctx)
			}
		}
	}()

	srv := &http.Server{Addr: ":" + envOr("PORT", "8080"), Handler: (&space.Server{Store: store, World: world}).Handler(),
		ReadHeaderTimeout: 10 * time.Second}
	go func() { <-ctx.Done(); _ = srv.Shutdown(context.Background()) }()
	log.Info("space listening", "addr", srv.Addr, "reconcile", every.String(), "hands", hands, "speech", speech, "sound", sound)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		die(log, "http", err)
	}
}

// seed makes the locations in the file that are not there yet.
func seed(ctx context.Context, log *slog.Logger, st space.Store, file string) {
	b, err := os.ReadFile(file)
	if err != nil {
		die(log, "seed", err)
	}
	var ls []space.Location
	if err := json.Unmarshal(b, &ls); err != nil {
		die(log, "seed "+file, err)
	}
	made, err := space.Seed(ctx, st, ls)
	if err != nil {
		die(log, "seed", err)
	}
	log.Info("seeded", "file", file, "locations", len(ls), "made", made)
}

func mustEnv(k string) string {
	v := os.Getenv(k)
	if v == "" {
		die(slog.Default(), k+" is required", nil)
	}
	return v
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func die(log *slog.Logger, what string, err error) {
	if err != nil {
		log.Error(what, "err", err.Error())
	} else {
		log.Error(what)
	}
	os.Exit(1)
}
