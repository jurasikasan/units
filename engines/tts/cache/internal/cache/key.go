package cache

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

// Request is one speech request as the caller sent it: its bytes, passed to
// the upstream unchanged, and the fields read from them.
type Request struct {
	Raw    []byte
	fields map[string]any
}

// ParseRequest reads a POST /v1/audio/speech body. It must be one JSON
// object; what is in it is the upstream's to judge.
func ParseRequest(raw []byte) (Request, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // "speed": 1 and 1.0 stay as sent, not both 1
	var v any
	if err := dec.Decode(&v); err != nil {
		return Request{}, fmt.Errorf("the body is not JSON: %w", err)
	}
	if dec.More() {
		return Request{}, errors.New("the body is more than one JSON value")
	}
	m, ok := v.(map[string]any)
	if !ok {
		return Request{}, errors.New("the body is not a JSON object")
	}
	return Request{Raw: raw, fields: m}, nil
}

// Streamed says whether the caller asked for audio as server-sent events
// (OpenAI's stream_format "sse"): such a request is passed through, never
// cached.
func (r Request) Streamed() bool {
	s, _ := r.fields["stream_format"].(string)
	return s == "sse"
}

// Key names the audio a request makes under an upstream revision: a sha256
// of every field of the request (model, voice, input, response_format, speed,
// instructions, and whatever else a caller sends, since any of them may
// change the audio) together with the revision. The fields are written out
// with their keys sorted, so key order and whitespace do not matter; values
// are as sent — the text is not normalised, a number keeps its spelling.
func (r Request) Key(revision string) string {
	canon, err := json.Marshal(map[string]any{"request": r.fields, "revision": revision})
	if err != nil { // only decoded JSON is in fields; it always marshals
		panic(err)
	}
	sum := sha256.Sum256(canon)
	return hex.EncodeToString(sum[:])
}

// Summary is a short line for logs: model, voice and the first words.
func (r Request) Summary() string {
	in, _ := r.fields["input"].(string)
	if rs := []rune(in); len(rs) > 40 {
		in = string(rs[:40]) + "…"
	}
	return fmt.Sprintf("%v/%v %q", r.fields["model"], r.fields["voice"], in)
}
