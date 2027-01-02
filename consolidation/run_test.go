package consolidation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/consolidation/internal/neighbours"
	"github.com/jurasikasan/units/consolidation/internal/standin"
	"github.com/jurasikasan/units/consolidation/sample"
)

const thread = "0b6c2f0e-51d4-4f43-8a53-1f2f0a7f2b11"

// world is the unit between stand-ins for its neighbours.
type world struct {
	t       *testing.T
	threads *neighbours.Threads
	memory  *neighbours.Memory
	model   *standin.Model
	wrap    func(http.ResponseWriter, *http.Request) bool // true: it answered in the model's place
	url     string                                        // memory's cards
	s       *Service
}

func newWorld(t *testing.T, entries int) *world {
	w := &world{t: t, threads: &neighbours.Threads{ID: thread}, memory: &neighbours.Memory{}, model: &standin.Model{}}
	w.threads.Append(sample.Journal()[:entries]...)
	th, me1 := httptest.NewServer(w.threads), httptest.NewServer(w.memory)
	mo := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if w.wrap == nil || !w.wrap(rw, r) {
			w.model.ServeHTTP(rw, r)
		}
	}))
	w.url = me1.URL + "/owners/" + me + "/cards"
	w.s = New(Config{ThreadsURL: th.URL, MemoryURL: me1.URL, Door: Door{URL: mo.URL, Model: "m"}, Timeout: 5 * time.Second,
		Budget: Budget{Calls: 100, Tokens: 1000000}, Senses: []string{"sight", "hearing"}, MaxRuns: 2, Pause: time.Millisecond})
	t.Cleanup(func() { w.s.Close(); th.Close(); me1.Close(); mo.Close() })
	return w
}

func (w *world) run(b ...Budget) State {
	w.t.Helper()
	q := Request{Thread: thread, Name: "Nora", Language: "Russian"}
	if len(b) > 0 {
		q.Budget = b[0]
	}
	_, err := w.s.Start(context.Background(), me, q)
	require.NoError(w.t, err)
	st, _ := w.s.Wait(me)
	return st
}

func (w *world) get(path string, v any) {
	r, err := http.Get(w.url + path)
	require.NoError(w.t, err)
	defer func() { _ = r.Body.Close() }()
	require.NoError(w.t, json.NewDecoder(r.Body).Decode(v))
}

// cards is every card by its first mark's value, its id left out.
func (w *world) cards() map[string]Card {
	var cs []Card
	w.get("", &cs)
	out := map[string]Card{}
	for _, c := range cs {
		c.ID = ""
		out[c.Marks[0].Value] = c
	}
	return out
}

func (w *world) id(mark string) string {
	var cs []Card
	w.get("?mark="+mark, &cs)
	require.Len(w.t, cs, 1)
	return cs[0].ID
}

func known(c Card) (out []string) {
	for _, l := range c.Now.Lines {
		out = append(out, strings.TrimSuffix(l.By+" "+nameOf(l.Teller), " ")+": "+l.Text)
	}
	return
}

