package mouth

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/abilities/speaking/internal/tts"
)

// The fake TTS makes one frame per rune of the sentence, so how much of the
// text went out is countable. Expected spoken values are worked out by hand
// from the rule in CONTRACT.md §3: a word more than half played is spoken.
const text = "Добрый день. Ваш заказ готов к выдаче."

// "Добрый день." is 12 runes → 12 frames; the second sentence starts at rune 13
// and is 25 runes → 25 frames.

type fakeTTS struct {
	mu   sync.Mutex
	ctxs []context.Context
}

func (f *fakeTTS) Synth(ctx context.Context, s, _ string) (tts.Synthesis, error) {
	f.mu.Lock()
	f.ctxs = append(f.ctxs, ctx)
	f.mu.Unlock()
	return tts.Synthesis{PCM: make([]int16, len([]rune(s))*FrameSamples), Model: "fake"}, nil
}

func (f *fakeTTS) lastCtx() context.Context {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ctxs[len(f.ctxs)-1]
}

// sink counts frames; at frame `blockAt` it tells the test and waits for it.
type sink struct {
	mu      sync.Mutex
	n       int
	blockAt int
	reached chan struct{}
	release chan struct{}
}

func newSink(blockAt int) *sink {
	return &sink{blockAt: blockAt, reached: make(chan struct{}), release: make(chan struct{})}
}

func (s *sink) WriteFrame(pcm []int16) error {
	s.mu.Lock()
	s.n++
	n := s.n
	s.mu.Unlock()
	if len(pcm) != FrameSamples {
		panic("frame of wrong size")
	}
	if n == s.blockAt {
		close(s.reached)
		<-s.release
	}
	return nil
}

func (s *sink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n
}

type playedLog struct {
	mu  sync.Mutex
	all []Played
	ch  chan Played
}

func newLog() *playedLog { return &playedLog{ch: make(chan Played, 16)} }

func (l *playedLog) add(p Played) {
	l.mu.Lock()
	l.all = append(l.all, p)
	l.mu.Unlock()
	l.ch <- p
}

func (l *playedLog) next(t *testing.T) Played {
	t.Helper()
	select {
	case p := <-l.ch:
		return p
	case <-time.After(5 * time.Second):
		t.Fatal("no played")
		return Played{}
	}
}

func fast(t *testing.T) {
	old := FrameInterval
	FrameInterval = time.Millisecond
	t.Cleanup(func() { FrameInterval = old })
}

func TestPlayedInFull(t *testing.T) {
	fast(t)
	sk, log := newSink(-1), newLog()
	m := New(&fakeTTS{}, sk, log.add)
	defer m.Close()

	id, err := m.Speak(text, "piper_denis")
	require.NoError(t, err)
	p := log.next(t)

	assert.Equal(t, Played{RequestID: id, Spoken: text, Cause: CauseNormal, Models: []string{"fake", "fake"}}, p)
	assert.Equal(t, 12+25, sk.count())
}

func TestSaysPlayInOrder(t *testing.T) {
	fast(t)
	log := newLog()
	m := New(&fakeTTS{}, newSink(-1), log.add)
	defer m.Close()

	a, _ := m.Speak("Раз.", "v")
	b, _ := m.Speak("Два.", "v")
	assert.Equal(t, a, log.next(t).RequestID)
	assert.Equal(t, b, log.next(t).RequestID)
}

// The call drops 7 frames into the second sentence: "Ваш" + space + "зак" of
// "заказ" went out — 3 of its 5 runes, more than half, so "заказ" is spoken.
func TestCallEndsMidSay_SpokenToWordBoundary(t *testing.T) {
	fast(t)
	sk, log := newSink(12+7), newLog()
	m := New(&fakeTTS{}, sk, log.add)

	id, _ := m.Speak(text, "v")
	<-sk.reached
	done := make(chan []string)
	go func() { done <- m.Close() }()
	waitCancelled(t, m)
	close(sk.release)

	assert.Equal(t, []string{id}, <-done)
	assert.Equal(t, Played{RequestID: id, Spoken: "Добрый день. Ваш заказ", Cause: CauseCancelled, Models: []string{"fake", "fake"}}, log.next(t))
	_, err := m.Speak("ещё", "v")
	assert.ErrorIs(t, err, ErrClosed)
}

