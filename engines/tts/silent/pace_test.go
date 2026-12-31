package main

import (
	"math"
	"testing"
	"time"
)

// Phrases as zonos3's native voices said them, seconds of the whole clip.
var said = []struct {
	voice, text string
	seconds     float64
}{
	{"ru_vera", "Алло, здравствуйте!", 1.8},
	{"ru_vera", "Я звоню вам из телефонной компании, мы проверяем качество связи.", 4.3},
	{"ru_vera", "Хорошо, до свидания.", 2.1},
	{"uk_taras", "Добрий день!", 1.0},
	{"uk_taras", "Мене звати Анна, я перевіряю, як проходять дзвінки.", 4.53},
	{"uk_taras", "Номер закінчується на 4589, правильно?", 5.8},
	{"bg_rada", "Извинете, може ли да говоря с Ана?", 2.87},
	{"bg_rada", "Казвам се Ана и тествам как минават обажданията.", 3.87},
	{"fr_claire", "C'est Anna, je vérifie la connexion téléphonique.", 3.33},
	{"en_savannah", "Can I speak to Anna?", 1.4},
	{"ja_hana", "もしもし、聞こえますか。", 2.6},
	{"ja_kenji", "すみません、よく聞こえません。もう一度お願いします。", 4.4},
	{"el_eleni", "Συγγνώμη, δεν σας ακούω καλά. Μπορείτε να επαναλάβετε;", 4.67},
	{"he_noa", "סליחה, לא שומעים טוב. אפשר לחזור על זה?", 3.67},
	{"sv_nils", "Ursäkta, jag hör dig inte så bra. Kan du upprepa?", 4.33},
	{"da_freja", "Undskyld, jeg kan ikke høre dig så godt. Kan du gentage det?", 4.4},
	{"hu_ilona", "Halló? Hall engem?", 2.0},
	{"id_dewi", "Halo? Apakah Anda mendengar saya?", 3.07},
	{"tl_luz", "Hello? Naririnig po ba ninyo ako?", 2.8},
}

func TestAsLongAsAloud(t *testing.T) {
	var all, want float64
	for _, c := range said {
		got := saying(c.text).Seconds()
		all, want = all+got, want+c.seconds
		if r := got / c.seconds; r < 0.65 || r > 1.45 {
			t.Errorf("%s %q: %.2f s, aloud %.2f", c.voice, c.text, got, c.seconds)
		}
	}
	if r := all / want; math.Abs(r-1) > 0.08 {
		t.Errorf("all of them: %.1f s, aloud %.1f", all, want)
	}
}

func TestSaying(t *testing.T) {
	for text, want := range map[string]time.Duration{
		"":              0,
		"…?!":           0,
		"Hi":            base + 2*perLetter,
		"Hi!":           base + 2*perLetter,
		"— Hi.":         base + 2*perLetter,
		"Hi... you":     base + 5*perLetter + perPause,
		"don't re-read": base + 10*perLetter,
		"at 10":         base + 2*perLetter + 2*perDigit,
		"한국":            base + 2*perGlyph,
	} {
		if got := saying(text); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
}
