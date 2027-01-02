package brain

import (
	"encoding/json"
	"strings"
	"testing"
)

// scanAll feeds args cut into pieces of n bytes and gives what the scanner
// gave, joined, and each piece it gave.
func scanAll(args string, n int) (*textScanner, string, []string) {
	s := &textScanner{}
	var got []string
	for i := 0; i < len(args); i += n {
		if t := s.Feed(args[i:min(i+n, len(args))]); t != "" {
			got = append(got, t)
		}
	}
	return s, strings.Join(got, ""), got
}

// Whatever the cut, the text read early is the text a JSON decoder reads:
// escapes, \u sequences and surrogate pairs split across pieces, raw UTF-8
// split mid-rune, keys before and after, nested values skipped.
func TestTextScanner_SameAsJSON(t *testing.T) {
	t.Parallel()
	for _, args := range []string{
		`{"text":"Добрый день. Ваш заказ готов."}`,
		`{"text": "line\none \"quoted\" \\ back\/slash \t tab"}`,
		`{"text":"\u0414\u043e\u0431\u0440\u044b\u0439 \ud83d\ude00 smile"}`,
		` { "voice" : "piper_denis", "opts": {"a": [1, "}", {"b": "\""}]}, "n": 3, "text" : "after others" } `,
		`{"text":"first","voice":"late","text":"again"}`,
		`{"text":"emoji 😀 and ё"}`,
		`{"text":""}`,
	} {
		var want struct{ Text string }
		if err := json.Unmarshal([]byte(args), &want); err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		if strings.Contains(args, `"text":"again"`) {
			want.Text = "first" // the first text is the one spoken; a second is late
		}
		for n := 1; n <= len(args); n++ {
			s, got, pieces := scanAll(args, n)
			if s.Failed() || got != want.Text || !s.Done() {
				t.Fatalf("%s cut by %d: %q (failed %v, done %v), want %q", args, n, got, s.Failed(), s.Done(), want.Text)
			}
			for _, p := range pieces {
				if !utf8Valid(p) {
					t.Fatalf("%s cut by %d: a piece is not whole UTF-8: %q", args, n, p)
				}
			}
		}
	}
}

func utf8Valid(s string) bool { return strings.ToValidUTF8(s, "\uFFFD") == s }

// The text comes out while the arguments are still being written.
func TestTextScanner_GivesTextBeforeTheEnd(t *testing.T) {
	t.Parallel()
	s := &textScanner{}
	if got := s.Feed(`{"text":"Добрый д`); got != "Добрый д" || !s.Started() || s.Done() {
		t.Fatalf("first fragment: %q", got)
	}
	if got := s.Feed(`ень. Ва`); got != "ень. Ва" {
		t.Fatalf("second: %q", got)
	}
	if got := s.Feed(`ш."}`); got != "ш." || !s.Done() {
		t.Fatalf("last: %q", got)
	}
}

// Keys after the text are noted; they do not reach the sound.
func TestTextScanner_LateKeys(t *testing.T) {
	t.Parallel()
	s, got, _ := scanAll(`{"voice":"a","text":"hi","voice2":"b","n":1}`, 3)
	if got != "hi" || strings.Join(s.Late(), ",") != "voice2,n" {
		t.Fatalf("got %q, late %v", got, s.Late())
	}
}

// Not an object, or a text that is not a string: not read early.
func TestTextScanner_Fails(t *testing.T) {
	t.Parallel()
	for _, args := range []string{`["text"]`, `"hello"`, `{"text": 42}`, `{"text": null}`, `{"text" "x"}`, `nonsense`} {
		if s, got, _ := scanAll(args, 2); !s.Failed() || got != "" {
			t.Fatalf("%s: got %q, failed %v", args, got, s.Failed())
		}
	}
	// No text at all: nothing given, not failed, not started.
	if s, got, _ := scanAll(`{"reason":"bye"}`, 2); s.Failed() || s.Started() || got != "" {
		t.Fatalf("no text: %q %v %v", got, s.Failed(), s.Started())
	}
}