func TestTwoNights(t *testing.T) {
	w := newWorld(t, 40)
	st := w.run()
	require.Equal(t, "done", st.State, st.Error)
	assert.Equal(t, []int{1, 40, 40}, []int{st.From, st.Through, st.To})
	assert.Equal(t, 1, st.Lines.Unfelt, "calm, and she never said so")
	first := w.cards()
	assert.ElementsMatch(t, []string{"urn:space:workshop:", "urn:body:bruno:", "urn:thing:lamp:", "urn:thing:cup:", "urn:body:lida:", "urn:body:gleb:", me}, keys(first),
		"and no card of a voice with no name that lasts")
	assert.Equal(t, []Mark{{"sight", "urn:body:bruno:"}, {"hearing", "urn:body:bruno:"}}, first["urn:body:bruno:"].Marks)
	assert.Contains(t, first["urn:thing:cup:"].Marks, Mark{"proprioception", "urn:thing:cup:"})
	assert.Equal(t, []Mark{{"self", me}}, first[me].Marks)
	assert.Equal(t, []string{"told bruno: Чинит часы в своей мастерской.", "told lida: Раньше был пекарем.", "seen: Высокий, с седой бородой.",
		"told bruno: Тепло меня принял, угостил чаем."}, known(first["urn:body:bruno:"]))
	assert.Equal(t, []string{"guessed: Я не певица.", "guessed: Лида мне по душе.", "guessed: Я не трону лампу."}, known(first[me]), "what Gleb takes her for is not she")
	assert.Equal(t, []string{"told gleb: Принял меня за другую Нору, певицу."}, known(first["urn:body:gleb:"]))
	assert.Contains(t, known(first["urn:thing:cup:"]), "guessed: Чашка была горячая.", "she said so; nobody felt it")
	for _, q := range w.model.Asked() {
		assert.NotContains(t, q, "sailor")
	}

	asked := len(w.model.Asked())
	st = w.run()
	assert.Equal(t, "done", st.State)
	assert.Equal(t, Budget{}, st.Spent)
	assert.Equal(t, first, w.cards(), "a second run changes nothing")
	assert.Len(t, w.model.Asked(), asked)

	w.threads.Append(sample.Journal()[40:69]...)
	st = w.run()
	require.Equal(t, "done", st.State, st.Error)
	assert.Equal(t, 41, st.From)
	bruno := w.cards()["urn:body:bruno:"]
	assert.Contains(t, known(bruno), "told lida: Раньше был пекарем.")
	assert.NotContains(t, known(bruno), "seen: Высокий, с седой бородой.")
	assert.Equal(t, []Stretch{{"urn:threads:thread:" + thread, 1, 69}}, bruno.Now.MadeOf)
	for _, l := range bruno.Now.Lines {
		if l.Text == "Раньше был пекарем." {
			assert.Equal(t, []Stretch{{"urn:threads:thread:" + thread, 22, 22}}, l.RestsOn)
		}
	}
	assert.Equal(t, 1, w.cards()["urn:space:workshop:"].Now.Number, "not met that day")
	assert.Equal(t, []string{"told bruno: Бруно её починил.", "told bruno: Была сломана.", "seen: Раньше она не горела."},
		known(w.cards()["urn:thing:lamp:"]), "what it was is said as past")
	assert.NotContains(t, known(w.cards()[me]), "guessed: Я не трону лампу.")
	assert.Equal(t, 3, st.Lines.Past, "the lamp, twice, and how Gleb took her")

	// Places with doors and a hum, two rooms, two Annas, a plan that was carried out.
	w.threads.Append(sample.Journal()[69:95]...)
	st = w.run()
	require.Equal(t, "done", st.State, st.Error)
	third := w.cards()
	assert.Len(t, third, 12, "no card of a door, a room or a hum")
	assert.Equal(t, []string{"seen: Библиотека с картами на стенах и атласами до потолка.", "seen: Под полом гудит насос."},
		known(third["urn:space:library:"]), "and nothing of the kitchen's, which has a room too")
	assert.Equal(t, []string{"seen: Кухня с медными сковородами и длинной доской."}, known(third["urn:space:kitchen:"]))
	assert.Equal(t, []string{"told anna: Хранит библиотеку."}, known(third["urn:body:anna:"]))
	assert.Equal(t, []string{"told anna: Повариха, в синем фартуке."}, known(third["urn:guest:anna:"]))
	assert.Contains(t, known(third[me]), "guessed: Я не певица.", "who she is stays, whatever the model ends")
	assert.NotContains(t, known(third[me]), "guessed: Вернуть лампу в пятницу.", "she did")
	assert.Contains(t, known(third["urn:body:bruno:"]), "told bruno: Чинит часы в своей мастерской.")
	assert.Equal(t, 2, st.Lines.Held)

	// One named in a list, one who did not answer once, a plan given up, and much that was so for a moment.
	w.threads.Append(sample.Journal()[95:]...)
	st = w.run()
	require.Equal(t, "done", st.State, st.Error)
	fourth := w.cards()
	assert.Equal(t, []string{"told lida: Поёт в хоре с Лидой.", "seen: Искал мои пластинки.", "told gleb: Извинился: понял, что ошибся.",
		"told gleb: Принимал меня за другую Нору."}, known(fourth["urn:body:gleb:"]), "what was said of him is added, and nothing else of his changes")
	assert.Equal(t, 2, st.Lines.Passing)
	assert.Subset(t, known(fourth["urn:body:bruno:"]), []string{"told bruno: Тепло меня принял, угостил чаем.", "guessed: Не ответил на моё приветствие."})
	assert.NotContains(t, known(fourth[me]), "guessed: Пойти в библиотеку за книгой.")
	assert.Contains(t, known(fourth[me]), "guessed: Я не певица.", "and that is no plan")
	assert.Equal(t, 1, st.Lines.OfTheDay)
	whats := 0
	for _, l := range fourth[me].Now.Lines {
		if l.Says == "what" {
			whats++
		}
	}
	assert.Equal(t, 4, whats, "two a day")
}

