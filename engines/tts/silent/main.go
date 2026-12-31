// Command silent is a voice that makes no sound: OpenAI's speech API answered
// with a WAV of silence as long as the text takes to say. Whoever speaks
// through it keeps the pace, the pauses and the cuts of speech, and no engine
// synthesises anything.
package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"
)

const (
	// voice is its one voice, for every language.
	voice = "any"
	// rate is low: silence has nothing to lose, and speaking resamples.
	rate = 8000
	// maxBody bounds a request, and with it the silence answered.
	maxBody = 64 << 10
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8000"
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	slog.Info("silent listening", "port", port)
	srv := &http.Server{Addr: ":" + port, Handler: handler(), ReadHeaderTimeout: 10 * time.Second}
	slog.Error("http", "err", srv.ListenAndServe().Error())
	os.Exit(1)
}

func handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/audio/speech", speech)
	mux.HandleFunc("GET /v1/audio/voices", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, map[string]any{"voices": []any{map[string]any{"id": voice, "langs": []string{}}}})
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, map[string]any{"status": "ok", "engine": "silent"})
	})
	return mux
}

func speech(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if tooBig := (*http.MaxBytesError)(nil); errors.As(err, &tooBig) {
		refuse(w, http.StatusRequestEntityTooLarge, "a request is at most %d bytes", maxBody)
		return
	}
	if err != nil {
		return // the caller is gone
	}
	var in struct {
		Input  string `json:"input"`
		Voice  string `json:"voice"`
		Format string `json:"response_format"`
	}
	switch err := json.Unmarshal(raw, &in); {
	case err != nil:
		refuse(w, http.StatusBadRequest, "not a speech request: %v", err)
	case in.Input == "":
		refuse(w, http.StatusBadRequest, "input is required")
	case in.Voice != voice:
		refuse(w, http.StatusBadRequest, "unknown voice %q (see GET /v1/audio/voices)", in.Voice)
	case in.Format != "" && in.Format != "wav":
		refuse(w, http.StatusBadRequest, "response_format %q: this engine answers wav only", in.Format)
	default:
		wav := silence(saying(in.Input))
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("Content-Length", fmt.Sprint(len(wav)))
		_, _ = w.Write(wav)
	}
}

// silence is a WAV of d with nothing in it, 16-bit mono.
func silence(d time.Duration) []byte {
	data := 2 * int(d*rate/time.Second)
	b := make([]byte, 0, 44+data)
	b = append(b, "RIFF"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(36+data))
	b = append(b, "WAVEfmt "...)
	b = binary.LittleEndian.AppendUint32(b, 16)
	b = binary.LittleEndian.AppendUint16(b, 1) // PCM
	b = binary.LittleEndian.AppendUint16(b, 1) // mono
	b = binary.LittleEndian.AppendUint32(b, rate)
	b = binary.LittleEndian.AppendUint32(b, 2*rate)
	b = binary.LittleEndian.AppendUint16(b, 2)
	b = binary.LittleEndian.AppendUint16(b, 16)
	b = append(b, "data"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(data))
	return b[:44+data]
}

func answer(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// refuse answers in OpenAI's shape of an error, which a router passes on.
func refuse(w http.ResponseWriter, code int, format string, args ...any) {
	answer(w, code, map[string]any{"error": map[string]any{"message": fmt.Sprintf(format, args...), "type": "invalid_request_error"}})
}
