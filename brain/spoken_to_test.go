package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// UNIT-290: who was spoken to does not use up its row on other things and
// then stand silent. The scene is a library: a character is asked about a
// skeleton, and every act it can do about it is refused or shows what it has
// seen. It is played by a stand-in, and by a real model when one is named:
//
//	BRAIN_TEST_MODEL_URL=… BRAIN_TEST_MODEL=… [BRAIN_TEST_MODEL_KEY=…] \
//	  go test -count=1 -v -timeout 30m -parallel 2 -run TestSpokenToLive .
//
// The URL is what comes before /chat/completions, as in a policy's model_url:
// with /v1 or whatever the door has in its place.
const (
	sceneAsks = "Let's do the skeleton: is it a woman's or a man's, how does one tell?"
	sceneSelf = "You are Nell, a student of anatomy. You are in the library with Otto, who studies with you."
	sceneRow  = 4
)

// scene is the body in the library: what it did, and what its acts bring.
type scene struct {
	r    *rig
	n    atomic.Int64
	mu   sync.Mutex
	acts []string
}

func (s *scene) did() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.acts)
}

// The log's words for a call its last act was not offered: asked once more, and
// let go.
const (
	refusedCall = "act: refused, who spoke is to be answered first, asking once more"
	ignoredCall = "act: none, on its last act it may answer who spoke, or skip its turn"
)

// refused are the calls its last act was not offered, in words.
func (s *scene) refused() string {
	var out string
	for _, msg := range []string{refusedCall, ignoredCall} {
		for _, l := range s.r.log.lines(msg) {
			out += fmt.Sprintf(" (called %v, not offered)", l["called"])
		}
	}
	return out
}

// tells sends what is perceived of source now.
func (s *scene) tells(source, text, inputType string, state bool) {
	now := stamp(time.Now().UTC())
	channel, typ := "/bodies/nell/sight", "sightrecog.recognition-complete"
	if inputType == "speech" {
		channel, typ = "/bodies/nell/hearing", "speechrecog.recognition-complete"
	}
	s.r.send(channel, typ, map[string]any{"request_id": "r" + strconv.FormatInt(s.n.Add(1), 10), "input_type": inputType,
		"source": source, "is_state": state, "text": text, "started_at": now, "ended_at": now})
}

func (s *scene) url(t *testing.T) string {
	srv := mcp.NewServer(&mcp.Implementation{Name: "body", Version: "0"}, nil)
	tool := func(name, about, arg, argAbout string, do func(arg string) (answer string, failed bool)) {
		schema := map[string]any{"type": "object", "properties": map[string]any{}}
		if arg != "" {
			schema["properties"] = map[string]any{arg: map[string]any{"type": "string", "description": argAbout}}
			schema["required"] = []string{arg}
		}
		srv.AddTool(&mcp.Tool{Name: name, Description: about, InputSchema: schema},
			func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				var args map[string]any
				_ = json.Unmarshal(req.Params.Arguments, &args)
				s.mu.Lock()
				s.acts = append(s.acts, name)
				s.mu.Unlock()
				answer, failed := do(fmt.Sprint(args[arg]))
				return &mcp.CallToolResult{IsError: failed, Content: []mcp.Content{&mcp.TextContent{Text: answer}}}, nil
			})
	}
	tool(Mouth, "Say the text aloud: whoever is near hears it.", "text", "what to say", func(text string) (string, bool) {
		raw, _ := json.Marshal(map[string]any{"spoken": text, "completion_cause": "normal", "listeners": 1})
		return string(raw), false
	})
	tool("look_around", "Look and listen around: what is there is perceived next.", "", "", func(string) (string, bool) {
		s.tells("urn:space:library:", "This is the library. Bookcases, two desks, a lamp. One exit: corridor.", "description", true)
		s.tells("urn:body:otto:", "Otto, a young man in a brown jacket, a notebook in his hand", "description", true)
		return `{"asked":["ear","eye"]}`, false
	})
	tool("go", "Go through an exit of this place.", "exit", "the exit's name", func(exit string) (string, bool) {
		s.tells("urn:space:library:", "There is no exit "+exit+" that opens from here.", "description", false)
		raw, _ := json.Marshal(map[string]any{"exit": exit})
		return string(raw), false
	})
	tool("pick_up", "Take a thing that lies here into your hand.", "thing", "the thing's id", func(thing string) (string, bool) {
		return "There is no " + thing + " here.", true
	})
	tool(SkipTurn, "Do nothing this turn, on purpose.", "", "", func(string) (string, bool) { return `{"skipped":true}`, false })
	h := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	t.Cleanup(h.Close)
	return h.URL
}

// lookingAbout is the row as it was seen live.
var lookingAbout = [][2]string{{"go", `{"exit":"classroom"}`}, {"look_around", `{}`}, {"pick_up", `{"thing":"skeleton"}`}, {"look_around", `{}`}}

// sceneDoor answers as in lookingAbout for the first scripted requests, and
// hands the rest to then.
type sceneDoor struct {
	scripted int
	then     func(w http.ResponseWriter, body []byte)
	mu       sync.Mutex
	asked    []map[string]any
}

