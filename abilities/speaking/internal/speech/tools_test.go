package speech_test

// The open/say/close tools as an MCP client sees them, over the SDK's
// in-memory transport. C0 §5 "Trace": the cause of every event of a unit's
// session is the open call that made the session, so every event of the
// session carries that call's traceparent — the one from the MCP call's
// metadata — and an open without one leaves no ce_traceparent at all.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/abilities/speaking/internal/events"
	"github.com/jurasikasan/units/abilities/speaking/internal/speech"
)

// tp1 and tp2 are the traceparents the test drives the opens with (C0 §5).
const (
	tp1 = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	tp2 = "00-0af7651916cd43dd8448eb211c80319c-ba185263303d899f-01"
)

func connectTools(t *testing.T, sp *speech.Speech) *mcp.ClientSession {
	t.Helper()
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	_, err := speech.Server(sp).Connect(ctx, st, nil)
	require.NoError(t, err)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, meta mcp.Meta) (map[string]any, string) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args, Meta: meta})
	require.NoError(t, err)
	if res.IsError {
		return nil, res.Content[0].(*mcp.TextContent).Text
	}
	b, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(b, &out))
	return out, ""
}

// open → say → close through the MCP tools: every event of the session
// (utterance.spoken and session.closed) carries exactly the traceparent
// given to open in the call's _meta.
func TestOpenWithTraceparent_EventsCarryIt(t *testing.T) {
	t.Parallel()
	g := newFakeGateway(t, "piper_denis")
	pub := &fakePub{}
	sp := newSpeech(t, speech.Config{}, g, pub)
	tap := startTap(t)
	cs := connectTools(t, sp)

	out, errText := callTool(t, cs, "open", map[string]any{"to": tap.addr(), "voice_name": "piper_denis"}, mcp.Meta{"traceparent": tp1})
	require.Empty(t, errText)
	id, _ := out["session_id"].(string)
	require.NotEmpty(t, id)

	out, errText = callTool(t, cs, "speak", map[string]any{"session_id": id, "text": "Привет!"}, nil)
	require.Empty(t, errText)
	require.NotEmpty(t, out)

	waitFor(t, 15*time.Second, "the spoken event", func() bool {
		l := pub.list()
		return len(l) >= 1 && l[0].Type == events.SpeakComplete
	})

	out, errText = callTool(t, cs, "close", map[string]any{"session_id": id}, nil)
	require.Empty(t, errText)
	assert.Equal(t, true, out["ok"])

	waitFor(t, 15*time.Second, "the session.closed event", func() bool {
		l := pub.list()
		return len(l) >= 2 && l[1].Type == events.SessionClosed
	})

	l := pub.list()
	require.Len(t, l, 2, "one spoken then one closed")
	assert.Equal(t, events.SpeakComplete, l[0].Type)
	assert.Equal(t, tp1, l[0].Traceparent, "the trace given to open is on the spoken event")
	assert.Equal(t, events.SessionClosed, l[1].Type)
	assert.Equal(t, tp1, l[1].Traceparent, "the trace given to open is on the closed event")
}

// An open whose call has no _meta traceparent: the session's events have
// no traceparent at all — never a made-up value.
func TestOpenWithoutTraceparent_NoField(t *testing.T) {
	t.Parallel()
	g := newFakeGateway(t, "piper_denis")
	pub := &fakePub{}
	sp := newSpeech(t, speech.Config{}, g, pub)
	tap := startTap(t)
	cs := connectTools(t, sp)

	out, errText := callTool(t, cs, "open", map[string]any{"to": tap.addr(), "voice_name": "piper_denis"}, nil)
	require.Empty(t, errText)
	id, _ := out["session_id"].(string)
	require.NotEmpty(t, id)

	_, errText = callTool(t, cs, "speak", map[string]any{"session_id": id, "text": "Привет!"}, nil)
	require.Empty(t, errText)
	waitFor(t, 15*time.Second, "the spoken event", func() bool {
		l := pub.list()
		return len(l) >= 1 && l[0].Type == events.SpeakComplete
	})
	_, errText = callTool(t, cs, "close", map[string]any{"session_id": id}, nil)
	require.Empty(t, errText)
	waitFor(t, 15*time.Second, "the session.closed event", func() bool {
		l := pub.list()
		return len(l) >= 2 && l[1].Type == events.SessionClosed
	})

	l := pub.list()
	require.Len(t, l, 2)
	assert.Empty(t, l[0].Traceparent, "no traceparent given to open: not on the spoken event")
	assert.Empty(t, l[1].Traceparent, "no traceparent given to open: not on the closed event")
}