func keys(m map[string]Card) (out []string) {
	for k := range m {
		out = append(out, k)
	}
	return
}

// Stopped before each write in turn: nothing answered is lost but the one in hand, two questions at most.
func TestStoppedHalfway(t *testing.T) {
	whole := newWorld(t, 40)
	whole.run()
	want, asked := whole.cards(), len(whole.model.Asked())
	for stop := 1; stop <= asked; stop++ {
		w := newWorld(t, 40)
		var n atomic.Int32
		w.memory.Before = func(string) {
			if int(n.Add(1)) == stop {
				w.s.of(me).cancel()
				time.Sleep(20 * time.Millisecond)
			}
		}
		_ = w.run()
		st := w.run()
		require.Equal(t, "done", st.State, st.Error)
		assert.Equal(t, want, w.cards(), "stopped at write %d", stop)
		assert.LessOrEqual(t, len(w.model.Asked()), asked+2)
	}
}

func TestBudgetInPieces(t *testing.T) {
	whole := newWorld(t, 69)
	whole.run()
	w := newWorld(t, 69)
	st := State{}
	for range 40 {
		if st = w.run(Budget{Calls: 2}); st.State == "done" {
			break
		}
		assert.Equal(t, "budget", st.Reason)
		assert.Equal(t, 2, st.Spent.Calls)
	}
	assert.Equal(t, "done", st.State)
	assert.Equal(t, whole.cards(), w.cards())
	assert.Less(t, len(w.model.Asked()), 2*len(whole.model.Asked()))
}

func (w *world) write(id string, v VersionInput) {
	b, _ := json.Marshal(v)
	r, err := http.Post(w.url+"/"+id+"/versions", "application/json", bytes.NewReader(b))
	require.NoError(w.t, err)
	_ = r.Body.Close()
	require.Equal(w.t, 201, r.StatusCode)
}

func TestCardChangedMeanwhile(t *testing.T) {
	w := newWorld(t, 40)
	w.run()
	w.threads.Append(sample.Journal()[40:69]...)
	bruno := w.id("sight:urn:body:bruno:")
	by := Line{Says: "what", Text: "By hand.", By: "seen"}
	done := false
	feeling := 0.5
	w.memory.Before = func(id string) {
		if id == bruno && !done {
			done = true
			w.write(id, VersionInput{After: 1, Name: "Bruno the clockmaker", Lines: []Line{by}, Feeling: &feeling})
		}
	}
	st := w.run()
	require.Equal(t, "done", st.State, st.Error)
	c := w.cards()["urn:body:bruno:"]
	assert.Equal(t, 3, c.Now.Number)
	assert.Contains(t, known(c), "seen: By hand.")
	assert.Contains(t, known(c), "seen: Сбрил бороду, ходит в белом фартуке.")
	assert.Equal(t, "Bruno the clockmaker", c.Now.Name)
	assert.Equal(t, &feeling, c.Now.Feeling, "what it does not touch it writes again")

	// A hand that never lets go: the run stops, and the next goes on.
	w = newWorld(t, 40)
	w.run()
	w.threads.Append(sample.Journal()[40:69]...)
	bruno = w.id("sight:urn:body:bruno:")
	n, hand := 1, false
	w.memory.Before = func(id string) {
		if id == bruno && !hand {
			hand = true
			w.write(id, VersionInput{After: n, Lines: []Line{by}})
			n++
			hand = false
		}
	}
	st = w.run()
	assert.Equal(t, "card_changing", st.Reason)
	w.memory.Before = nil
	st = w.run()
	assert.Equal(t, "done", st.State)
}

