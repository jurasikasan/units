package body

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jurasikasan/units/shared/events"
)

// What a body reports of each act on its own stream: its start, before it
// is done (UNIT-230), and its completion, paired by the act's act_id.
const (
	actStart    = "body.act-start"
	actComplete = "body.act-complete"
)

// Spoken is speak_aloud's answer: what went out through the mouth.
type Spoken struct {
	// Spoken is the part of the text whose sound went out (speaking's
	// spoken).
	Spoken string `json:"spoken"`
	// CompletionCause is speaking's for that phrase: normal when all of it
	// went out; absent when the mouth was paired with nobody.
	CompletionCause string `json:"completion_cause,omitempty"`
	// CompletionReason is why nothing was said, in plain words, when no pause
	// came for it in time (UNIT-295).
	CompletionReason string `json:"completion_reason,omitempty"`
	// Listeners is how many targets the mouth sent it to.
	Listeners int `json:"listeners"`
	// Open is true, and present only then, in the answer to a call of a
	// phrase that grows (UNIT-242) while the phrase still takes text: it is
	// not over yet, and nothing else of it is known.
	Open bool `json:"open,omitempty"`
}

// Skipped is skip_turn's answer.
type Skipped struct {
	Skipped bool `json:"skipped"`
}

// Looked is look_around's answer: the perceiving organs asked. What is
// around comes as percepts, from whoever plays space, not in the answer: the
// body does not know what is around it.
type Looked struct {
	Asked []string `json:"asked"`
}

// Handed is pick_up's, drop's and give's answer: done. Not done, the act is
// an error, in words that say why.
type Handed struct {
	Thing string `json:"thing"`
	To    string `json:"to,omitempty"`
}

// Going is go's answer: through the exit. The place come to is perceived.
type Going struct {
	Exit string `json:"exit"`
}

// Doing is set_state's answer: what the body is doing now, null when cleared.
type Doing struct {
	State *State `json:"state"`
}

// perceiving is the perceiving organs named, in the body's order (ear, eye),
// each once; none named, every one the body has. A mouth perceives nothing;
// an organ the body has not, or no organ at all, is bad_argument.
func (b *Body) perceiving(named []string) ([]string, error) {
	want := map[string]bool{}
	for _, n := range named {
		switch n {
		case "ear", "eye":
			if b.Organ(n) == nil {
				return nil, fmt.Errorf("bad_argument: this body has no %s", n)
			}
			want[n] = true
		case "mouth":
			return nil, errors.New("bad_argument: a mouth perceives nothing")
		default:
			return nil, fmt.Errorf("bad_argument: %q is no organ (ear, eye)", n)
		}
	}
	asked := []string{}
	for _, k := range []string{"ear", "eye"} {
		if b.Organ(k) != nil && (len(named) == 0 || want[k]) {
			asked = append(asked, k)
		}
	}
	return asked, nil
}

// voiceSession gives the speaking session aimed at the mouth: the one there
// is, or a new one.
func (b *Body) voiceSession(ctx context.Context, traceparent string) (string, error) {
	b.mu.Lock()
	v := b.voice
	b.mu.Unlock()
	if v != "" {
		return v, nil
	}
	var out struct {
		SessionID string `json:"session_id"`
	}
	if err := b.speaking.Call(ctx, "open", map[string]any{"to": b.organs.mouth.addr, "voice_name": b.Cfg.Voice}, traceparent, &out); err != nil {
		return "", err
	}
	b.mu.Lock()
	b.voice = out.SessionID
	b.mu.Unlock()
	b.Log.Info("mouth: speaking aimed at it", "at", b.organs.mouth.addr, "session", out.SessionID)
	return out.SessionID, nil
}

func (b *Body) closeVoice() {
	if b.speaking == nil {
		return
	}
	b.mu.Lock()
	v := b.voice
	b.voice = ""
	b.mu.Unlock()
	if v != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := b.speaking.Call(ctx, "close", map[string]any{"session_id": v}, "", nil); err != nil {
			b.Log.Warn("mouth: close failed", "session", v, "err", err.Error())
		}
		cancel()
	}
	b.speaking.Close()
}

// SpeakAloud says text through speaking into the mouth, which sends it to
// every target paired with it, and answers once the phrase is spoken (its
// speak-complete), or SpeakTimeout has passed. A mouth paired with nobody
// (or closed) says nothing: no listeners, not an error. Text with nothing a
// voice says ("?", "...", "") is speaking's to refuse (nothing_to_say); its
// error is the act's, passed on as it is (UNIT-164). A call its caller
// cancels stops the phrase through speaking's stop and answers what
// speaking says of it: cancelled, spoken so far (UNIT-232).
func (b *Body) SpeakAloud(ctx context.Context, text, traceparent string) (Spoken, error) {
	return b.sayPhrase(ctx, wholePhrase(text), traceparent)
}