// Two sessions opened under two different traceparents: each session's
// events carry its own, and no event carries the other one's.
func TestTwoSessions_EachKeepsItsOwnTraceparent(t *testing.T) {
	t.Parallel()
	g := newFakeGateway(t, "piper_denis")
	pub := &fakePub{}
	sp := newSpeech(t, speech.Config{}, g, pub)
	tap := startTap(t)
	cs := connectTools(t, sp)

	opens := []struct {
		tp   string
		text string
	}{
		{tp1, "первая"},
		{tp2, "вторая"},
	}
	ids := make([]string, len(opens))
	for i, o := range opens {
		out, errText := callTool(t, cs, "open", map[string]any{"to": tap.addr(), "voice_name": "piper_denis"}, mcp.Meta{"traceparent": o.tp})
		require.Empty(t, errText)
		ids[i], _ = out["session_id"].(string)
		require.NotEmpty(t, ids[i])
		_, errText = callTool(t, cs, "speak", map[string]any{"session_id": ids[i], "text": o.text}, nil)
		require.Empty(t, errText)
	}

	waitFor(t, 15*time.Second, "both spoken events", func() bool {
		n := 0
		for _, e := range pub.list() {
			if e.Type == events.SpeakComplete {
				n++
			}
		}
		return n == 2
	})
	for _, id := range ids {
		out, errText := callTool(t, cs, "close", map[string]any{"session_id": id}, nil)
		require.Empty(t, errText)
		assert.Equal(t, true, out["ok"])
	}
	waitFor(t, 15*time.Second, "both session.closed events", func() bool {
		n := 0
		for _, e := range pub.list() {
			if e.Type == events.SessionClosed {
				n++
			}
		}
		return n == 2
	})

	want := map[string]string{ids[0]: tp1, ids[1]: tp2}
	l := pub.list()
	require.Len(t, l, 4)
	for _, e := range l {
		tp, ok := want[e.Subject]
		require.True(t, ok, "an event for an unknown session: %v", e)
		assert.Equal(t, tp, e.Traceparent,
			"session %s under %s: event %s carries its own traceparent", e.Subject, tp, e.Type)
	}
}

// UNIT-4, through the tool: a speak whose synthesis never answers fails within
// its own synthesis_timeout_ms — cause error, spoken up to the stalled piece,
// the engine's request cancelled — and the phrase after it is spoken whole.
func TestSpeak_SynthesisTimeoutFailsThePhrase(t *testing.T) {
	t.Parallel()
	g := newFakeGateway(t, "piper_denis")
	g.slowContains = "stall"
	g.slowDur = time.Minute // an engine that has hung
	pub := &fakePub{}
	// the session's default is far longer than the test: the request's own wins
	sp := newSpeech(t, speech.Config{SynthesisTimeout: time.Minute}, g, pub)
	tap := startTap(t)
	cs := connectTools(t, sp)

	out, errText := callTool(t, cs, "open", map[string]any{"to": tap.addr(), "voice_name": "piper_denis"}, nil)
	require.Empty(t, errText)
	id := out["session_id"].(string)

	start := time.Now()
	const text1 = "Минутку. stall stall stall."
	out, errText = callTool(t, cs, "speak", map[string]any{"session_id": id, "text": text1, "synthesis_timeout_ms": 400}, nil)
	require.Empty(t, errText)
	u1 := out["request_id"].(string)
	out, errText = callTool(t, cs, "speak", map[string]any{"session_id": id, "text": "Продолжаем."}, nil)
	require.Empty(t, errText)
	u2 := out["request_id"].(string)

	waitFor(t, 10*time.Second, "the first speak-complete", func() bool { return len(pub.list()) >= 1 })
	failedAfter := time.Since(start)
	l := pub.list()
	assert.Equal(t, u1, l[0].Data["request_id"])
	assert.Equal(t, "error", l[0].Data["completion_cause"])
	assert.Equal(t, "Минутку.", l[0].Data["spoken"])
	// "Минутку." plays ~0.1 s of audio, then 0.4 s of waiting: nowhere near the
	// session's minute or the engine's.
	assert.Less(t, failedAfter, 3*time.Second)
	waitFor(t, 5*time.Second, "the stalled synthesis cancelled", g.wasCancelled)

	waitFor(t, 10*time.Second, "the second speak-complete", func() bool { return len(pub.list()) >= 2 })
	l = pub.list()
	assert.Equal(t, u2, l[1].Data["request_id"])
	assert.Equal(t, "normal", l[1].Data["completion_cause"])
	assert.Equal(t, "Продолжаем.", l[1].Data["spoken"])
}