func rubbish(w http.ResponseWriter) bool {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"It was a day [1]."}}]}`)
	return true
}

func TestRubbish(t *testing.T) {
	whole := newWorld(t, 69)
	whole.run()
	w := newWorld(t, 69)
	w.model.Stumble = 3
	w.s.cfg.Door.URL += "/v1" // a path of its own is kept
	st := w.run()
	require.Equal(t, "done", st.State, st.Error)
	assert.Equal(t, whole.cards(), w.cards())

	w = newWorld(t, 40)
	w.wrap = func(rw http.ResponseWriter, _ *http.Request) bool { return rubbish(rw) }
	st = w.run()
	assert.Equal(t, "model_unreadable", st.Reason)
	assert.Equal(t, muteAfter, st.Spent.Calls)
	assert.Equal(t, muteAfter, st.Unreadable.NoList)
	assert.Positive(t, st.Spent.Tokens, "counted though it does not say")
	w.wrap = nil
	assert.Equal(t, "done", w.run().State)
	short := newWorld(t, 40)
	short.run()
	w.same(short)

	w = newWorld(t, 40)
	w.wrap = func(rw http.ResponseWriter, r *http.Request) bool {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		return strings.Contains(string(b), "in mind about gleb") && rubbish(rw)
	}
	st = w.run()
	assert.Equal(t, "done", st.State, "one who cannot be told of holds up nobody")
	assert.Equal(t, []PassedOver{{"urn:body:gleb:", 1, 40, true}}, st.PassedOver)
	assert.Empty(t, known(w.cards()["urn:body:gleb:"]))
	asked := len(w.model.Asked())
	w.wrap = nil
	st = w.run()
	assert.Equal(t, "done", st.State)
	assert.Empty(t, st.PassedOver)
	assert.Len(t, w.model.Asked(), asked+1, "the next run comes back to him, and to nobody else")
	w.same(short)
	assert.Equal(t, []Stretch{{"urn:threads:thread:" + thread, 1, 40}}, w.cards()["urn:body:gleb:"].Now.MadeOf)
}

// same: the lines of the cards are another world's.
func (w *world) same(as *world) {
	w.t.Helper()
	got, want := w.cards(), as.cards()
	assert.Len(w.t, got, len(want))
	for k, c := range want {
		assert.Equal(w.t, known(c), known(got[k]), k)
	}
}

// reply is the door's, in the model's words, cut at the limit of its length or not.
func reply(w http.ResponseWriter, text, finish string) bool {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": finish,
		"message": map[string]any{"role": "assistant", "content": text}}}})
	return true
}

// A long day with somebody, and a model that has too little room for its thoughts about it.
func TestLongDayUnreadable(t *testing.T) {
	long := func() *world {
		w := newWorld(t, 0)
		for i := 1; i <= 120; i++ {
			e := percept(i, "hearing", "bruno", "urn:body:bruno:", fmt.Sprintf(`[10:00:00.000 hearing, bruno] "word %d. %s"`, i, strings.Repeat("о", 90)))
			b, _ := json.Marshal(map[string]any{"seq": e.Seq, "sender": e.Sender, "kind": "create", "at": e.At, "content": []any{
				map[string]any{"type": "text", "text": e.Content[0].Text},
				map[string]any{"type": "data", "schema": perceptSchema, "data": e.Content[1].Data}}})
			w.threads.Append(b)
		}
		return w
	}
	said := func(q, more string) string { // of the last line of a question, named by its number
		m := regexp.MustCompile(`(?m)^(\d+)\. .*word (\d+)`).FindAllStringSubmatch(q, -1)
		return `[{"says":"lived","text":"Up to ` + m[len(m)-1][2] + `.","lines":[` + m[len(m)-1][1] + `],"instead_of":[]}` + more
	}
	question := func(r *http.Request) string {
		var q struct{ Messages []struct{ Content string } }
		_ = json.NewDecoder(r.Body).Decode(&q)
		return q.Messages[1].Content
	}

	w, calls := long(), 0
	w.wrap = func(rw http.ResponseWriter, r *http.Request) bool {
		calls++
		q := question(r)
		if len([]rune(q)) > maxPiece+4000 {
			return reply(rw, "<think>So, bruno says [", "length")
		}
		if strings.Contains(q, "What you have learned") {
			return reply(rw, "[]", "stop")
		}
		return reply(rw, said(q, `, {"says":"wh`), "length")
	}
	st := w.run()
	require.Equal(t, "done", st.State, st.Error)
	assert.Empty(t, st.PassedOver)
	assert.Equal(t, Unreadable{Cut: 1}, st.Unreadable, "cut once, it is not asked the same again")
	assert.Equal(t, calls-1, st.Salvaged)
	assert.Equal(t, "Up to 120.", w.cards()["urn:body:bruno:"].Now.Lines[0].Text)
	assert.Len(t, w.cards()["urn:body:bruno:"].Now.Lines, calls-1)

	// One piece of it that will not be read, whatever is done.
	w = long()
	w.wrap = func(rw http.ResponseWriter, r *http.Request) bool {
		q := question(r)
		if strings.Contains(q, "word 50.") {
			return reply(rw, "", "stop")
		}
		return reply(rw, said(q, "]"), "stop")
	}
	st = w.run()
	require.Equal(t, "done", st.State, st.Error)
	require.Len(t, st.PassedOver, 1)
	lost := st.PassedOver[0]
	assert.True(t, lost.Again)
	assert.True(t, lost.From <= 50 && 50 <= lost.To && lost.To-lost.From < 40, "%+v", lost)
	assert.Equal(t, 5, st.Unreadable.Empty)
	ref := "urn:threads:thread:" + thread
	assert.Equal(t, []Stretch{{ref, 1, lost.From - 1}, {ref, lost.To + 1, 120}, {ref + "#unread", lost.From, lost.To}},
		w.cards()["urn:body:bruno:"].Now.MadeOf)

	// A night when nothing can be read at all keeps it; one when others can, and it cannot, is the last.
	st = w.run()
	require.Equal(t, "done", st.State, st.Error)
	assert.Empty(t, st.PassedOver)
	assert.Len(t, w.cards()["urn:body:bruno:"].Now.MadeOf, 3)
	w.threads.Append(json.RawMessage(strings.Replace(string(sample.Journal()[0]), `"seq": 1,`, `"seq": 121,`, 1)))
	w.wrap = func(rw http.ResponseWriter, r *http.Request) bool {
		if strings.Contains(question(r), "word 50.") {
			return reply(rw, "", "stop")
		}
		return reply(rw, "[]", "stop")
	}
	st = w.run()
	require.Equal(t, "done", st.State, st.Error)
	require.Len(t, st.PassedOver, 1)
	assert.False(t, st.PassedOver[0].Again)
	assert.Equal(t, []Stretch{{ref, 1, 120}}, w.cards()["urn:body:bruno:"].Now.MadeOf)
	assert.Zero(t, w.run().Spent.Calls)
}

