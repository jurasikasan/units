// Package voice measures the voice in 16 kHz PCM: a speaker embedding from an
// engine behind POST /v1/audio/embeddings (engines/voice/sherpa), the request
// shaped as OpenAI's transcriptions, the answer as its embeddings.
package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/jurasikasan/units/senses/hearing/internal/stt"
)

// Door is where embeddings are asked: the engine's base (…/v1), its bearer
// (empty for an engine) and the model to name.
type Door struct {
	URL, Key, Model string
}

// Embedding is one clip's measurement: the vector and the model that made it,
// as the engine names it — embeddings of two models are not comparable.
type Embedding struct {
	Model  string
	Vector []float64
}

// Embed POSTs the samples as a 16 kHz 16-bit mono WAV to {URL}/audio/embeddings
// and returns the first embedding of the answer. Any transport or HTTP
// failure, or an answer without a vector, is an error.
func Embed(ctx context.Context, d Door, client *http.Client, pcm16k []int16) (Embedding, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "audio.wav")
	if err != nil {
		return Embedding{}, err
	}
	if _, err := part.Write(stt.EncodeWAV(pcm16k)); err != nil {
		return Embedding{}, err
	}
	if err := mw.WriteField("model", d.Model); err != nil {
		return Embedding{}, err
	}
	if err := mw.Close(); err != nil {
		return Embedding{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(d.URL, "/")+"/audio/embeddings", &body)
	if err != nil {
		return Embedding{}, err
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
		return Embedding{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return Embedding{}, err
	}
	if resp.StatusCode/100 != 2 {
		msg := string(raw)
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
		return Embedding{}, fmt.Errorf("voice %s: status %d: %s", d.Model, resp.StatusCode, msg)
	}
	var out struct {
		Model string `json:"model"`
		Data  []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return Embedding{}, fmt.Errorf("voice %s: bad body: %w", d.Model, err)
	}
	if len(out.Data) == 0 || len(out.Data[0].Embedding) == 0 {
		return Embedding{}, fmt.Errorf("voice %s: no embedding in the answer", d.Model)
	}
	model := out.Model
	if model == "" {
		model = d.Model
	}
	return Embedding{Model: model, Vector: out.Data[0].Embedding}, nil
}