func TestSpeak_SynthesisTimeoutMustBePositive(t *testing.T) {
	t.Parallel()
	g := newFakeGateway(t, "piper_denis")
	sp := newSpeech(t, speech.Config{}, g, &fakePub{})
	tap := startTap(t)
	cs := connectTools(t, sp)

	out, errText := callTool(t, cs, "open", map[string]any{"to": tap.addr(), "voice_name": "piper_denis"}, nil)
	require.Empty(t, errText)
	for _, ms := range []int{0, -5} {
		_, errText = callTool(t, cs, "speak", map[string]any{"session_id": out["session_id"], "text": "x", "synthesis_timeout_ms": ms}, nil)
		assert.True(t, strings.HasPrefix(errText, "bad_argument:"), "%d: %q", ms, errText)
	}
}

// UNIT-164: text with no letter or digit makes no sound, so it is refused up
// front — no request, no speak-complete; a phrase with words is spoken.
func TestSpeak_NothingToSayAloud_Refused(t *testing.T) {
	t.Parallel()
	g := newFakeGateway(t, "piper_denis")
	pub := &fakePub{}
	sp := newSpeech(t, speech.Config{}, g, pub)
	tap := startTap(t)
	cs := connectTools(t, sp)

	out, errText := callTool(t, cs, "open", map[string]any{"to": tap.addr(), "voice_name": "piper_denis"}, nil)
	require.Empty(t, errText)
	for _, text := range []string{"?", "...", "", " — ", "?!…"} {
		res, errText := callTool(t, cs, "speak", map[string]any{"session_id": out["session_id"], "text": text}, nil)
		assert.Equal(t, "nothing_to_say: nothing to say aloud", errText, "%q", text)
		assert.Empty(t, res["request_id"], "%q", text)
	}
	for _, text := range []string{"Привет?", "hello, who is there?", "42"} {
		res, errText := callTool(t, cs, "speak", map[string]any{"session_id": out["session_id"], "text": text}, nil)
		require.Empty(t, errText, "%q", text)
		assert.NotEmpty(t, res["request_id"], "%q", text)
	}
	waitFor(t, 10*time.Second, "the three phrases spoken", func() bool { return len(pub.list()) >= 3 })
	for _, e := range pub.list() {
		assert.NotEqual(t, "?", e.Data["spoken"])
	}
}