// sayPhrase says a phrase whose text may still be coming (UNIT-242), when
// it may begin (begin). One cut before anything of it went out, on a body
// that waits for a pause, waits for another within the same bound: another
// began just as it did (UNIT-295).
func (b *Body) sayPhrase(ctx context.Context, p *phrase, traceparent string) (Spoken, error) {
	t := b.newTurn()
	for {
		n, over := b.begin(ctx, p, t)
		if over != nil {
			return *over, nil
		}
		said, err := b.utter(ctx, p, n, traceparent)
		if t.wait == 0 || err != nil || said.CompletionCause != "barge-in" || said.Spoken != "" {
			return said, err
		}
		if who, _, _ := b.inputs(); len(who) > 0 {
			t.who = who
		}
		if !t.collided() {
			said.CompletionReason = t.noPause()
			return said, nil
		}
		b.Log.Info("mouth: another began as the phrase did, nothing of it was heard")
		p.rewind()
	}
}

// begin waits until the phrase may be opened at speaking: somebody is there
// to hear it, nobody else is speaking, and it has a word (or is closed).
// How many hear it, or its answer when it is over before it began. A phrase
// with no piece for PhraseIdle is closed by the body, as if its last piece
// had come.
func (b *Body) begin(ctx context.Context, p *phrase, t *turn) (int, *Spoken) {
	for {
		n := b.listeners()
		if n == 0 {
			b.Log.Info("mouth: paired with nobody, nothing said")
			return 0, &Spoken{}
		}
		if ctx.Err() != nil {
			// Cancelled before its turn came: nothing said (UNIT-232).
			b.Log.Info("mouth: the phrase was cancelled before it began")
			return 0, &Spoken{CompletionCause: "cancelled", Listeners: n}
		}
		if t.again || b.othersTalking() {
			if t.wait == 0 {
				// Someone else began to speak and has not finished: the phrase is
				// not said, as one queued behind a barge-in is not (UNIT-231).
				b.Counts.BargeIns.Add(1)
				b.Log.Info("mouth: another is speaking, the phrase is not said")
				return 0, &Spoken{CompletionCause: "barge-in", Listeners: n}
			}
			t.again = false
			switch cause := b.awaitPause(ctx, t); cause {
			case "":
				continue // who is there to hear it may have changed meanwhile
			case "barge-in":
				b.Counts.BargeIns.Add(1)
				return 0, &Spoken{CompletionCause: cause, CompletionReason: t.noPause(), Listeners: n}
			default:
				return 0, &Spoken{CompletionCause: cause, Listeners: n}
			}
		}
		if !b.awaitWord(ctx, p) {
			b.Log.Info("mouth: the phrase was cancelled before it began")
			return 0, &Spoken{CompletionCause: "cancelled", Listeners: n}
		}
		if t.wait > 0 && b.othersTalking() {
			continue // somebody began while its first word was awaited
		}
		return n, nil
	}
}

// awaitWord waits until a phrase still open has a word to open it with at
// speaking; false: its caller cancelled it.
func (b *Body) awaitWord(ctx context.Context, p *phrase) bool {
	idle := time.NewTimer(b.Cfg.PhraseIdle)
	defer idle.Stop()
	for {
		text, closed, changed := p.peek()
		if closed || sayable(text) {
			return true
		}
		select {
		case <-changed:
			idle.Reset(b.Cfg.PhraseIdle)
		case <-ctx.Done():
			return false
		case <-idle.C:
			b.Log.Info("mouth: no piece of the phrase within the idle bound, closed", "idle", b.Cfg.PhraseIdle)
			p.add("", false)
		}
	}
}