// 6 frames in: "зак" is not out yet, only "за" — 2 of 5, not spoken.
func TestLessThanHalfAWordIsNotSpoken(t *testing.T) {
	fast(t)
	sk, log := newSink(12+6), newLog()
	m := New(&fakeTTS{}, sk, log.add)

	m.Speak(text, "v") //nolint:errcheck
	<-sk.reached
	go m.Close()
	waitCancelled(t, m)
	close(sk.release)

	assert.Equal(t, "Добрый день. Ваш", log.next(t).Spoken)
}

// Closing cuts the utterance that is playing and drops the queued ones, and
// the spoken events of both come in say order.
func TestCloseCutsCurrentDropsQueued(t *testing.T) {
	fast(t)
	sk, log := newSink(12+7), newLog()
	m := New(&fakeTTS{}, sk, log.add)

	first, _ := m.Speak(text, "v")
	second, _ := m.Speak("Второе сообщение.", "v")
	<-sk.reached
	done := make(chan []string)
	go func() { done <- m.Close() }()
	waitCancelled(t, m)
	close(sk.release)

	assert.Equal(t, []string{first, second}, <-done)
	assert.Equal(t, Played{RequestID: first, Spoken: "Добрый день. Ваш заказ", Cause: CauseCancelled, Models: []string{"fake", "fake"}}, log.next(t))
	assert.Equal(t, Played{RequestID: second, Cause: CauseCancelled}, log.next(t))
}

// Once the utterance is cancelled not one more frame goes out, even though the
// ticker is ready at the same moment (the sink was held past several ticks).
// Without the ctx check before the write, select picks the tick half the time.
func TestNoFrameAfterCancel(t *testing.T) {
	fast(t)
	for i := 0; i < 30; i++ {
		sk, log := newSink(5), newLog()
		tts := &fakeTTS{}
		m := New(tts, sk, log.add)

		m.Speak(text, "v") //nolint:errcheck
		<-sk.reached
		go m.Close()
		<-tts.lastCtx().Done()
		time.Sleep(5 * FrameInterval)
		close(sk.release)
		log.next(t)

		require.Equal(t, 5, sk.count(), "iteration %d: a frame went out after the cancel", i)
	}
}

// waitCancelled waits until the utterance being played has been cancelled.
func waitCancelled(t *testing.T, m *Mouth) {
	t.Helper()
	require.Eventually(t, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.cur != nil && m.cur.ctx.Err() != nil
	}, 2*time.Second, time.Millisecond)
}

// Stop cuts the request that is playing and drops the queued ones like Close,
// SPEAK-COMPLETEs in speak order with the cause it was given, but the mouth goes
// on: the next Speak plays.
func TestStopCutsCurrentDropsQueuedAndGoesOn(t *testing.T) {
	fast(t)
	sk, log := newSink(12+7), newLog()
	m := New(&fakeTTS{}, sk, log.add)
	defer m.Close()

	first, _ := m.Speak(text, "v")
	second, _ := m.Speak("Второе сообщение.", "v")
	<-sk.reached
	done := make(chan []string)
	go func() { done <- m.Stop(CauseBargeIn) }()
	waitCancelled(t, m)
	close(sk.release)

	assert.Equal(t, []string{first, second}, <-done)
	assert.Equal(t, Played{RequestID: first, Spoken: "Добрый день. Ваш заказ", Cause: CauseBargeIn, Models: []string{"fake", "fake"}}, log.next(t))
	assert.Equal(t, Played{RequestID: second, Cause: CauseBargeIn}, log.next(t))

	third, err := m.Speak("Раз.", "v")
	require.NoError(t, err)
	assert.Equal(t, Played{RequestID: third, Spoken: "Раз.", Cause: CauseNormal, Models: []string{"fake"}}, log.next(t))
}

