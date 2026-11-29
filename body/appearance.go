package body

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Words is an appearance of words only: one OpenAI text content part.
func Words(text string) json.RawMessage {
	b, _ := json.Marshal([]map[string]string{{"type": "text", "text": text}})
	return b
}

// appearanceOf is a spec's appearance, held to its shape (CONTRACT §2.6):
// OpenAI content parts — a JSON array of objects, each with a type — kept
// as given (compacted); or, for one release, a description read as one text
// part. Both given is an error; neither, or an empty description, is none.
// What the parts say is not read here: they are carried for whoever plays
// space.
func appearanceOf(appearance json.RawMessage, description string) (json.RawMessage, error) {
	description = strings.TrimSpace(description)
	given := len(bytes.TrimSpace(appearance)) > 0 && string(bytes.TrimSpace(appearance)) != "null"
	switch {
	case given && description != "":
		return nil, errors.New("appearance and description are both given: description is appearance's older name, give one")
	case !given && description == "":
		return nil, nil
	case !given:
		return Words(description), nil
	}
	var parts []map[string]json.RawMessage
	if err := json.Unmarshal(appearance, &parts); err != nil {
		return nil, errors.New(`appearance is OpenAI's content parts, [{"type":"text","text":…}, {"type":"image_url","image_url":{"url":"data:…"}}]`)
	}
	if len(parts) == 0 {
		return nil, nil
	}
	for i, p := range parts {
		var typ string
		if err := json.Unmarshal(p["type"], &typ); err != nil || typ == "" {
			return nil, fmt.Errorf("appearance: part %d has no type", i)
		}
	}
	var out bytes.Buffer
	if err := json.Compact(&out, appearance); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