// utter says the phrase to its end: opened at speaking with speak's more
// while its text is still coming; what comes after is handed on by append
// as it comes, the close by the append without more. Answered as SpeakAloud
// is, once the phrase is spoken.
func (b *Body) utter(ctx context.Context, p *phrase, n int, traceparent string) (Spoken, error) {
	text, closed, changed := p.take()
	var done chan map[string]any
	var session, requestID string
	var silent bool
	defer func() {
		if session != "" {
			b.mu.Lock()
			delete(b.spoken, session)
			b.playing = ""
			b.mu.Unlock()
		}
	}()
	// Opening and speaking are not left half-done by a caller that cancels:
	// once a phrase is asked for, its session and request are known, so a
	// cancel can stop it (UNIT-232). SpeakTimeout bounds them instead.
	sctx, scancel := context.WithTimeout(context.WithoutCancel(ctx), b.Cfg.SpeakTimeout)
	defer scancel()
	for attempt := 0; ; attempt++ {
		var err error
		session, err = b.voiceSession(sctx, traceparent)
		if err != nil {
			return Spoken{}, fmt.Errorf("speaking: %w", err)
		}
		done = make(chan map[string]any, 8)
		b.mu.Lock()
		b.spoken[session] = done
		b.mu.Unlock()
		var out struct {
			RequestID string `json:"request_id"`
		}
		args := map[string]any{"session_id": session, "text": text}
		if !closed {
			args["more"] = true
		}
		// Settled for the whole phrase: a listener that comes in the middle of
		// a silent one hears the next.
		silent = b.Cfg.SilentVoice != "" && !b.organs.mouth.heardInSound()
		if silent {
			args["voice_name"] = b.Cfg.SilentVoice
		}
		err = b.speaking.Call(sctx, "speak", args, traceparent, &out)
		if err == nil {
			requestID = out.RequestID
			b.mu.Lock()
			b.playing, b.cut = session, false
			b.mu.Unlock()
			// Someone began to speak between the look before and now: cut
			// at once, as if it came while the phrase played.
			if b.othersTalking() {
				b.bargeIn("an input opened as it began")
			}
			break
		}
		b.mu.Lock()
		delete(b.spoken, session)
		if b.voice == session {
			b.voice = ""
		}
		b.mu.Unlock()
		session = ""
		if IsCode(err, "nothing_to_say") {
			return Spoken{}, err // the head's own text refused, as speaking says it: no listeners reached
		}
		if attempt > 0 || !IsCode(err, "unknown_session") {
			return Spoken{}, fmt.Errorf("speaking: %w", err)
		}
	}
	voice := b.watchVoice(session)
	defer voice.stop()
	deadline := time.NewTimer(b.Cfg.SpeakTimeout)
	defer deadline.Stop()
	idle := time.NewTimer(b.Cfg.PhraseIdle)
	defer idle.Stop()
	cancelled := ctx.Done()
	// feeding is what to wait on for more text; nil once the phrase is closed
	// at speaking, or speaking took no more of it.
	var feeding <-chan struct{}
	if !closed {
		feeding = changed
	}
	for {
		select {
		case d := <-done:
			if rid, _ := d["request_id"].(string); rid != requestID {
				continue // an earlier phrase that outlived its act
			}
			spoken, _ := d["spoken"].(string)
			cause, _ := d["completion_cause"].(string)
			b.Log.Info("mouth: spoken", "session", session, "request_id", requestID, "spoken", spoken,
				"completion_cause", cause, "targets", b.organs.mouth.targetIDs(), "silent", silent)
			if cause == "error" && strings.TrimSpace(spoken) == "" {
				return Spoken{Listeners: n}, errors.New("speaking: the voice failed, and nothing was said")
			}
			return Spoken{Spoken: spoken, CompletionCause: cause, Listeners: n}, nil
		case <-feeding:
			var more string
			more, closed, feeding = p.take()
			if closed {
				feeding = nil
			}
			deadline.Reset(b.Cfg.SpeakTimeout)
			idle.Reset(b.Cfg.PhraseIdle)
			if more == "" && !closed {
				continue
			}
			args := map[string]any{"session_id": session, "request_id": requestID, "text": more}
			if !closed {
				args["more"] = true
			}
			actx, acancel := context.WithTimeout(context.Background(), b.Cfg.SpeakTimeout)
			err := b.speaking.Call(actx, "append", args, traceparent, nil)
			acancel()
			if err != nil {
				// not_open: speaking cut it or ended it; its speak-complete
				// says how. Anything else: the phrase is left to end as it
				// does, its speak-complete awaited all the same.
				feeding = nil
				voice.heard(err)
				if !IsCode(err, "not_open") {
					b.Counts.Errors.Add(1)
					b.Log.Warn("mouth: append failed", "session", session, "request_id", requestID, "err", err.Error())
				}
			}
		case <-idleC(feeding, idle):
			// Nobody brought more: the body closes the phrase, and what came
			// of it plays to its end.
			b.Log.Info("mouth: no piece of the phrase within the idle bound, closed", "idle", b.Cfg.PhraseIdle,
				"session", session, "request_id", requestID)
			p.add("", false)
		case <-voice.tick.C:
			voice.ask()
		case err := <-voice.answers:
			voice.answered(err)
		case <-voice.over:
			return Spoken{Listeners: n}, b.voiceLost(session, requestID, voice.why)
		case <-deadline.C:
			return Spoken{Listeners: n}, fmt.Errorf("timeout: the phrase was not reported spoken within %s", b.Cfg.SpeakTimeout)
		case <-cancelled:
			// The caller cancelled the call (MCP's notifications/cancelled,
			// the brain's interrupt): the phrase is stopped through
			// speaking's own stop, and its speak-complete — cancelled,
			// spoken so far — is still waited for and answered, so the
			// act on the stream says what was said.
			cancelled = nil
			feeding = nil
			voice.heard(b.stopPhrase(session))
		}
	}
}