// Stop on a quiet mouth cuts nothing.
func TestStopWhenIdle(t *testing.T) {
	m := New(&fakeTTS{}, newSink(-1), newLog().add)
	defer m.Close()
	assert.Empty(t, m.Stop(CauseCancelled))
}

// failingTTS synthesises the first sentence and fails on the next.
type failingTTS struct{ n atomic.Int32 }

func (f *failingTTS) Synth(ctx context.Context, text, _ string) (tts.Synthesis, error) {
	if f.n.Add(1) > 1 {
		return tts.Synthesis{}, errors.New("tts down")
	}
	return (&fakeTTS{}).Synth(ctx, text, "")
}

// Nothing cut it, synthesis failed: SPEAK-COMPLETE says error, spoken up to the
// failure, and the mouth goes on.
func TestSynthesisFailureIsError(t *testing.T) {
	fast(t)
	log := newLog()
	m := New(&failingTTS{}, newSink(-1), log.add)
	defer m.Close()

	id, _ := m.Speak(text, "v")
	assert.Equal(t, Played{RequestID: id, Spoken: "Добрый день.", Cause: CauseError, Models: []string{"fake"}}, log.next(t))
}

// slowTTS takes d per sentence, like a real engine.
type slowTTS struct{ d time.Duration }

func (s slowTTS) Synth(ctx context.Context, text, _ string) (tts.Synthesis, error) {
	select {
	case <-time.After(s.d):
	case <-ctx.Done():
		return tts.Synthesis{}, ctx.Err()
	}
	return tts.Synthesis{PCM: make([]int16, len([]rune(text))*FrameSamples), Model: "slow"}, nil
}

// timedSink records when each frame went out.
type timedSink struct {
	mu sync.Mutex
	at []time.Time
}

func (s *timedSink) WriteFrame([]int16) error {
	s.mu.Lock()
	s.at = append(s.at, time.Now())
	s.mu.Unlock()
	return nil
}

// The next utterance is synthesised while the current one plays: a reply said
// sentence by sentence has no gap the length of a synthesis between them.
func TestNextUtteranceIsSynthesisedWhileTheCurrentPlays(t *testing.T) {
	old := FrameInterval
	FrameInterval = 5 * time.Millisecond
	t.Cleanup(func() { FrameInterval = old })
	const synth = 150 * time.Millisecond
	sk, log := &timedSink{}, newLog()
	m := New(slowTTS{d: synth}, sk, log.add)
	defer m.Close()

	first := "Сорок рун в этой фразе, она играет долго." // 41 runes → 205 ms
	_, err := m.Speak(first, "v")
	require.NoError(t, err)
	_, err = m.Speak("Вторая.", "v")
	require.NoError(t, err)
	log.next(t)
	log.next(t)

	sk.mu.Lock()
	defer sk.mu.Unlock()
	n := len([]rune(first))
	require.Greater(t, len(sk.at), n)
	gap := sk.at[n].Sub(sk.at[n-1])
	assert.Less(t, gap, synth/2, "a gap of %v between the utterances: the second was synthesised only after the first", gap)
}

// stallTTS never answers for a sentence it is told to stall on: it waits for
// its context, as an engine that has hung would leave a request.
type stallTTS struct {
	fakeTTS
	stall     string
	abandoned chan struct{}
}

func (f *stallTTS) Synth(ctx context.Context, s, v string) (tts.Synthesis, error) {
	if s == f.stall {
		<-ctx.Done()
		close(f.abandoned)
		return tts.Synthesis{}, ctx.Err()
	}
	return f.fakeTTS.Synth(ctx, s, v)
}

