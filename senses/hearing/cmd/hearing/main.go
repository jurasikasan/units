// Command hearing runs the sense of hearing (C5): MCP tools open/close
// over streamable HTTP, RTP/UDP audio in, SenML packs of words heard on
// hearing_in, events on Redis.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jurasikasan/units/senses/hearing"
)

func main() {
	port := envInt("PORT", hearing.DefaultPort)
	cfg := hearing.Config{
		STTURL:          envStr("STT_URL", hearing.DefaultSTTURL),
		STTKey:          envStr("STT_KEY", ""),
		STTModel:        envStr("STT_MODEL", hearing.DefaultSTTModel),
		VADKind:         envStr("HEARING_VAD", hearing.DefaultVADKind),
		VADURL:          envStr("VAD_URL", hearing.DefaultVADURL),
		EnergyThreshold: envFloat("HEARING_ENERGY_THRESHOLD", hearing.DefaultEnergyThreshold),
		Onset:           envDur("HEARING_ONSET", hearing.DefaultOnset),
		MergeWindow:     envDur("HEARING_MERGE_WINDOW", hearing.DefaultMergeWindow),
		PreRoll:         envDur("HEARING_PREROLL", hearing.DefaultPreRoll),
		ShortWords:      envStr("HEARING_SHORT", hearing.DefaultShortWords),
		MaxUtterance:    envDur("HEARING_MAX_UTTERANCE", hearing.DefaultMaxUtterance),
		WordsTimeout:    envDur("HEARING_WORDS_TIMEOUT", hearing.DefaultWordsTimeout),
		MaxSessions:     envInt("HEARING_MAX_SESSIONS", hearing.DefaultMaxSessions),
		MaxSources:      envInt("HEARING_MAX_SOURCES", hearing.DefaultMaxSources),
		IdleTimeout:     envDur("HEARING_IDLE_TIMEOUT", hearing.DefaultIdleTimeout),
		AudioInHost:     envStr("AUDIO_IN_HOST", hearing.DefaultAudioInHost),
		PortMin:         envInt("AUDIO_IN_PORT_MIN", hearing.DefaultPortMin),
		PortMax:         envInt("AUDIO_IN_PORT_MAX", hearing.DefaultPortMax),
		InURL:           envStr("HEARING_IN_URL", hearing.DefaultInURL),
		DTMFInterDigit:  envDur("HEARING_DTMF_INTERDIGIT", hearing.DefaultDTMFInterDigit),
	}
	// A timeout of nothing, or a typo, would fail every transcription: stop
	// at start instead.
	cfg.STTTimeout = hearing.DefaultSTTTimeout
	if v := os.Getenv("HEARING_STT_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			log.Fatalf("hearing: HEARING_STT_TIMEOUT=%q: a duration above zero, e.g. 15s", v)
		}
		cfg.STTTimeout = d
	}
	cfg.LevelSilenceDBFS = envFloat("HEARING_LEVEL_SILENCE_DBFS", hearing.DefaultLevelSilenceDBFS)
	cfg.LevelSilence = envDur("HEARING_LEVEL_SILENCE", hearing.DefaultLevelSilence)
	cfg.LevelInterval = envDur("HEARING_LEVEL_INTERVAL", hearing.DefaultLevelInterval)
	cfg.QualityInterval = envDur("HEARING_QUALITY_INTERVAL", hearing.DefaultQualityInterval)
	cfg.VoiceURL = envStr("VOICE_URL", hearing.DefaultVoiceURL)
	cfg.VoiceKey = envStr("VOICE_KEY", "")
	cfg.VoiceModel = envStr("VOICE_MODEL", hearing.DefaultVoiceModel)
	cfg.VoiceMin = envDur("HEARING_VOICE_MIN", hearing.DefaultVoiceMin)
	cfg.VoiceJoinedMin = envDur("HEARING_VOICE_JOINED_MIN", hearing.DefaultVoiceJoinedMin)
	cfg.SoundURL = envStr("SOUND_URL", hearing.DefaultSoundURL)
	cfg.SoundKey = envStr("SOUND_KEY", "")
	cfg.SoundModel = envStr("SOUND_MODEL", hearing.DefaultSoundModel)
	cfg.SoundWindow = envDur("HEARING_SOUND_WINDOW", hearing.DefaultSoundWindow)
	cfg.SoundMinScore = envFloat("HEARING_SOUND_MIN_SCORE", hearing.DefaultSoundMinScore)
	// A deployment's tone plan, if any, must be one hearing ships: a typo
	// would otherwise fail every open that asks for tones.
	if cfg.TonesPlan = envStr("HEARING_TONES_PLAN", ""); cfg.TonesPlan != "" {
		if _, err := hearing.ShippedTonePlan(cfg.TonesPlan); err != nil {
			log.Fatalf("hearing: HEARING_TONES_PLAN: %v", err)
		}
	}
	// Create the sink first: a Redis outage fails the service fast.
	svc := hearing.NewService(appendSink(cfg, hearing.NewRedisSink(context.Background())))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"status":"ok"}`)
	})
	mcpSrv := hearing.NewMCPServer(svc)
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return mcpSrv
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	mux.Handle("POST /in/{session_id}", svc.InputHandler())

	addr := ":" + strconv.Itoa(port)
	log.Printf("hearing: listening on %s (health on GET /health, MCP on /mcp, hearing_in on POST /in/{session_id})", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("hearing: %v", err)
	}
}

func appendSink(cfg hearing.Config, sink hearing.Sink) hearing.Config {
	cfg.Sink = sink
	return cfg
}

func envStr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func envInt(name string, def int) int {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
		log.Printf("hearing: bad %s=%q, using %d", name, v, def)
	}
	return def
}

func envFloat(name string, def float64) float64 {
	if v := os.Getenv(name); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
		log.Printf("hearing: bad %s=%q, using %v", name, v, def)
	}
	return def
}

func envDur(name string, def time.Duration) time.Duration {
	if v := os.Getenv(name); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
		log.Printf("hearing: bad %s=%q, using %s", name, v, def)
	}
	return def
}
