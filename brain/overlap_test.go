package brain

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// longBody is a body whose acts take a while: speak_aloud answers after
// 400 ms with the whole phrase, or cut (barge-in) after its first words;
// walk takes as long.
type longBody struct{ cut bool }

func (f *longBody) server(t *testing.T) *httptest.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "body", Version: "0"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "speak_aloud", Description: "Say something aloud."},
		func(_ context.Context, _ *mcp.CallToolRequest, in struct {
			Text string `json:"text"`
		}) (*mcp.CallToolResult, map[string]any, error) {
			time.Sleep(400 * time.Millisecond)
			if f.cut {
				return nil, map[string]any{"spoken": strings.Join(strings.Fields(in.Text)[:3], " "), "completion_cause": "barge-in", "listeners": 1}, nil
			}
			return nil, map[string]any{"spoken": in.Text, "completion_cause": "normal", "listeners": 1}, nil
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "walk", Description: "Walk on."},
		func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, map[string]any, error) {
			time.Sleep(400 * time.Millisecond)
			return nil, map[string]any{"walked": true}, nil
		})
	s := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	t.Cleanup(s.Close)
	return s
}

const phrase = "Hello, I am calling from the phone company about your contract, and I need your number to go on, please."

// toldDuring runs a first thought whose answer is first, hears «Алло, кто
// это?» while its act (or, with no body, its model) is in flight, and
// gives that percept's line in the next thought's request and in memory.
func toldDuring(t *testing.T, body *longBody, first map[string]any) (asked, remembered string) {
	t.Helper()
	r := newRigWith(t, nil, func(r *rig) {
		r.model.answer = func(k int) map[string]any {
			if k == 1 {
				return first
			}
			return map[string]any{"role": "assistant", "content": ""}
		}
		if body != nil {
			r.mind.Body = &Body{URL: body.server(t).URL}
		} else {
			r.model.delay = 400 * time.Millisecond
		}
	})
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.hear("utt-1", "Алло?", now.Add(-time.Second), now.Add(-500*time.Millisecond))
	if body != nil {
		eventually(t, "the act in flight", func() bool { return len(r.log.lines("thought")) == 1 })
	} else {
		eventually(t, "the model asked", func() bool { return r.model.inFlight.Load() == 1 })
	}
	time.Sleep(100 * time.Millisecond)
	at := time.Now().UTC()
	r.hear("utt-2", "Алло, кто это?", at.Add(-50*time.Millisecond), at)
	eventually(t, "the next thought", func() bool { return len(r.model.got()) == 2 })
	texts := userTexts(r.model.got()[1])
	asked = texts[len(texts)-1]
	eventually(t, "remembered", func() bool { return strings.Contains(memoryText(r), "кто это") })
	for _, l := range strings.Split(memoryText(r), "\n") {
		if strings.Contains(l, "кто это") {
			remembered = l
		}
	}
	return asked, remembered
}

func TestToldWhileSaying(t *testing.T) {
	t.Parallel()
	asked, remembered := toldDuring(t, &longBody{}, map[string]any{"role": "assistant", "content": phrase})
	want := `(while you were saying "Hello, I am calling from the phone company about your contract, and I need your…") [`
	if !strings.HasPrefix(asked, want) || !strings.HasSuffix(asked, ` hearing] "Алло, кто это?"`) {
		t.Fatalf("told: %q", asked)
	}
	if remembered != asked {
		t.Fatalf("remembered %q, told %q", remembered, asked)
	}
}

func TestToldWhileSayingCut(t *testing.T) {
	t.Parallel()
	asked, _ := toldDuring(t, &longBody{cut: true}, map[string]any{"role": "assistant", "content": phrase})
	want := `(while you were saying "Hello, I am calling from the phone company about your contract, and I need your…", cut after "Hello, I am") [`
	if !strings.HasPrefix(asked, want) {
		t.Fatalf("told: %q", asked)
	}
}

func TestToldWhileDoing(t *testing.T) {
	t.Parallel()
	asked, _ := toldDuring(t, &longBody{}, map[string]any{"role": "assistant", "content": "",
		"tool_calls": []any{toolCall("call_1", "walk", `{}`)}})
	if !strings.HasPrefix(asked, "(while you were doing walk) [") {
		t.Fatalf("told: %q", asked)
	}
}

func TestToldWhileDeciding(t *testing.T) {
	t.Parallel()
	asked, remembered := toldDuring(t, nil, map[string]any{"role": "assistant", "content": "hm"})
	if !strings.HasPrefix(asked, "(while you were deciding what to do) [") || remembered != asked {
		t.Fatalf("told: %q, remembered %q", asked, remembered)
	}
}

// A percept that overlaps neither is told as ever; one that overlaps the
// act is told against the act, though it overlaps the thought too.
func TestOverlapWhichSpan(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	m := &Mind{}
	m.lastThought.start, m.lastThought.end = at, at.Add(3*time.Second)
	m.lastAct = &doneAct{start: at.Add(3 * time.Second), end: at.Add(12 * time.Second), tool: Mouth, text: "short"}
	p := func(from, to time.Duration) Percept {
		return Percept{Channel: "hearing", Text: "x", InputType: "speech", Started: at.Add(from), Ended: at.Add(to)}
	}
	for _, c := range []struct {
		p    Percept
		want string
	}{
		{p(-2*time.Second, -time.Second), ""},
		{p(13*time.Second, 14*time.Second), ""},
		{p(time.Second, 2*time.Second), "(while you were deciding what to do)"},
		{p(2*time.Second, 4*time.Second), `(while you were saying "short")`},
		{p(5*time.Second, 5*time.Second), `(while you were saying "short")`},
		{p(3*time.Second, 3*time.Second), `(while you were saying "short")`},
	} {
		if got := m.overlap(c.p); got != c.want {
			t.Errorf("%v–%v: %q, want %q", c.p.Started.Sub(at), c.p.Ended.Sub(at), got, c.want)
		}
	}
	q := p(-2*time.Second, -time.Second)
	if today.Line(q, nil) != `[09:59:58.000 hearing] "x"` {
		t.Fatalf("unchanged: %q", today.Line(q, nil))
	}
	q.While = "(while you were deciding what to do)"
	if today.Line(q, nil) != `(while you were deciding what to do) [09:59:58.000 hearing] "x"` {
		t.Fatalf("told: %q", today.Line(q, nil))
	}
	long := strings.Repeat("ab ", 40)
	if c := clipEnd(long); !strings.HasPrefix(c, "…") || len([]rune(c)) > overlapChars+1 {
		t.Fatalf("clipEnd: %q", c)
	}
}
