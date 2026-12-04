// Package classify asks a sound engine (engines/sound/sherpa) which sound
// classes a clip of 16 kHz PCM holds: POST /v1/audio/classifications, a
// multipart WAV as OpenAI's transcriptions take one, answered as a list of
// {label, score}, best first.
package classify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"github.com/jurasikasan/units/senses/hearing/internal/sound"
	"github.com/jurasikasan/units/senses/hearing/internal/stt"
)

// Door is where clips are classified: the engine's base (…/v1), its bearer
// (empty for an engine) and the model to name.
type Door struct {
	URL, Key, Model string
}

// Result is a clip's classes, best first, and the model that found them.
type Result struct {
	Model  string
	Scores []sound.Score
}

// Classify POSTs the samples as a 16 kHz mono WAV with top_k and returns the
// classes the engine answers. Any transport or HTTP failure is an error.
func Classify(ctx context.Context, d Door, client *http.Client, pcm16k []int16, topK int) (Result, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "audio.wav")
	if err != nil {
		return Result{}, err
	}
	if _, err := part.Write(stt.EncodeWAV(pcm16k)); err != nil {
		return Result{}, err
	}
	for _, f := range [][2]string{{"model", d.Model}, {"top_k", strconv.Itoa(topK)}} {
		if err := mw.WriteField(f[0], f[1]); err != nil {
			return Result{}, err
		}
	}
	if err := mw.Close(); err != nil {
		return Result{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(d.URL, "/")+"/audio/classifications", &body)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if d.Key != "" {
		req.Header.Set("Authorization", "Bearer "+d.Key)
	}
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return Result{}, err
	}
	if resp.StatusCode/100 != 2 {
		msg := string(raw)
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
		return Result{}, fmt.Errorf("sound %s: status %d: %s", d.Model, resp.StatusCode, msg)
	}
	var out struct {
		Model string `json:"model"`
		Data  []struct {
			Label string  `json:"label"`
			Score float64 `json:"score"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return Result{}, fmt.Errorf("sound %s: bad body: %w", d.Model, err)
	}
	r := Result{Model: out.Model}
	if r.Model == "" {
		r.Model = d.Model
	}
	for _, c := range out.Data {
		r.Scores = append(r.Scores, sound.Score{Class: c.Label, Score: c.Score})
	}
	return r, nil
}
