package main

import (
	"time"
	"unicode"
)

// How long a real voice takes over a text, fitted by least squares to 57
// phrases in 15 languages said by zonos3's native voices (README, "The pace").
// What tells is how much one written character says, not which language it is:
// languages written in letters came out alike.
const (
	base      = 520 * time.Millisecond // the clip's own silence, and the breath
	perPause  = 410 * time.Millisecond // . , ; : ! ? … — between words
	perLetter = 73 * time.Millisecond
	perGlyph  = 175 * time.Millisecond // a kana, a Han character, a Hangul syllable
	perDigit  = 710 * time.Millisecond // said as a word of its own
)

// saying is how long text takes to say aloud; nothing to say, no time.
func saying(text string) time.Duration {
	var d time.Duration
	pause := false // punctuation met since the last word: it counts once a word follows
	for _, r := range text {
		var c time.Duration
		switch {
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			c = perGlyph
		case unicode.IsLetter(r):
			c = perLetter
		case unicode.IsNumber(r):
			c = perDigit
		default:
			pause = pause || breaks(r)
			continue
		}
		if d == 0 {
			d = base
		} else if pause {
			d += perPause
		}
		pause = false
		d += c
	}
	return d
}

// breaks is whether a voice stops a little at r. A hyphen and an apostrophe
// are inside a word.
func breaks(r rune) bool {
	switch r {
	case '-', '\'', '’', '"', '«', '»', '“', '”', '(', ')', '/', '%', '&', '#', '@', '*', '_', '‐', '‑':
		return false
	}
	return unicode.IsPunct(r)
}
