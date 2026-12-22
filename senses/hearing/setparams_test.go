package hearing

import (
	"strings"
	"testing"
	"time"
)

// takeAsked returns the languages STT was asked with since the last call.
func (f *sttFake) takeAsked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	asked := f.asked
	f.asked = nil
	return asked
}

func wantAsked(t *testing.T, asked []string, lang string) {
	t.Helper()
	if len(asked) == 0 {
		t.Fatalf("STT was not asked, want language %q", lang)
	}
	for _, a := range asked {
		if a != lang {
			t.Fatalf("STT got %q, want language %q", asked, lang)
		}
	}
}

// A live session's language changed over MCP holds from the next utterance;
// cleared, none goes to STT; one sender's packets to one audio_in throughout.
func TestSetParamsChangesTheLanguageOfALiveSession(t *testing.T) {
	h := newHarness(t, nil)
	cs := connectMCP(t, h.svc)
	res := callTool(t, cs, "open", map[string]any{"speech_language": "ru"})
	sc := res.StructuredContent.(map[string]any)
	id, addr := sc["session_id"].(string), sc["audio_in"].(string)
	s := newSender(t, addr, 0xA11CE)
	utter := func(n int) Event {
		s.tone(0, 8000, 0, 0.6)
		s.silence(0, 0, 0.6)
		return h.waitType(t, TypeRecognitionComplete, n, 5*time.Second)[n-1]
	}
	set := func(lang string) {
		if res := callTool(t, cs, "set_params", map[string]any{"session_id": id, "speech_language": lang}); res.IsError {
			t.Fatalf("set_params %q: %s", lang, toolText(t, res))
		}
	}

	h.stt.mu.Lock()
	h.stt.lang = "ru"
	h.stt.mu.Unlock()
	utter(1)
	wantAsked(t, h.stt.takeAsked(), "ru")

	set("en")
	h.stt.mu.Lock()
	h.stt.lang = "en"
	h.stt.mu.Unlock()
	if ev := utter(2); ev.Data["language"] != "en" || ev.Subject != id {
		t.Fatalf("after en: %+v of %s, want language en of %s", ev.Data, ev.Subject, id)
	}
	wantAsked(t, h.stt.takeAsked(), "en")

	set("")
	utter(3)
	wantAsked(t, h.stt.takeAsked(), "")
	h.closeAndWait(t, id)
}

// An utterance in progress keeps the language it began with.
func TestSetParamsLeavesTheUtteranceInProgress(t *testing.T) {
	h := newHarness(t, nil)
	id, addr := h.openWith(t, Options{Language: "ru"})
	s := newSender(t, addr, 0xA11CE)
	s.tone(0, 8000, 0, 0.6)
	h.waitType(t, TypeStartOfInput, 1, 5*time.Second)
	if err := h.svc.SetLanguage(id, "en"); err != nil {
		t.Fatal(err)
	}
	s.tone(0, 8000, 0, 0.4)
	s.silence(0, 0, 0.6)
	h.waitType(t, TypeRecognitionComplete, 1, 5*time.Second)
	wantAsked(t, h.stt.takeAsked(), "ru")
	s.tone(0, 8000, 0, 0.6)
	s.silence(0, 0, 0.6)
	h.waitType(t, TypeRecognitionComplete, 2, 5*time.Second)
	wantAsked(t, h.stt.takeAsked(), "en")
	h.closeAndWait(t, id)
}

func TestSetParamsErrors(t *testing.T) {
	h := newHarness(t, nil)
	cs := connectMCP(t, h.svc)
	id, _ := h.open(t)
	refused := func(args map[string]any, code string) {
		t.Helper()
		res := callTool(t, cs, "set_params", args)
		if !res.IsError || !strings.HasPrefix(toolText(t, res), code) {
			t.Fatalf("%v: %q, want %s", args, toolText(t, res), code)
		}
	}
	refused(map[string]any{"session_id": id}, "bad_argument")
	refused(map[string]any{"session_id": "hr-00000000", "speech_language": "en"}, "unknown_session")
	h.closeAndWait(t, id)
	refused(map[string]any{"session_id": id, "speech_language": "en"}, "unknown_session")
}
