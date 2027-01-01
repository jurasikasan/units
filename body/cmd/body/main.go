// Command body runs one body: its senses opened and served as its ears and
// eyes, its own perception republished onto its stream, its acts as MCP tools.
package main

import (
	"context"
	"encoding/json"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/jurasikasan/units/body"
	sharedredis "github.com/jurasikasan/units/shared/redis"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	hc := body.HostConfig{
		HearingURL:        envStr("HEARING_MCP_URL", ""),
		SightURL:          envStr("SIGHT_MCP_URL", ""),
		SpeakingURL:       envStr("SPEAKING_MCP_URL", ""),
		ProprioceptionURL: envStr("PROPRIOCEPTION_MCP_URL", ""),
		SpaceURL:          envStr("SPACE_URL", ""),
		Group:             envStr("BODY_GROUP", body.DefaultHostGroup),
		SilentVoice:       envStr("BODY_SILENT_VOICE", ""),
		SpeakTimeout:      envDur("BODY_SPEAK_TIMEOUT", body.DefaultSpeakTimeout),
		PhraseIdle:        envDur("BODY_PHRASE_IDLE", body.DefaultPhraseIdle),
		Retry:             envDur("BODY_RETRY", body.DefaultRetry),
		SenseCheck:        envDur("BODY_SENSE_CHECK", body.DefaultSenseCheck),
		ThingCheck:        envDur("BODY_THING_CHECK", body.DefaultThingCheck),
		OrganHost:         envStr("BODY_ORGAN_HOST", body.DefaultOrganHost),
		OrganPortMin:      envInt("BODY_ORGAN_PORT_MIN", body.DefaultOrganPortMin),
		OrganPortMax:      envInt("BODY_ORGAN_PORT_MAX", body.DefaultOrganPortMax),
		URL:               envStr("BODY_URL", "http://body:"+strconv.Itoa(envInt("PORT", body.DefaultPort))),
	}
	if v := hc.SilentVoice; v != "" {
		must(body.CheckVoice(v), "BODY_SILENT_VOICE")
	}
	// 0: no bound on what a body holds.
	hc.Hands = body.DefaultHands
	if v := envStr("BODY_HANDS", ""); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			log.Fatalf("body: BODY_HANDS=%q is not a whole number, 0 or more", v)
		}
		hc.Hands = n
	}
	// 0: a phrase called while another is speaking is not said.
	hc.PauseWait = body.DefaultPauseWait
	if v := envStr("BODY_PAUSE_WAIT", ""); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			log.Fatalf("body: BODY_PAUSE_WAIT=%q is not a duration, 0 or more", v)
		}
		hc.PauseWait = d
	}
	// 0 keeps a let-go body's stream for ever.
	hc.StreamRetention = body.DefaultStreamRetention
	if v := envStr("BODY_STREAM_RETENTION", ""); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			log.Fatalf("body: BODY_STREAM_RETENTION=%q is not a duration, 0 or more", v)
		}
		hc.StreamRetention = d
	}
	// 0: a body's stream is not capped.
	hc.StreamMaxLen = body.DefaultStreamMaxLen
	if v := envStr("BODY_STREAM_MAXLEN", ""); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			log.Fatalf("body: BODY_STREAM_MAXLEN=%q is not a whole number, 0 or more", v)
		}
		hc.StreamMaxLen = n
	}
	if hc.OrganPortMax < hc.OrganPortMin+3 {
		log.Fatalf("body: BODY_ORGAN_PORT_MIN..MAX (%d-%d) has no room for one body's organs (4 ports)", hc.OrganPortMin, hc.OrganPortMax)
	}

	// A body named in the env is made at start, as a body run alone always
	// was: its group body_<name>, its MCP on /mcp too, GET /body. Without
	// one, the host carries only what is PUT.
	name := envStr("BODY_NAME", "")
	var spec body.Spec
	if name != "" {
		must(body.CheckName(name), "BODY_NAME")
		hc.Group = envStr("BODY_GROUP", body.GroupFor(name))
		spec = body.Spec{ID: envStr("BODY_ID", ""), Language: envStr("BODY_LANGUAGE", ""), Voice: envStr("BODY_VOICE", "")}
		if spec.ID != "" {
			_, err := uuid.Parse(spec.ID)
			must(err, "BODY_ID")
		}
		spec.Description = envStr("BODY_DESCRIPTION", "")
		if f := envStr("BODY_DESCRIPTION_FILE", ""); f != "" {
			if spec.Description != "" {
				log.Fatal("body: BODY_DESCRIPTION and BODY_DESCRIPTION_FILE are both set; one says what the body is")
			}
			raw, err := os.ReadFile(f)
			must(err, "BODY_DESCRIPTION_FILE")
			spec.Description = strings.TrimSpace(string(raw))
		}
		// Its appearance as content parts, inline or from a file; with a
		// description too, the spec is refused when the body is made.
		if a := envStr("BODY_APPEARANCE", ""); a != "" {
			spec.Appearance = json.RawMessage(a)
		}
		if f := envStr("BODY_APPEARANCE_FILE", ""); f != "" {
			if spec.Appearance != nil {
				log.Fatal("body: BODY_APPEARANCE and BODY_APPEARANCE_FILE are both set; one says what the body looks like")
			}
			raw, err := os.ReadFile(f)
			must(err, "BODY_APPEARANCE_FILE")
			spec.Appearance = raw
		}
		if hc.HearingURL != "" {
			spec.Senses = append(spec.Senses, "hearing")
		}
		if hc.SightURL != "" {
			spec.Senses = append(spec.Senses, "sight")
		}
		if hc.ProprioceptionURL != "" {
			spec.Senses = append(spec.Senses, "proprioception")
		}
		if hc.SpeakingURL != "" && spec.Voice == "" {
			log.Fatal("body: SPEAKING_MCP_URL is set and BODY_VOICE is not: speaking has no default voice")
		}
		if hc.SpeakingURL == "" {
			spec.Voice = ""
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	rdb := sharedredis.GetRedisClient(ctx)
	h := body.NewHost(hc, rdb, &http.Client{Timeout: 10 * time.Second}, logger)
	h.Default = name
	if stream := envStr("BODY_STREAM", ""); stream != "" {
		h.Overrides = func(c *body.Config) { c.Stream = stream }
	}
	logger.Info("body: up", "version", body.Version, "group", hc.Group, "hearing", hc.HearingURL != "",
		"sight", hc.SightURL != "", "proprioception", hc.ProprioceptionURL != "", "speaking", hc.SpeakingURL != "", "space", hc.SpaceURL != "", "hands", hc.Hands, "silent_voice", hc.SilentVoice, "pause_wait", hc.PauseWait.String(), "default", name)

	done := make(chan error, 1)
	go func() { done <- h.Run(ctx) }()
	select {
	case <-h.Ready():
	case err := <-done:
		log.Fatalf("body: %v", err)
	}
	if name != "" {
		l, _, err := h.Put(name, spec)
		must(err, "the body of the env")
		logger.Info("body: the env's body made", "name", name, "id", l.ID, "organs", l.Organs)
	}

	srv := &http.Server{Addr: ":" + strconv.Itoa(envInt("PORT", body.DefaultPort)), Handler: h.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("body: %v", err)
		}
	}()
	if err := <-done; err != nil {
		log.Fatalf("body: %v", err)
	}
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
}

func must(err error, name string) {
	if err != nil {
		log.Fatalf("body: %s: %v", name, err)
	}
}

func envStr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// envInt and envDur refuse a malformed value: a body started on a knob it
// did not read is worse than one that did not start.
func envInt(name string, def int) int {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		log.Fatalf("body: %s=%q is not a positive number", name, v)
	}
	return n
}

func envDur(name string, def time.Duration) time.Duration {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		log.Fatalf("body: %s=%q is not a positive duration", name, v)
	}
	return d
}