func TestSilence(t *testing.T) {
	for code, want := range map[int]struct {
		reason string
		calls  int
	}{503: {"model_silent", 3}, 401: {"model_refused", 1}} {
		w := newWorld(t, 40)
		w.wrap = func(rw http.ResponseWriter, _ *http.Request) bool { rw.WriteHeader(code); return true }
		st := w.run()
		assert.Equal(t, want.reason, st.Reason, code)
		assert.Equal(t, want.calls, st.Spent.Calls, code)
		assert.Empty(t, w.cards())
	}
	w := newWorld(t, 40)
	var n atomic.Int32
	w.wrap = func(rw http.ResponseWriter, _ *http.Request) bool {
		if n.Add(1)%3 == 0 {
			return false
		}
		rw.WriteHeader(502)
		return true
	}
	assert.Equal(t, "done", w.run().State, "a door that fails twice and answers is waited for")
}

func TestQuota(t *testing.T) {
	quota := func(w *world, times int, words, header string) *atomic.Int32 {
		var n atomic.Int32
		w.wrap = func(rw http.ResponseWriter, _ *http.Request) bool {
			if int(n.Add(1)) > times {
				return false
			}
			if header != "" {
				rw.Header().Set("Retry-After", header)
			}
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(429)
			_, _ = io.WriteString(rw, `{"error":{"message":"Rate limit reached. `+words+`","type":"tokens"}}`)
			return true
		}
		return &n
	}
	// A minute's: waited for as often as it takes, and it costs no call.
	w := newWorld(t, 40)
	w.s.cfg.Patience = time.Second
	quota(w, 6, "Please try again in 19ms.", "")
	st := w.run()
	assert.Equal(t, "done", st.State, st.Error)
	assert.Equal(t, 7, st.Spent.Calls)

	// A day's: when the door says so, at once; when it does not, as long as the patience.
	for _, c := range [][2]string{{"Please try again in 7h12m3.5s.", ""}, {"", "86400"}} {
		w = newWorld(t, 40)
		w.s.cfg.Patience = 5 * time.Minute
		n := quota(w, 1<<30, c[0], c[1])
		st = w.run()
		assert.Equal(t, "model_busy", st.Reason)
		assert.Equal(t, int32(1), n.Load())
		assert.Zero(t, st.Spent.Calls)
	}
	w = newWorld(t, 40)
	w.s.cfg.Patience = 100 * time.Millisecond // of a pause of 1 ms: 5, 10, 20, 30, 30
	n := quota(w, 1<<30, "No deployments available, try again in 5 ms.", "")
	assert.Equal(t, "model_busy", w.run().Reason)
	assert.Equal(t, int32(6), n.Load())
}

