// Package sample is four made-up days of a made-up Nora: her journal as the brain writes one,
// what it bears and what it does not, and what a stand-in for a model says of it.
package sample

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed journal.jsonl
var journal []byte

//go:embed key.json
var key []byte

//go:embed answers.json
var answers []byte

// Fact is something a card may say, known by its words: one of each group, and none of Unless.
type Fact struct {
	Fact   string     `json:"fact"`
	Why    string     `json:"why"`
	Words  [][]string `json:"words"`
	Unless []string   `json:"unless"`
	By     []string   `json:"by"`
	Teller []string   `json:"teller"`
	Lines  []int      `json:"lines"`
}

// Key is the hand-written truth of the journal.
type Key struct {
	Owner  string   `json:"owner"`
	Name   string   `json:"name"`
	Is     []string `json:"is"`
	Nights []int    `json:"nights"` // the last entry before each sleep
	// Nowhere is what no card may say.
	Nowhere []Fact `json:"nowhere"`
	Cards   map[string]struct {
		Bears []Fact `json:"bears"`
		Not   []Fact `json:"not"`
		// Moment is what was so for a moment, and is not who the owner is.
		Moment []Fact `json:"moment"`
		Over   []Fact `json:"over"` // what is no longer so after the last night
	} `json:"cards"`
}

// Answer is what the stand-in writes about somebody when every line it names is before it.
type Answer struct {
	About     string   `json:"about"`
	Says      string   `json:"says"`
	Text      string   `json:"text"`
	Lines     []string `json:"lines"`
	InsteadOf []string `json:"instead_of"`
	Ends      []struct {
		Old string `json:"old"`
		Was string `json:"was"`
	} `json:"ends"` // the old lines it makes untrue, when it is asked that
}

// Journal is the entries, one a seq from 1.
func Journal() []json.RawMessage {
	var out []json.RawMessage
	for _, l := range bytes.Split(bytes.TrimSpace(journal), []byte("\n")) {
		out = append(out, json.RawMessage(l))
	}
	return out
}

// TheKey is the key.
func TheKey() Key {
	var k Key
	must(json.Unmarshal(key, &k))
	return k
}

// Answers are the stand-in's.
func Answers() []Answer {
	var a []Answer
	must(json.Unmarshal(answers, &a))
	return a
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// Said tells whether the text says the fact.
func (f Fact) Said(text string) bool {
	text = strings.ToLower(text)
	for _, u := range f.Unless {
		if strings.Contains(text, u) {
			return false
		}
	}
	for _, g := range f.Words {
		any := false
		for _, w := range g {
			any = any || strings.Contains(text, w)
		}
		if !any {
			return false
		}
	}
	return true
}
