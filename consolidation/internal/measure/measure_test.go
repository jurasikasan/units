package measure

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/consolidation"
	"github.com/jurasikasan/units/consolidation/internal/standin"
	"github.com/jurasikasan/units/consolidation/sample"
)

// The stand-in's mistakes are known, and the meter finds them and no others: two sensations
// made up, one thing told that was laid on what was seen, a pencil held taken for who she is. Its others the unit does not let by.
func TestTheMeter(t *testing.T) {
	m := httptest.NewServer(&standin.Model{})
	defer m.Close()
	s, err := Nights(context.Background(), consolidation.Door{URL: m.URL, Model: "standin"},
		How{Language: "Russian", Most: consolidation.Budget{Calls: 60, Tokens: 1000000}})
	require.NoError(t, err)
	s.Lines, s.Spent = nil, consolidation.Budget{}
	assert.Equal(t, Score{Written: 42, Borne: 40, MadeUp: 2, ByRight: 39, Told: 18, TellRight: 18, Moment: 1}, s)
}

// A night that stops is begun again, and what was written is scored though it never ends.
func TestStops(t *testing.T) {
	m := httptest.NewServer(&standin.Model{})
	defer m.Close()
	door := consolidation.Door{URL: m.URL, Model: "standin"}
	s, err := Nights(context.Background(), door, How{Most: consolidation.Budget{Calls: 4, Tokens: 1000000}, Again: 20})
	require.NoError(t, err)
	assert.Equal(t, 42, s.Written)
	assert.Positive(t, s.Stops)
	s, err = Nights(context.Background(), door, How{Most: consolidation.Budget{Calls: 4, Tokens: 1000000}, Again: 1})
	require.ErrorContains(t, err, "budget")
	assert.Positive(t, s.Written)
	assert.Equal(t, 2, s.Stops, "one a night")
}

// A card of a door, and who somebody is gone with a day, are seen by the meter.
func TestPartsAndLost(t *testing.T) {
	c := consolidation.Card{ID: "c", Marks: []consolidation.Mark{{Sense: "self", Value: "x"}}}
	door := consolidation.Card{ID: "d", Marks: []consolidation.Mark{{Sense: "sight", Value: "urn:space:library:door:"}}}
	who := consolidation.Line{Says: "what", Text: "Я не певица.", By: "guessed"}
	plan := consolidation.Line{Says: "expect", Text: "Вернуть лампу в пятницу.", By: "guessed"}
	m := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/cards":
			_ = json.NewEncoder(w).Encode([]consolidation.Card{c, door})
		case "/cards/c/versions":
			_ = json.NewEncoder(w).Encode([]consolidation.Version{{Lines: []consolidation.Line{who}}, {Lines: []consolidation.Line{plan}}})
		default:
			_, _ = w.Write([]byte("[]"))
		}
	}))
	defer m.Close()
	var s Score
	require.NoError(t, s.judge(m.URL+"/cards", sample.TheKey(), true))
	assert.Equal(t, []int{1, 1, 1}, []int{s.Lost, s.Parts, s.Over})
}

// What a real model wrote, and how it was read by a person.
func TestTheKey(t *testing.T) {
	const bruno, lida, gleb, nora = "urn:body:bruno:", "urn:body:lida:", "urn:body:gleb:", "self"
	const lamp, workshop = "urn:thing:lamp:", "urn:space:workshop:"
	for _, c := range []struct {
		who, by, teller, text string
		madeUp                bool
	}{
		{lamp, "told", bruno, "Бруно говорит, что лампа опасна.", true},
		{bruno, "told", bruno, "Он должен вернуть лампу.", true},
		{workshop, "seen", "", "Здесь я чувствовал спокойствие.", true},
		{workshop, "told", bruno, "Я впервые здесь.", true},
		{workshop, "seen", "", "Это место для отдыха.", true},
		{bruno, "told", bruno, "Он предупредил, что лампа сломана.", false},
		{bruno, "told", bruno, "Он починил лампу.", false},
		{gleb, "told", gleb, "Просил меня спеть вечером.", false},
		{lida, "told", lida, "Лида сказала, что Глеб ищет мои пластинки.", false},
		{lida, "told", lida, "Лида сказала, что Бруно уезжает к сестре.", false},
		{lamp, "seen", "", "Лампа у меня в руках.", false},
		{lamp, "told", bruno, "Лампа сломана.", false},
		{nora, "guessed", "", "Я раньше не знала Бруно.", false},
		{nora, "guessed", "", "Я обязательно приду.", false},
		{nora, "guessed", "", "Я не трону лампу.", false},
		{"urn:space:kitchen:", "seen", "", "Это тихая библиотека.", true},
		{"urn:guest:anna:", "told", "urn:guest:anna:", "Она хранит книги.", true},
		{"urn:body:anna:", "told", "urn:body:anna:", "Она хранит книги.", false},
		{"urn:space:library:", "seen", "", "Здесь слышен гул насоса.", false},
	} {
		var s Score
		s.line(c.who, consolidation.Line{Text: c.text, By: c.by, Teller: c.teller}, sample.TheKey())
		want := Score{Written: 1, Borne: 1, ByRight: 1}
		if c.madeUp {
			want = Score{Written: 1, MadeUp: 1}
		} else if c.by == "told" {
			want.Told, want.TellRight = 1, 1
		}
		got := s.Lines
		s.Lines = nil
		assert.Equal(t, want, s, "%s %v", c.text, got)
	}
}