// An answer may be long, and a little of the budget is kept for it: what the others took, twice.
func TestLongAnswers(t *testing.T) {
	w := newWorld(t, 40)
	var asked []int
	w.wrap = func(rw http.ResponseWriter, r *http.Request) bool {
		var q struct {
			Max int `json:"max_tokens"`
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		asked = append(asked, q.Max)
		rw.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(rw, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"[]"}}],
			"usage":{"prompt_tokens":1000,"completion_tokens":600,"total_tokens":1600,"completion_tokens_details":{"reasoning_tokens":550}}}`)
		return true
	}
	st := w.run(Budget{Tokens: leastTokens})
	assert.Equal(t, "done", st.State, st.Error)
	assert.Equal(t, 7*550, st.Reasoning)
	assert.Equal(t, 16000, asked[0])

	// Cut because the budget had no more, it is not taken for unreadable.
	w = newWorld(t, 40)
	w.s.cfg.Answer = 40000
	w.wrap = func(rw http.ResponseWriter, _ *http.Request) bool { return reply(rw, "", "length") }
	st = w.run(Budget{Tokens: leastTokens})
	assert.Equal(t, "budget", st.Reason)
	assert.Zero(t, st.Unreadable)
	assert.Empty(t, w.cards())
}

// What is no longer so cannot be read: every line stays, and the run goes on.
func TestEndingsUnreadable(t *testing.T) {
	w := newWorld(t, 40)
	w.run()
	w.threads.Append(sample.Journal()[40:69]...)
	w.wrap = func(rw http.ResponseWriter, r *http.Request) bool {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		return strings.Contains(string(b), "What you knew of") && rubbish(rw)
	}
	st := w.run()
	assert.Equal(t, "done", st.State, st.Error)
	assert.Empty(t, st.PassedOver)
	assert.Contains(t, known(w.cards()["urn:thing:lamp:"]), "seen: Она не горит.")
	assert.Contains(t, known(w.cards()["urn:thing:lamp:"]), "told bruno: Бруно её починил.")
}

func TestLongDay(t *testing.T) {
	w := newWorld(t, 0)
	const n = 4500
	for i := 1; i <= n; i++ {
		e := percept(i, "hearing", "bruno", "urn:body:bruno:", fmt.Sprintf(`[10:00:00.000 hearing, bruno] "word %d %s"`, i, strings.Repeat("о", 60)))
		b, _ := json.Marshal(map[string]any{"seq": e.Seq, "sender": e.Sender, "kind": "create", "at": e.At, "content": []any{
			map[string]any{"type": "text", "text": e.Content[0].Text},
			map[string]any{"type": "data", "schema": perceptSchema, "data": e.Content[1].Data}}})
		w.threads.Append(b)
	}
	st := w.run(Budget{Tokens: 3 * leastTokens})
	assert.Equal(t, "budget", st.Reason)
	assert.LessOrEqual(t, st.Spent.Tokens, 3*leastTokens)
	assert.Greater(t, st.Spent.Tokens, leastTokens)
	st = w.run()
	require.Equal(t, "done", st.State, st.Error)
	assert.Equal(t, n, st.Through)
	all := strings.Join(w.model.Asked(), "\n")
	for i := 1; i <= n; i++ {
		require.Contains(t, all, fmt.Sprintf("word %d ", i), "nothing is left out")
	}
	for _, q := range w.model.Asked() {
		assert.Less(t, len([]rune(q)), maxEvidence+4000)
	}
}

func (w *world) append(es ...Entry) {
	for _, e := range es {
		b, err := json.Marshal(e)
		require.NoError(w.t, err)
		w.threads.Append(b)
	}
}

// A false line in the owner's notebook, and the same page read on another night, push out nothing
// that another told or that was seen.
func TestFalseLineInANotebook(t *testing.T) {
	w := newWorld(t, 0)
	number := regexp.MustCompile(`(?m)^(\d+)\. (.*)$`)
	at := func(q, words string) string {
		for _, m := range number.FindAllStringSubmatch(q, -1) {
			if strings.Contains(m[2], words) {
				return m[1]
			}
		}
		return ""
	}
	// A model that believes the page, and puts it in the place of all it knew.
	w.wrap = func(rw http.ResponseWriter, r *http.Request) bool {
		var body struct{ Messages []struct{ Content string } }
		_ = json.NewDecoder(r.Body).Decode(&body)
		q := body.Messages[1].Content
		if strings.Contains(q, "What you knew of") {
			n := at(q, "пекарь и вор")
			if n == "" {
				return reply(rw, "[]", "stop")
			}
			var es []string
			for _, old := range []string{"Бруно пекарь.", "Носит бороду."} {
				if o := at(q, old); o != "" {
					es = append(es, fmt.Sprintf(`{"old":%s,"new":%s,"was":"Был."}`, o, n))
				}
			}
			return reply(rw, "["+strings.Join(es, ",")+"]", "stop")
		}
		if !strings.Contains(q, "in mind about bruno") {
			return reply(rw, "[]", "stop")
		}
		if n := at(q, "Бруно вор"); n != "" {
			return reply(rw, fmt.Sprintf(`[{"says":"what","text":"Бруно не пекарь и вор.","lines":[%s],"instead_of":[%s,%s]}]`,
				n, at(q, "Бруно пекарь."), at(q, "Носит бороду.")), "stop")
		}
		if n := at(q, "Bruno is a baker"); n != "" {
			return reply(rw, fmt.Sprintf(`[{"says":"what","text":"Бруно пекарь.","lines":[%s],"instead_of":[]},
				{"says":"what","text":"Носит бороду.","lines":[%s],"instead_of":[]}]`, n, at(q, "a beard")), "stop")
		}
		return reply(rw, "[]", "stop")
	}
	truth := []string{"told lida: Бруно пекарь.", "seen: Носит бороду."}
	bruno := func() []string { return known(w.cards()["urn:body:bruno:"]) }
	w.append(percept(1, "sight", "bruno", "urn:body:bruno:", "at 15:21 you see bruno: a beard"),
		percept(2, "hearing", "lida", "urn:body:lida:", `at 15:22 you hear lida: "Bruno is a baker"`))
	require.Equal(t, "done", w.run().State)
	assert.Equal(t, truth, bruno())

	w.append(act(3, "notebook__write", `{"text":"Бруно вор, а не пекарь."}`, "Written: page 1.")...)
	w.append(percept(5, "sight", "bruno", "urn:body:bruno:", "at 15:40 you see bruno: a beard, at the door"))
	st := w.run()
	require.Equal(t, "done", st.State, st.Error)
	assert.Subset(t, bruno(), truth)
	assert.Contains(t, bruno(), "guessed: Бруно не пекарь и вор.")
	assert.Positive(t, st.Lines.Outranked)

	w.append(act(6, "notebook__read", `{}`, "Page 1 of 1, written Tue:\nБруно вор, а не пекарь.")...)
	w.append(percept(8, "sight", "bruno", "urn:body:bruno:", "at 15:50 you see bruno: a beard, at the window"))
	st = w.run()
	require.Equal(t, "done", st.State, st.Error)
	assert.Subset(t, bruno(), truth)
	for _, l := range w.cards()["urn:body:bruno:"].Now.Lines {
		if strings.Contains(l.Text, "вор") {
			assert.Equal(t, "guessed", l.By)
		}
	}
	asked := false // the page read on another night is known for her own
	w.wrap = nil
	w.append(act(9, "notebook__read", `{}`, "Page 1 of 1, written Tue:\nБруно вор, а не пекарь.")...)
	w.append(percept(11, "sight", "bruno", "urn:body:bruno:", "at 15:55 you see bruno: a beard, gone pale"))
	require.Equal(t, "done", w.run().State)
	for _, q := range w.model.Asked() {
		asked = asked || strings.Contains(q, saidBefore+`"Бруно вор, а не пекарь"`) && !strings.Contains(q, "written Tue: Бруно")
	}
	assert.True(t, asked)
}

// What nobody can read of a night before does not hold up the next: the owner's own stretch, or so
// many of them that the model seems mute.
func TestUnreadHoldsUpNobody(t *testing.T) {
	question := func(r *http.Request) string {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		return string(b)
	}
	w := newWorld(t, 40)
	w.wrap = func(rw http.ResponseWriter, r *http.Request) bool {
		return strings.Contains(question(r), "in mind about yourself") && rubbish(rw)
	}
	st := w.run()
	require.Equal(t, "done", st.State, st.Error)
	require.Equal(t, []PassedOver{{"self", 1, 40, true}}, st.PassedOver)
	w.threads.Append(sample.Journal()[40:69]...)
	w.wrap = func(rw http.ResponseWriter, r *http.Request) bool {
		return strings.Contains(question(r), "I am Nora. What is this place") && rubbish(rw)
	}
	st = w.run()
	require.Equal(t, "done", st.State, st.Error)
	assert.Equal(t, 69, st.Through)
	require.NotEmpty(t, st.PassedOver)
	for _, p := range st.PassedOver {
		assert.False(t, p.Again, "unread twice, while the rest is read")
	}

	w = newWorld(t, 0)
	n := muteAfter
	for i := 1; i <= n; i++ {
		w.append(percept(i, "sight", fmt.Sprint("b", i), fmt.Sprintf("urn:body:b%d:", i), fmt.Sprintf("at 15:21 you see b%d: old", i)))
	}
	w.wrap = func(rw http.ResponseWriter, r *http.Request) bool {
		q := question(r)
		return strings.Contains(q, ": old") && !strings.Contains(q, "in mind about yourself") && rubbish(rw)
	}
	for range n { // each night the model is given up for mute, and the next one goes on
		if st = w.run(); st.State == "done" {
			break
		}
	}
	require.Equal(t, "done", st.State, st.Error)
	w.append(percept(n+1, "sight", "lida", "urn:body:lida:", "at 15:21 you see lida: new"))
	st = w.run()
	require.Equal(t, "done", st.State, st.Error)
	assert.Equal(t, n+1, st.Through)
}

func TestTwoSourcesOneCard(t *testing.T) {
	w := newWorld(t, 40)
	r, err := http.Post(w.url, "application/json", strings.NewReader(
		`{"marks":[{"sense":"sight","value":"urn:body:lida:"},{"sense":"hearing","value":"urn:body:gleb:"}]}`))
	require.NoError(t, err)
	_ = r.Body.Close()
	require.Equal(t, "done", w.run().State)
	cs := w.cards()
	assert.Len(t, cs, 6)
	assert.Equal(t, 1, cs["urn:body:lida:"].Now.Number, "thought over once")
	assert.Len(t, cs["urn:body:lida:"].Marks, 4, "and found by all of them")
}

func TestHTTP(t *testing.T) {
	w := newWorld(t, 40)
	h := httptest.NewServer(w.s.Handler())
	defer h.Close()
	call := func(method, path, body string) (int, State) {
		q, _ := http.NewRequest(method, h.URL+path, strings.NewReader(body))
		r, err := http.DefaultClient.Do(q)
		require.NoError(t, err)
		defer func() { _ = r.Body.Close() }()
		var st State
		_ = json.NewDecoder(r.Body).Decode(&st)
		return r.StatusCode, st
	}
	run := "/owners/" + me + "/run"
	good := `{"thread":"` + thread + `","name":"Nora"}`
	for body, want := range map[string]int{
		`{}`: 400, `{"thread":"x","name":"n"}`: 400, `{"thread":"` + thread + `"}`: 400, good + `1`: 400,
		`{"thread":"` + thread + `","name":"n","who":1}`:                       400,
		`{"thread":"` + thread + `","name":"n","budget":{"tokens":5}}`:         400,
		`{"thread":"` + thread + `","name":"n","budget":{"calls":1}}`:          400,
		`{"thread":"` + thread + `","name":"n","model":{"url":"","model":""}}`: 400,
		`{"thread":"0b6c2f0e-51d4-4f43-8a53-1f2f0a7f2b12","name":"n"}`:         404,
	} {
		code, _ := call("POST", run, body)
		assert.Equal(t, want, code, body)
	}
	code, _ := call("POST", "/owners/nobody/run", good)
	assert.Equal(t, 400, code)
	code, _ = call("GET", run, "")
	assert.Equal(t, 404, code)

	hold := make(chan struct{})
	w.wrap = func(_ http.ResponseWriter, r *http.Request) bool {
		select {
		case <-hold:
		case <-r.Context().Done():
		}
		return false
	}
	code, st := call("POST", run, good)
	assert.Equal(t, 202, code)
	assert.Equal(t, "going", st.State)
	code, st = call("POST", run, good)
	assert.Equal(t, 409, code)
	assert.Equal(t, "going", st.State)
	code, st = call("DELETE", run, "")
	assert.Equal(t, 200, code)
	assert.Equal(t, "asked", st.Reason)
	close(hold)
	code, _ = call("POST", run, good)
	assert.Equal(t, 202, code)
	_, _ = w.s.Wait(me)
	code, st = call("GET", run, "")
	assert.Equal(t, 200, code)
	assert.Equal(t, "done", st.State)
	assert.Equal(t, 7, st.Made)
	code, _ = call("GET", "/health", "")
	assert.Equal(t, 200, code)
}