// UNIT-8, through the tools: a phrase spoken with kill_on_barge_in false plays
// on after barge_in_occurred and finishes whole, its speak-complete saying it
// was kept; the phrase queued behind it, which a barge-in may cut, is cut.
func TestSpeak_KillOnBargeInFalse_KeptPhraseFinishes(t *testing.T) {
	t.Parallel()
	g := newFakeGateway(t, "piper_denis")
	pub := &fakePub{}
	sp := newSpeech(t, speech.Config{}, g, pub)
	tap := startTap(t)
	cs := connectTools(t, sp)

	out, errText := callTool(t, cs, "open", map[string]any{"to": tap.addr(), "voice_name": "piper_denis"}, nil)
	require.Empty(t, errText)
	id := out["session_id"].(string)

	const kept = "Это важно. Дослушайте, пожалуйста."
	out, errText = callTool(t, cs, "speak", map[string]any{"session_id": id, "text": kept, "kill_on_barge_in": false}, nil)
	require.Empty(t, errText)
	u1 := out["request_id"].(string)
	out, errText = callTool(t, cs, "speak", map[string]any{"session_id": id, "text": "А это можно перебить."}, nil)
	require.Empty(t, errText)
	u2 := out["request_id"].(string)

	tap.take(t, 5, 5*time.Second) // the kept phrase is on the line
	_, errText = callTool(t, cs, "barge_in_occurred", map[string]any{"session_id": id}, nil)
	require.Empty(t, errText)
	bargedAt := time.Now()
	assert.Empty(t, pub.list(), "nothing was cut ahead of the kept phrase")

	waitFor(t, 15*time.Second, "both speak-completes", func() bool { return len(pub.list()) >= 2 })
	l := pub.list()
	assert.Equal(t, u1, l[0].Data["request_id"])
	assert.Equal(t, "normal", l[0].Data["completion_cause"])
	assert.Equal(t, kept, l[0].Data["spoken"])
	assert.Equal(t, true, l[0].Data["kept_on_barge_in"])
	assert.Greater(t, time.Since(bargedAt), 100*time.Millisecond, "the kept phrase finished after the barge-in, not at it")

	assert.Equal(t, u2, l[1].Data["request_id"])
	assert.Equal(t, "barge-in", l[1].Data["completion_cause"])
	assert.Equal(t, "", l[1].Data["spoken"])
	_, has := l[1].Data["kept_on_barge_in"]
	assert.False(t, has)
}

// UNIT-193: a speak's voice_name is that phrase's voice only (MRCP Voice-Name
// per SPEAK) — here another engine's — and the session's voice speaks the
// next phrase without one. The line does not notice: one SSRC, the sequence
// +1 and the timestamp going forward packet by packet across all three.
func TestSpeak_VoiceNameForThisPhraseOnly(t *testing.T) {
	t.Parallel()
	g := newFakeGateway(t, "piper_denis", "zonos3_en")
	pub := &fakePub{}
	sp := newSpeech(t, speech.Config{}, g, pub)
	tap := startTap(t)
	cs := connectTools(t, sp)

	out, errText := callTool(t, cs, "open", map[string]any{"to": tap.addr(), "voice_name": "piper_denis"}, nil)
	require.Empty(t, errText)
	id := out["session_id"].(string)

	for _, a := range []map[string]any{
		{"session_id": id, "text": "Один."},
		{"session_id": id, "text": "Two.", "voice_name": "zonos3_en"},
		{"session_id": id, "text": "Три."},
	} {
		_, errText = callTool(t, cs, "speak", a, nil)
		require.Empty(t, errText, "%v", a)
	}
	waitFor(t, 15*time.Second, "three speak-completes", func() bool { return len(pub.list()) >= 3 })
	for _, e := range pub.list() {
		assert.Equal(t, "normal", e.Data["completion_cause"], "%v", e.Data)
	}
	// Which voice said which phrase; the order the engines were asked in is
	// not the line's, since the next phrase is synthesised while one plays.
	assert.ElementsMatch(t, []string{"piper_denis: Один.", "zonos3_en: Two.", "piper_denis: Три."}, g.askedFor())

	pkts := tap.quiesce(t, 200*time.Millisecond)
	require.Len(t, pkts, 3*20, "each phrase is 20 frames of audio")
	for i, p := range pkts[1:] {
		prev := pkts[i].header
		assert.Equal(t, prev.SSRC, p.header.SSRC, "packet %d: one SSRC whatever the voice", i+1)
		assert.Equal(t, uint16(prev.SequenceNumber+1), p.header.SequenceNumber, "packet %d: sequence does not skip", i+1)
		assert.Greater(t, int32(p.header.Timestamp-prev.Timestamp), int32(0), "packet %d: timestamp goes forward", i+1)
	}
	require.NoError(t, sp.Close(id))
}

