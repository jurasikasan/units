package mouth

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pieces cuts s into pieces of n runes, as a model's stream would bring it.
func pieces(s string, n int) []string {
	r := []rune(s)
	var out []string
	for i := 0; i < len(r); i += n {
		out = append(out, string(r[i:min(i+n, len(r))]))
	}
	return out
}

// markers records the sentences that started, in order.
type markers struct {
	mu  sync.Mutex
	all []string
	ch  chan string
}

func newMarkers() *markers { return &markers{ch: make(chan string, 16)} }

func (k *markers) add(m Marker) {
	k.mu.Lock()
	k.all = append(k.all, m.Text)
	k.mu.Unlock()
	k.ch <- m.Text
}

func (k *markers) next(t *testing.T) string {
	t.Helper()
	select {
	case s := <-k.ch:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("no marker")
		return ""
	}
}

func noPlayed(t *testing.T, l *playedLog, d time.Duration) {
	t.Helper()
	select {
	case p := <-l.ch:
		t.Fatalf("played too early: %+v", p)
	case <-time.After(d):
	}
}

// Text fed in 5-rune pieces: the first sentence starts playing as soon as it
// is complete, before the utterance is closed; each sentence plays once, in
// order; one Played, at the close, with spoken over all of it.
func TestGrowing_FirstSentencePlaysBeforeTheClose(t *testing.T) {
	fast(t)
	log, marks := newLog(), newMarkers()
	m := New(&fakeTTS{}, &stampedSink{}, log.add)
	m.OnMarker(marks.add)
	defer m.Close()

	ps := pieces(text, 5)
	id, err := m.SpeakWith(Request{Text: ps[0], Voice: "v", More: true})
	require.NoError(t, err)
	for _, p := range ps[1:] {
		require.NoError(t, m.Append(id, p, true))
		time.Sleep(time.Millisecond)
	}

	// All of the text is in, the utterance still open: the first sentence
	// plays; the second ends at the end of the text so far, so it waits.
	assert.Equal(t, "Добрый день.", marks.next(t))
	noPlayed(t, log, 100*time.Millisecond)

	require.NoError(t, m.Append(id, "", false))
	assert.Equal(t, "Ваш заказ готов к выдаче.", marks.next(t))
	assert.Equal(t, Played{RequestID: id, Spoken: text, Cause: CauseNormal, Models: []string{"fake", "fake"}}, log.next(t))
	assert.Equal(t, []string{"Добрый день.", "Ваш заказ готов к выдаче."}, marks.all)
}

// A tail with no sentence end plays at the close.
func TestGrowing_TailPlaysAtTheClose(t *testing.T) {
	fast(t)
	log, marks := newLog(), newMarkers()
	m := New(&fakeTTS{}, &stampedSink{}, log.add)
	m.OnMarker(marks.add)
	defer m.Close()

	id, err := m.SpeakWith(Request{Text: "Добрый день. Ваш", Voice: "v", More: true})
	require.NoError(t, err)
	assert.Equal(t, "Добрый день.", marks.next(t))
	require.NoError(t, m.Append(id, " заказ готов", false))
	assert.Equal(t, "Ваш заказ готов", marks.next(t))
	p := log.next(t)
	assert.Equal(t, "Добрый день. Ваш заказ готов", p.Spoken)
	assert.Equal(t, CauseNormal, p.Cause)
}

// A barge-in cuts an open utterance: its Played comes then, not at the
// close, and more text for it is refused.
func TestGrowing_BargeInEndsItAndRefusesMore(t *testing.T) {
	fast(t)
	log, marks := newLog(), newMarkers()
	m := New(&fakeTTS{}, &stampedSink{}, log.add)
	m.OnMarker(marks.add)
	defer m.Close()

	id, err := m.SpeakWith(Request{Text: "Добрый день. Ваш", Voice: "v", More: true})
	require.NoError(t, err)
	marks.next(t)
	m.StopBargeIn()
	p := log.next(t)
	assert.Equal(t, id, p.RequestID)
	assert.Equal(t, CauseBargeIn, p.Cause)

	assert.ErrorIs(t, m.Append(id, " заказ готов.", false), ErrNotOpen)
}

// Text after the close, or for an id the mouth does not have, is refused.
func TestGrowing_AppendNotOpen(t *testing.T) {
	fast(t)
	log := newLog()
	m := New(&fakeTTS{}, &stampedSink{}, log.add)
	defer m.Close()

	assert.ErrorIs(t, m.Append("utt-00000000", "раз", false), ErrNotOpen)

	id, err := m.SpeakWith(Request{Text: "Раз", Voice: "v", More: true})
	require.NoError(t, err)
	require.NoError(t, m.Append(id, " два.", false))
	assert.ErrorIs(t, m.Append(id, " Три.", false), ErrNotOpen)
	assert.Equal(t, "Раз два.", log.next(t).Spoken)
	assert.ErrorIs(t, m.Append(id, " Три.", false), ErrNotOpen)
}

// An utterance nobody closes ends at its append timeout, played to its tail.
func TestGrowing_AppendTimeoutCloses(t *testing.T) {
	fast(t)
	log := newLog()
	m := New(&fakeTTS{}, &stampedSink{}, log.add)
	defer m.Close()

	id, err := m.SpeakWith(Request{Text: "Добрый день. Ваш", Voice: "v", More: true, AppendTimeout: 50 * time.Millisecond})
	require.NoError(t, err)
	require.NoError(t, m.Append(id, " заказ", true)) // resets the clock
	p := log.next(t)
	assert.Equal(t, Played{RequestID: id, Spoken: "Добрый день. Ваш заказ", Cause: CauseNormal, Models: []string{"fake", "fake"}}, p)
	assert.ErrorIs(t, m.Append(id, " готов.", false), ErrNotOpen)
}

// An utterance queued behind an open one waits for it to close and play out.
func TestGrowing_NextWaitsForTheOpenOne(t *testing.T) {
	fast(t)
	log := newLog()
	m := New(&fakeTTS{}, &stampedSink{}, log.add)
	defer m.Close()

	a, err := m.SpeakWith(Request{Text: "Раз. ", Voice: "v", More: true})
	require.NoError(t, err)
	b, err := m.Speak("Два.", "v")
	require.NoError(t, err)
	noPlayed(t, log, 100*time.Millisecond)

	require.NoError(t, m.Append(a, "Ещё.", false))
	assert.Equal(t, Played{RequestID: a, Spoken: "Раз. Ещё.", Cause: CauseNormal, Models: []string{"fake", "fake"}}, log.next(t))
	assert.Equal(t, b, log.next(t).RequestID)
}

// Open text is cut only where an end is followed by whitespace; the close
// cuts the rest.
func TestSentencesFrom(t *testing.T) {
	r := []rune("Пи равно 3.14 примерно. Да")
	got, rest := sentencesFrom(r, 0, false)
	require.Len(t, got, 1)
	assert.Equal(t, "Пи равно 3.14 примерно.", got[0].text)

	got, rest = sentencesFrom(r, rest, true)
	require.Len(t, got, 1)
	assert.Equal(t, "Да", got[0].text)
	assert.Equal(t, len(r), rest)

	got, _ = sentencesFrom([]rune("Всё."), 0, false)
	assert.Empty(t, got, "an end at the end of open text may go on")
}