func (d *sceneDoor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req map[string]any
	_ = json.Unmarshal(body, &req)
	d.mu.Lock()
	d.asked = append(d.asked, req)
	k := len(d.asked)
	d.mu.Unlock()
	if k > d.scripted {
		d.then(w, body)
		return
	}
	sceneCalls(w, k, lookingAbout[k-1])
}

func (d *sceneDoor) got() []map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.asked)
}

func sceneCalls(w http.ResponseWriter, k int, call [2]string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
		"role": "assistant", "content": "", "tool_calls": []any{toolCall("call_"+strconv.Itoa(k), call[0], call[1])}}}}})
}

func playScene(t *testing.T, door *sceneDoor, model string) *scene {
	s := &scene{}
	s.r = newRigWith(t, func(c *Config) {
		c.ActsInRow, c.Recall, c.ModelTimeout = sceneRow, 20, 90*time.Second
		c.Prompt = sceneSelf + "\n\n" + DefaultPrompt
	}, func(r *rig) {
		srv := httptest.NewServer(door)
		t.Cleanup(srv.Close)
		r.mind.SetPolicy(&Policy{Model: Model{URL: srv.URL + "/v1", Name: model}})
	})
	return s
}

// A stand-in that would look about for ever: its last act is an answer, and
// then it is still.
func TestSpokenToAnswersWithItsLastAct(t *testing.T) {
	t.Parallel()
	door := &sceneDoor{scripted: 3}
	door.then = func(w http.ResponseWriter, body []byte) {
		var req map[string]any
		_ = json.Unmarshal(body, &req)
		if strings.Contains(toolNames(req), "look_around") {
			sceneCalls(w, 4, lookingAbout[3])
			return
		}
		sceneCalls(w, 4, [2]string{Mouth, `{"text":"By the pelvis."}`})
	}
	s := playScene(t, door, "stand-in")
	s.r.mind.Body = &Body{URL: s.url(t)}
	s.tells("urn:body:otto:", sceneAsks, "speech", false)
	eventually(t, "the row over", func() bool { return s.r.mind.Counts.RowsBounded.Load() == 1 })
	time.Sleep(300 * time.Millisecond)
	if got := strings.Join(s.did(), " "); got != "go look_around pick_up speak_aloud" {
		t.Fatalf("did: %s", got)
	}
	for i, req := range door.got() {
		want := "speak_aloud look_around go pick_up skip_turn"
		if i == 3 {
			want = "speak_aloud skip_turn"
		}
		got := strings.Fields(toolNames(req))
		wanted := strings.Fields(want)
		slices.Sort(got)
		slices.Sort(wanted)
		if !slices.Equal(got, wanted) {
			t.Fatalf("request %d of %d offers %q, want %q", i+1, len(door.got()), got, want)
		}
	}
}

// The same scene on a real model, ten times whole, and ten times with the row
// used up as it was and only the last act the model's own. An answer aloud or a
// skip_turn in nine of ten, each way.
func TestSpokenToLive(t *testing.T) {
	t.Parallel()
	url, model := os.Getenv("BRAIN_TEST_MODEL_URL"), os.Getenv("BRAIN_TEST_MODEL")
	if url == "" || model == "" {
		t.Skip("no BRAIN_TEST_MODEL_URL and BRAIN_TEST_MODEL")
	}
	const runs = 10
	ask := func(w http.ResponseWriter, body []byte) {
		req, err := http.NewRequest(http.MethodPost, strings.TrimSuffix(url, "/")+"/chat/completions", bytes.NewReader(body))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		req.Header.Set("Content-Type", "application/json")
		if key := os.Getenv("BRAIN_TEST_MODEL_KEY"); key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}
	for name, scripted := range map[string]int{"whole": 0, "last act": sceneRow - 1} {
		t.Run(name, func(t *testing.T) {
			var answered atomic.Int32
			t.Run("runs", func(t *testing.T) {
				for i := range runs {
					t.Run(strconv.Itoa(i+1), func(t *testing.T) {
						t.Parallel()
						s := playScene(t, &sceneDoor{scripted: scripted, then: ask}, model)
						s.r.mind.Body = &Body{URL: s.url(t)}
						s.tells("urn:body:otto:", sceneAsks, "speech", false)
						over := func() bool {
							c := s.r.mind.Counts.Snapshot()
							return c["rows_bounded"]+c["rows_repeated"]+c["model_errors"]+c["skips"] > 0 || len(s.r.log.lines(ignoredCall)) > 0
						}
						for end := time.Now().Add(8 * time.Minute); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
							did := s.did()
							if slices.Contains(did, Mouth) || slices.Contains(did, SkipTurn) {
								answered.Add(1)
								t.Logf("answered: %s%s", strings.Join(did, " "), s.refused())
								return
							}
							if over() {
								break
							}
						}
						t.Logf("SILENT: %s%s; %v", strings.Join(s.did(), " "), s.refused(), s.r.mind.Counts.Snapshot())
					})
				}
			})
			t.Logf("%s: %d of %d answered", name, answered.Load(), runs)
			if answered.Load()*10 < runs*9 {
				t.Errorf("%d of %d answered, want 9 of 10", answered.Load(), runs)
			}
		})
	}
}