// UNIT-193: a voice_name that is not <engine>_<voice> is unknown_voice at
// speak, as at open — no request, no speak-complete, nothing synthesised.
func TestSpeak_MalformedVoiceName_UnknownVoice(t *testing.T) {
	t.Parallel()
	g := newFakeGateway(t, "piper_denis")
	pub := &fakePub{}
	sp := newSpeech(t, speech.Config{}, g, pub)
	tap := startTap(t)
	cs := connectTools(t, sp)

	out, errText := callTool(t, cs, "open", map[string]any{"to": tap.addr(), "voice_name": "piper_denis"}, nil)
	require.Empty(t, errText)
	for _, v := range []string{"", "denis", "piper_", "_denis"} {
		res, errText := callTool(t, cs, "speak", map[string]any{"session_id": out["session_id"], "text": "Привет.", "voice_name": v}, nil)
		assert.True(t, strings.HasPrefix(errText, "unknown_voice:"), "%q: %q", v, errText)
		assert.Empty(t, res["request_id"], "%q", v)
	}
	time.Sleep(100 * time.Millisecond)
	assert.Empty(t, pub.list())
	assert.Empty(t, g.askedFor())
}

// UNIT-241, through the tools: a phrase opened with speak more, fed by append
// in pieces, closed by an append without more, has one request_id and one
// speak-complete with all of it spoken; an append after that is not_open, and
// a speak with more still needs something to say.
func TestSpeak_MoreAndAppend_OnePhrase(t *testing.T) {
	t.Parallel()
	g := newFakeGateway(t, "piper_denis")
	pub := &fakePub{}
	sp := newSpeech(t, speech.Config{}, g, pub)
	tap := startTap(t)
	cs := connectTools(t, sp)

	out, errText := callTool(t, cs, "open", map[string]any{"to": tap.addr(), "voice_name": "piper_denis"}, nil)
	require.Empty(t, errText)
	sid := out["session_id"]

	_, errText = callTool(t, cs, "speak", map[string]any{"session_id": sid, "text": " ", "more": true}, nil)
	assert.Equal(t, "nothing_to_say: nothing to say aloud", errText)

	res, errText := callTool(t, cs, "speak", map[string]any{"session_id": sid, "text": "Добрый д", "more": true}, nil)
	require.Empty(t, errText)
	rid := res["request_id"]
	for _, p := range []string{"ень. Ва", "ш заказ", " готов."} {
		_, errText = callTool(t, cs, "append", map[string]any{"session_id": sid, "request_id": rid, "text": p, "more": true}, nil)
		require.Empty(t, errText)
	}
	_, errText = callTool(t, cs, "append", map[string]any{"session_id": sid, "request_id": rid, "text": ""}, nil)
	require.Empty(t, errText)

	waitFor(t, 15*time.Second, "the speak-complete", func() bool {
		for _, e := range pub.list() {
			if e.Type == events.SpeakComplete {
				return true
			}
		}
		return false
	})
	var completes []events.Event
	for _, e := range pub.list() {
		if e.Type == events.SpeakComplete {
			completes = append(completes, e)
		}
	}
	require.Len(t, completes, 1)
	assert.Equal(t, rid, completes[0].Data["request_id"])
	assert.Equal(t, "Добрый день. Ваш заказ готов.", completes[0].Data["spoken"])

	_, errText = callTool(t, cs, "append", map[string]any{"session_id": sid, "request_id": rid, "text": " Ещё."}, nil)
	assert.True(t, strings.HasPrefix(errText, "not_open: "), errText)
	_, errText = callTool(t, cs, "append", map[string]any{"session_id": "spk-00000000", "request_id": rid, "text": " Ещё."}, nil)
	assert.True(t, strings.HasPrefix(errText, "unknown_session: "), errText)
}