// idleC is the idle timer's channel while a phrase is being fed, else none.
func idleC(feeding <-chan struct{}, idle *time.Timer) <-chan time.Time {
	if feeding == nil {
		return nil
	}
	return idle.C
}

// errGivenUp is an act whose caller cancelled it before its turn came: it is
// not done, and no act on the stream.
var errGivenUp = errors.New("cancelled: given up before its turn came, and not done")

// act runs one act under the body's one lock and reports it on its stream.
func (b *Body) act(ctx context.Context, tool string, args any, traceparent string, do func() (any, error)) (any, error) {
	return b.actOn(ctx, "", tool, args, traceparent, do)
}

// actOn is an act; through a held thing when thing is not empty, recorded
// with the thing beside the tool's own name.
func (b *Body) actOn(ctx context.Context, thing, tool string, args any, traceparent string, do func() (any, error)) (any, error) {
	return b.actCore(ctx, thing, tool, args, traceparent, func() (any, any, error) {
		res, err := do()
		return res, args, err
	})
}

// actGrowing is an act whose arguments grow while it is done (a phrase that
// grows): its start carries them as they are then, its completion as do
// gives them at its end.
func (b *Body) actGrowing(ctx context.Context, tool string, args any, traceparent string, do func() (any, any, error)) (any, error) {
	return b.actCore(ctx, "", tool, args, traceparent, do)
}