// UNIT-4: a sentence the engine never answers ends its utterance within the
// request's synthesis timeout, cause error, with what went out before it; its
// synthesis is abandoned and the next utterance is spoken.
func TestSynthesisTimeout_FailsThePhraseAndTheNextPlays(t *testing.T) {
	fast(t)
	tts := &stallTTS{stall: "Зависло.", abandoned: make(chan struct{})}
	sk, log := newSink(-1), newLog()
	m := New(tts, sk, log.add)
	defer m.Close()

	const timeout = 150 * time.Millisecond
	start := time.Now()
	first, err := m.SpeakWith(Request{Text: "Раз. Зависло.", Voice: "v", SynthesisTimeout: timeout})
	require.NoError(t, err)
	second, err := m.SpeakWith(Request{Text: "Два.", Voice: "v", SynthesisTimeout: timeout})
	require.NoError(t, err)

	p := log.next(t)
	failedAfter := time.Since(start)
	assert.Equal(t, Played{RequestID: first, Spoken: "Раз.", Cause: CauseError, Models: []string{"fake"}}, p)
	// "Раз." is 4 frames of 1 ms, then the wait: well under a second, not "never".
	assert.GreaterOrEqual(t, failedAfter, timeout)
	assert.Less(t, failedAfter, timeout+time.Second)

	select {
	case <-tts.abandoned:
	case <-time.After(time.Second):
		t.Fatal("the stalled synthesis was not cancelled")
	}

	assert.Equal(t, Played{RequestID: second, Spoken: "Два.", Cause: CauseNormal, Models: []string{"fake"}}, log.next(t))
}

// Without a timeout the mouth waits for synthesis as long as it takes: the
// stalled utterance is still playing when Stop cuts it.
func TestSynthesisTimeout_ZeroWaits(t *testing.T) {
	fast(t)
	tts := &stallTTS{stall: "Зависло.", abandoned: make(chan struct{})}
	sk, log := newSink(-1), newLog()
	m := New(tts, sk, log.add)
	defer m.Close()

	id, err := m.SpeakWith(Request{Text: "Зависло.", Voice: "v"})
	require.NoError(t, err)
	select {
	case p := <-log.ch:
		t.Fatalf("finished on its own: %+v", p)
	case <-time.After(300 * time.Millisecond):
	}
	m.Stop(CauseCancelled)
	assert.Equal(t, Played{RequestID: id, Cause: CauseCancelled}, log.next(t))
}

// UNIT-8: an utterance spoken with KeepOnBargeIn plays on through a barge-in
// and finishes whole, its Played saying it was kept; one queued behind it that
// a barge-in may cut is cut, and its Played still comes after the kept one's.
func TestBargeIn_KeptPhraseFinishes(t *testing.T) {
	fast(t)
	sk, log := newSink(12+7), newLog()
	tts := &fakeTTS{}
	m := New(tts, sk, log.add)
	defer m.Close()

	kept, _ := m.SpeakWith(Request{Text: text, Voice: "v", KeepOnBargeIn: true})
	behind, _ := m.Speak("Второе сообщение.", "v")
	<-sk.reached

	assert.Empty(t, m.StopBargeIn(), "nothing ahead of the kept one is cut, so no Played is out yet")
	close(sk.release)

	assert.Equal(t, Played{RequestID: kept, Spoken: text, Cause: CauseNormal, KeptOnBargeIn: true, Models: []string{"fake", "fake"}}, log.next(t))
	assert.Equal(t, Played{RequestID: behind, Cause: CauseBargeIn}, log.next(t))
	// 12 + 25 frames of the kept one; not one of the cut one's
	assert.Equal(t, 37, sk.count())

	next, err := m.Speak("Раз.", "v")
	require.NoError(t, err)
	assert.Equal(t, Played{RequestID: next, Spoken: "Раз.", Cause: CauseNormal, Models: []string{"fake"}}, log.next(t))
}

// A barge-in cuts the phrase playing and the queued ones ahead of a kept one
// at once; the kept one then plays, and what a barge-in may cut behind it is
// reported in its turn.
func TestBargeIn_CutsAroundTheKeptOne(t *testing.T) {
	fast(t)
	sk, log := newSink(12+7), newLog()
	m := New(&fakeTTS{}, sk, log.add)
	defer m.Close()

	a, _ := m.Speak(text, "v")
	b, _ := m.Speak("Бэ.", "v")
	c, _ := m.SpeakWith(Request{Text: "Важно.", Voice: "v", KeepOnBargeIn: true})
	d, _ := m.Speak("Дэ.", "v")
	<-sk.reached
	done := make(chan []string)
	go func() { done <- m.StopBargeIn() }()
	waitCancelled(t, m)
	close(sk.release)

	assert.Equal(t, []string{a, b}, <-done)
	assert.Equal(t, Played{RequestID: a, Spoken: "Добрый день. Ваш заказ", Cause: CauseBargeIn, Models: []string{"fake", "fake"}}, log.next(t))
	assert.Equal(t, Played{RequestID: b, Cause: CauseBargeIn}, log.next(t))
	assert.Equal(t, Played{RequestID: c, Spoken: "Важно.", Cause: CauseNormal, KeptOnBargeIn: true, Models: []string{"fake"}}, log.next(t))
	assert.Equal(t, Played{RequestID: d, Cause: CauseBargeIn}, log.next(t))
}

