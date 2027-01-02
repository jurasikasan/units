package body

import (
	"encoding/json"
	"errors"
	"testing"
)

// UNIT-155: a spec's appearance is content parts, carried as given; a
// description is read for one release as one text part; both is bad_spec.
func TestSpecAppearance(t *testing.T) {
	t.Parallel()
	h := NewHost(HostConfig{}, nil, nil, nil)
	img := "data:image/jpeg;base64,/9j/4AAQ"
	parts := `[{"type": "text", "text": "a broad-shouldered man with a red beard"},
		{"type": "image_url", "image_url": {"url": "` + img + `"}}]`

	cfg, spec, err := h.config("olaf", Spec{Appearance: json.RawMessage(parts)})
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"type":"text","text":"a broad-shouldered man with a red beard"},{"type":"image_url","image_url":{"url":"` + img + `"}}]`
	if string(cfg.Appearance) != want || string(spec.Appearance) != want {
		t.Fatalf("appearance: %s / %s", cfg.Appearance, spec.Appearance)
	}

	// A description only: one text part, and the spec answered with
	// appearance, never description.
	cfg, spec, err = h.config("olaf", Spec{Description: "  a cat  "})
	if err != nil || string(cfg.Appearance) != `[{"text":"a cat","type":"text"}]` ||
		string(spec.Appearance) != string(cfg.Appearance) || spec.Description != "" {
		t.Fatalf("description: %s %+v %v", cfg.Appearance, spec, err)
	}
	b, _ := json.Marshal(spec)
	var told map[string]any
	_ = json.Unmarshal(b, &told)
	if _, ok := told["description"]; ok {
		t.Fatalf("a spec answered with description: %s", b)
	}

	// Neither: none, and nothing answered.
	cfg, spec, err = h.config("olaf", Spec{})
	if err != nil || cfg.Appearance != nil || spec.Appearance != nil {
		t.Fatalf("none: %s %v", cfg.Appearance, err)
	}
	self, _ := json.Marshal(Self{Name: "olaf"})
	if string(self) != `{"id":"","name":"olaf","ears":null,"eyes":null,"held":null,"hands":0}` {
		t.Fatalf("self with no appearance: %s", self)
	}

	// The body reads nothing in a part but its type: a part of a kind no
	// one knows yet is carried.
	if cfg, _, err = h.config("olaf", Spec{Appearance: json.RawMessage(`[{"type":"input_audio","input_audio":{"data":"x","format":"wav"}}]`)}); err != nil ||
		string(cfg.Appearance) != `[{"type":"input_audio","input_audio":{"data":"x","format":"wav"}}]` {
		t.Fatalf("an unknown part: %s %v", cfg.Appearance, err)
	}

	for what, s := range map[string]Spec{
		"both":                 {Description: "a cat", Appearance: json.RawMessage(`[{"type":"text","text":"a cat"}]`)},
		"a string":             {Appearance: json.RawMessage(`"a cat"`)},
		"an object":            {Appearance: json.RawMessage(`{"type":"text","text":"a cat"}`)},
		"a part not an object": {Appearance: json.RawMessage(`["a cat"]`)},
		"a part no type":       {Appearance: json.RawMessage(`[{"text":"a cat"}]`)},
	} {
		if _, _, err := h.config("olaf", s); !errors.Is(err, ErrSpec) {
			t.Fatalf("%s: %v", what, err)
		}
	}
}