func (b *Body) actCore(ctx context.Context, thing, tool string, args any, traceparent string, do func() (any, any, error)) (any, error) {
	b.actLock.Lock()
	defer b.actLock.Unlock()
	if ctx.Err() != nil {
		return nil, errGivenUp
	}
	if b.asleep() && (thing != "" || tool != wakeUp) {
		return nil, errAsleep // it fell asleep while the act waited its turn
	}
	actID := uuid.NewString()
	started := time.Now()
	start := map[string]any{"act_id": actID, "tool": tool, "args": args, "started_at": stamp(started)}
	if thing != "" {
		start["thing"] = thing
	}
	// Told before it is done, so a listener knows the body is busy (the
	// mouth saying a phrase) while it is.
	if perr := b.publish(context.WithoutCancel(ctx), events.Event{Type: actStart, Subject: b.Cfg.ID.String(),
		Data: start, Traceparent: traceparent, Time: started}); perr != nil {
		b.Counts.Errors.Add(1)
		b.Log.Warn("act: its start not recorded on the stream", "tool", tool, "err", perr.Error())
	}
	result, args, err := do()
	ended := time.Now()
	b.Counts.Acts.Add(1)
	data := map[string]any{
		"act_id": actID, "tool": tool, "args": args, "result": result, "is_error": err != nil,
		"started_at": stamp(started), "ended_at": stamp(ended),
	}
	if thing != "" {
		data["thing"] = thing
	}
	if err != nil {
		b.Counts.ActErrs.Add(1)
		data["result"] = nil
		data["error"] = err.Error()
	}
	attrs := []any{"tool", tool, "args", args, "result", result, "is_error", err != nil, "act_ms", ended.Sub(started).Milliseconds()}
	if thing != "" {
		attrs = append([]any{"thing", thing}, attrs...)
	}
	b.Log.Info("act", attrs...)
	if perr := b.publish(context.WithoutCancel(ctx), events.Event{Type: actComplete, Subject: b.Cfg.ID.String(),
		Data: data, Traceparent: traceparent, Time: ended}); perr != nil {
		b.Counts.Errors.Add(1)
		b.Log.Warn("act: not recorded on the stream", "tool", tool, "err", perr.Error())
	}
	return result, err
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// stopPhrase calls speaking's stop on the phrase's session: what plays is
// cut, and its speak-complete says cancelled and how much was spoken.
func (b *Body) stopPhrase(session string) error {
	b.Log.Info("mouth: the phrase is cancelled, stopped", "session", session)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := b.speaking.Call(ctx, "stop", map[string]any{"session_id": session}, "", nil)
	if err != nil {
		b.Counts.Errors.Add(1)
		b.Log.Warn("mouth: stop failed", "session", session, "err", err.Error())
	}
	return err
}

// openInputBound is how long a start-of-input of another is taken as open
// with no recognition-complete after it: hearing closes an utterance at its
// HEARING_MAX_UTTERANCE (25 s by default), one begun in words at its
// HEARING_WORDS_TIMEOUT (2 min), and always reports it, so this is only
// against a report lost. A host whose phrases may take longer than that (its
// SpeakTimeout) takes another's to do so too.
const openInputBound = 130 * time.Second

func (b *Body) inputBound() time.Duration {
	return max(openInputBound, b.Cfg.SpeakTimeout+10*time.Second)
}

// startOfInput is the reflex of a body whose spec has barge_in (UNIT-218),
// MRCP's (RFC 6787 §8.8): a speechrecog.start-of-input of its ear's session
// from a source other than its own mouth is someone else beginning to speak.
// It is kept open until its recognition-complete (UNIT-231), so no phrase
// starts over it; and while a phrase plays it makes the body call speaking's
// barge_in_occurred on that phrase's session, once. The phrase's
// speak-complete then says barge-in and how much was spoken, and
// speak_aloud answers it as it came. Its own voice heard back on the line
// keeps its mouth's SSRC, or the name its mouth goes by, so it does not cut
// itself.
func (b *Body) startOfInput(data string) {
	if !b.Cfg.BargeIn || b.speaking == nil {
		return
	}
	var d struct {
		Source    string `json:"source"`
		RequestID string `json:"request_id"`
	}
	_ = json.Unmarshal([]byte(data), &d)
	if b.ownVoice(d.Source) {
		return
	}
	b.mu.Lock()
	if d.RequestID != "" {
		if b.talking == nil {
			b.talking = map[string]openInput{}
		}
		b.talking[d.RequestID] = openInput{source: d.Source, since: time.Now()}
		b.inputsTurned()
	}
	b.mu.Unlock()
	b.bargeIn("source " + d.Source)
}

// endOfInput closes the input a recognition-complete names; data empty
// closes every one (the ear's session ended).
func (b *Body) endOfInput(data string) {
	if !b.Cfg.BargeIn {
		return
	}
	var d struct {
		RequestID string `json:"request_id"`
	}
	_ = json.Unmarshal([]byte(data), &d)
	b.mu.Lock()
	defer b.mu.Unlock()
	if data == "" {
		b.talking = nil
		b.inputsTurned()
		return
	}
	if _, open := b.talking[d.RequestID]; open {
		delete(b.talking, d.RequestID)
		b.inputsTurned()
	}
}

// othersTalking says whether another's speech input is open on the ear of a
// body with barge_in; one open past inputBound is forgotten.
func (b *Body) othersTalking() bool {
	if !b.Cfg.BargeIn {
		return false
	}
	who, _, _ := b.inputs()
	return len(who) > 0
}

// bargeIn calls speaking's barge_in_occurred on the phrase playing, once
// per phrase; none playing, nothing.
func (b *Body) bargeIn(why string) {
	b.mu.Lock()
	session := b.playing
	if session == "" || b.cut {
		b.mu.Unlock()
		return
	}
	b.cut = true
	b.mu.Unlock()
	b.Counts.BargeIns.Add(1)
	b.Log.Info("mouth: barge-in, the phrase is cut", "session", session, "why", why)
	// Not on the host's reader, which reads for every body.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := b.speaking.Call(ctx, "barge_in_occurred", map[string]any{"session_id": session}, "", nil); err != nil {
			b.Counts.Errors.Add(1)
			b.Log.Warn("mouth: barge_in_occurred failed", "session", session, "err", err.Error())
		}
	}()
}

// mouthSource is the mouth's SSRC as hearing names a source: 8 lowercase
// hex digits.
func (b *Body) mouthSource() string {
	return fmt.Sprintf("%08x", voiceSSRC(b.Cfg.ID.String()))
}

// ownVoice says whether a source hearing names is this body's own mouth: by
// its SSRC, or by a name it goes by to a target (Pair's as).
func (b *Body) ownVoice(source string) bool {
	if source == b.mouthSource() {
		return true
	}
	o := b.organs.mouth
	if o == nil || source == "" {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, t := range o.targets {
		if t.as == source {
			return true
		}
	}
	return false
}
