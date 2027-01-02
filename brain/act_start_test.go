package brain

import (
	"strings"
	"testing"
	"time"
)

// UNIT-230: a body tells an act's start (body.act-start, body CONTRACT
// §2.2) before its act-complete. The brain reads no new type: the start is
// ignored and counted as any type it does not read (§2.1), and the act is
// perceived once, by its completion.
func TestBodyActStartIsIgnoredAndCounted(t *testing.T) {
	t.Parallel()
	ev, err := ParseEvent(fields(t, "/bodies/a", "body.act-start", map[string]any{
		"act_id": "4a1e…", "tool": "speak_aloud", "args": map[string]any{"text": "hi"}, "started_at": stamp(ms(0)),
	}), ms(0))
	if err != nil || ev.Kind != Ignored {
		t.Fatalf("%+v %v", ev, err)
	}

	r := newRig(t, func(c *Config) { c.MaxWait = 200 * time.Millisecond })
	now := time.Now().UTC()
	r.send("/bodies/a", "body.act-start", map[string]any{"act_id": "act-1", "tool": "speak_aloud",
		"args": map[string]any{"text": "who is there?"}, "started_at": stamp(now)})
	r.send("/bodies/a", "body.act-complete", map[string]any{"act_id": "act-1", "tool": "speak_aloud",
		"args": map[string]any{"text": "who is there?"}, "result": map[string]any{"spoken": "who is there?"},
		"started_at": stamp(now), "ended_at": stamp(now.Add(time.Second))})

	eventually(t, "one thought", func() bool { return len(r.model.got()) == 1 })
	time.Sleep(300 * time.Millisecond)
	parts := userParts(t, r.model.got()[0])
	text := ""
	for _, p := range parts {
		s, _ := p["text"].(string)
		text += s
	}
	if len(r.model.got()) != 1 || strings.Count(text, "did speak_aloud") != 1 {
		t.Fatalf("thoughts %d: %q", len(r.model.got()), text)
	}
	if c := r.mind.Counts; c.Ignored.Load() != 1 {
		t.Fatalf("counts %v", c.Snapshot())
	}
}