// Stop and Close cut a kept phrase like any other: only a barge-in spares it.
func TestStop_CutsAKeptPhrase(t *testing.T) {
	fast(t)
	sk, log := newSink(12+7), newLog()
	m := New(&fakeTTS{}, sk, log.add)
	defer m.Close()

	id, _ := m.SpeakWith(Request{Text: text, Voice: "v", KeepOnBargeIn: true})
	<-sk.reached
	done := make(chan []string)
	go func() { done <- m.Stop(CauseCancelled) }()
	waitCancelled(t, m)
	close(sk.release)

	assert.Equal(t, []string{id}, <-done)
	assert.Equal(t, Played{RequestID: id, Spoken: "Добрый день. Ваш заказ", Cause: CauseCancelled, Models: []string{"fake", "fake"}}, log.next(t))
}

// stampedSink stamps each frame like an RTP clock: 960 a frame from 1000.
type stampedSink struct {
	mu sync.Mutex
	n  int
}

func (s *stampedSink) WriteFrame([]int16) error {
	s.mu.Lock()
	s.n++
	s.mu.Unlock()
	return nil
}

func (s *stampedSink) LastTimestamp() uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return 1000 + uint32(s.n-1)*FrameSamples
}

// routedTTS answers like a router with providers in order: the first
// sentence from one deployment, the second from another and out of a cache.
type routedTTS struct{ fakeTTS }

func (r *routedTTS) Synth(ctx context.Context, s, v string) (tts.Synthesis, error) {
	got, err := r.fakeTTS.Synth(ctx, s, v)
	if s == "Добрый день." {
		got.Model = "line-zonos3"
	} else {
		got.Model, got.Cached = "other-zonos3", true
	}
	return got, err
}

// Each sentence's start is marked with its first frame's timestamp, the
// model that said it and whether a cache had it, before the request's
// Played, which names the models in sentence order: "Добрый день." takes
// frames 0–11, the second starts at frame 12.
func TestMarksEachSentenceWhereItStarts(t *testing.T) {
	fast(t)
	log := newLog()
	var mu sync.Mutex
	var marks []Marker
	m := New(&routedTTS{}, &stampedSink{}, log.add)
	m.OnMarker(func(mk Marker) {
		mu.Lock()
		marks = append(marks, mk)
		mu.Unlock()
	})
	defer m.Close()

	id, err := m.Speak(text, "v")
	require.NoError(t, err)
	assert.Equal(t, []string{"line-zonos3", "other-zonos3"}, log.next(t).Models)

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, []Marker{
		{RequestID: id, Text: "Добрый день.", Timestamp: 1000, Model: "line-zonos3"},
		{RequestID: id, Text: "Ваш заказ готов к выдаче.", Timestamp: 1000 + 12*FrameSamples, Model: "other-zonos3", Cached: true},
	}, marks)
}

// A sink that cannot say where its frames went gets no markers, and speaks
// all the same.
func TestNoMarkersFromAnUnstampedSink(t *testing.T) {
	fast(t)
	log := newLog()
	called := false
	m := New(&fakeTTS{}, newSink(-1), log.add)
	m.OnMarker(func(Marker) { called = true })
	defer m.Close()

	_, err := m.Speak(text, "v")
	require.NoError(t, err)
	assert.Equal(t, CauseNormal, log.next(t).Cause)
	assert.False(t, called)
}
