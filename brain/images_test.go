package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// routerDoor is LiteLLM as v1.108.0 answers (probed, CONTRACT §2.3): GET
// /v1/model/info lists the key's deployments, one item each, a group's
// sharing its model_name, supports_vision true, false or null; a wrong key
// is 401. Chat completions go to the fake model — refused 400 when they
// carry a picture to a group with a deployment the router knows does not
// see, as a text-only model does.
type routerDoor struct {
	model *fakeModel
	key   string
	// deployments: model_name → supports_vision of each (nil: unset).
	deployments map[string][]*bool
	asked       atomic.Int32
}

func yes() *bool { b := true; return &b }
func no() *bool  { b := false; return &b }

func (d *routerDoor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/v1/model/info" {
		d.asked.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+d.key {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"Authentication Error, Invalid API key provided.","type":"token_not_found_in_db","param":"key","code":"401"}}`)
			return
		}
		var data []any
		for name, vs := range d.deployments {
			for _, v := range vs {
				info := map[string]any{"id": name + "-id", "supports_vision": v}
				data = append(data, map[string]any{"model_name": name,
					"litellm_params": map[string]any{"model": "openai/" + name}, "model_info": info})
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		return
	}
	raw, _ := io.ReadAll(r.Body)
	var body struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(raw, &body)
	blind := false
	for _, v := range d.deployments[body.Model] {
		blind = blind || v != nil && !*v
	}
	if blind && bytes.Contains(raw, []byte(`"image_url"`)) {
		http.Error(w, `{"error":{"message":"this model does not take images"}}`, http.StatusBadRequest)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	d.model.ServeHTTP(w, r)
}

func newRouter(t *testing.T, m *fakeModel) (*routerDoor, string) {
	d := &routerDoor{model: m, key: "sk-virtual", deployments: map[string][]*bool{
		"vision": {yes()}, "chat": {nil}, "chatfalse": {no()},
		"mixed": {yes(), nil}, "split": {yes(), no()}, "both": {yes(), yes()},
	}}
	s := httptest.NewServer(d)
	t.Cleanup(s.Close)
	return d, s.URL + "/v1"
}

// The router says whether a group takes pictures: only when every deployment
// does; anything it does not say — no such group, an unset deployment, a
// key refused, a door that is not LiteLLM — is no pictures. A policy that
// says is not asked about.
func TestImagesResolvedByTheRouter(t *testing.T) {
	t.Parallel()
	d, url := newRouter(t, &fakeModel{})
	plain := httptest.NewServer(&fakeModel{}) // an engine: no /model/info
	t.Cleanup(plain.Close)
	var logged bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logged, nil))
	for _, c := range []struct {
		url, model, key string
		images          *bool
		want            bool
		by              string
	}{
		{url, "vision", "sk-virtual", nil, true, "router"},
		{url, "both", "sk-virtual", nil, true, "router"},
		{url, "chatfalse", "sk-virtual", nil, false, "router"},
		{url, "split", "sk-virtual", nil, false, "router"},
		{url, "chat", "sk-virtual", nil, false, "router: unknown"},
		{url, "mixed", "sk-virtual", nil, false, "router: unknown"},
		{url, "nosuch", "sk-virtual", nil, false, "router: unknown"},
		{url, "vision", "sk-wrong", nil, false, "router: unknown"},
		{plain.URL + "/v1", "brain", "", nil, false, "router: unknown"},
		{url, "chat", "sk-virtual", yes(), true, "policy"},
		{url, "vision", "sk-virtual", no(), false, "policy"},
	} {
		before := d.asked.Load()
		pol, err := BuildPolicy(&PolicySpec{ModelURL: c.url, Model: c.model, Key: c.key, Images: c.images})
		if err != nil {
			t.Fatal(err)
		}
		logged.Reset()
		ResolveImages(context.Background(), pol, log)
		if pol.Images != c.want || pol.ImagesBy != c.by {
			t.Errorf("%s (key %s, images %v): %v (%s); want %v (%s)", c.model, c.key, c.images, pol.Images, pol.ImagesBy, c.want, c.by)
		}
		if asked := d.asked.Load() - before; c.url == url && (c.images != nil) != (asked == 0) {
			t.Errorf("%s: the router asked %d times, the policy saying %v", c.model, asked, c.images)
		}
		var line map[string]any
		_ = json.Unmarshal(bytes.TrimSpace(logged.Bytes()), &line)
		if want := "images: " + map[bool]string{true: "true", false: "false"}[c.want] + " (" + c.by + ")"; line["msg"] != want {
			t.Errorf("%s: logged %v, want %q", c.model, line["msg"], want)
		}
	}
}

// thinkAt runs a rig whose policy is the router's group, resolved as the
// host does, and gives the model's one request after a moment of a worded
// picture, a picture with no words and a voice.
func thinkAt(t *testing.T, model string, images *bool) (*rig, map[string]any) {
	var d *routerDoor
	r := newRigWith(t, nil, func(r *rig) {
		var url string
		d, url = newRouter(t, r.model)
		pol, err := BuildPolicy(&PolicySpec{ModelURL: url, Model: model, Key: "sk-virtual", Images: images})
		if err != nil {
			t.Fatal(err)
		}
		ResolveImages(context.Background(), pol, r.mind.Log)
		r.mind.SetPolicy(pol)
	})
	worded, bare := r.store.put([]byte("\xff\xd8 olaf \xff\xd9")), r.store.put([]byte("\xff\xd8 a wall \xff\xd9"))
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.see("obs-1", "olaf, a tall man in a red cloak", now.Add(-time.Second), worded)
	r.see("obs-2", "", now.Add(-900*time.Millisecond), bare)
	r.hear("utt-1", "hello", now.Add(-time.Second), now.Add(-800*time.Millisecond))
	eventually(t, "a thought", func() bool {
		return len(r.log.lines("thought"))+len(r.log.lines("no thought: the model did not answer")) == 1
	})
	if len(r.model.got()) != 1 {
		t.Fatalf("%s: the model answered %d requests; log: %v", model, len(r.model.got()), r.log.lines("no thought: the model did not answer"))
	}
	if n := d.asked.Load(); n > 1 {
		t.Fatalf("the router asked %d times: once per policy", n)
	}
	return r, r.model.got()[0]
}

func partsOf(req map[string]any) (texts []string, images int) {
	for _, m := range req["messages"].([]any) {
		parts, ok := m.(map[string]any)["content"].([]any)
		if !ok {
			continue
		}
		for _, p := range parts {
			switch p := p.(map[string]any); p["type"] {
			case "text":
				texts = append(texts, p["text"].(string))
			case "image_url":
				images++
			}
		}
	}
	return texts, images
}

// A group that sees gets the frames; a text-only group gets the percepts in
// words — the worded picture by its words, the bare one marked so the model
// does not invent it — and thinks rather than failing on a 400. Memory keeps
// the frames either way.
func TestFramesGoOnlyToAModelThatSees(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, model string
		images      *bool
		sees        bool
	}{
		{"router: sees", "vision", nil, true},
		{"router: does not see, no 400", "chatfalse", nil, false},
		{"router: unknown", "chat", nil, false},
		{"policy says yes over the router", "chat", yes(), true},
		{"policy says no over the router", "vision", no(), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, req := thinkAt(t, c.model, c.images)
			texts, images := partsOf(req)
			joined := strings.Join(texts, "\n")
			th := r.log.lines("thought")
			if len(th) != 1 {
				t.Fatalf("no thought: %v", r.log.lines("no thought: the model did not answer"))
			}
			if c.sees {
				if images != 2 || strings.Contains(joined, PictureUnseen) || th[0]["images"] != float64(2) || th[0]["images_withheld"] != float64(0) {
					t.Fatalf("a model that sees: %d images, %v; log %v", images, texts, th[0])
				}
			} else {
				if images != 0 || th[0]["images"] != float64(0) || th[0]["images_withheld"] != float64(2) {
					t.Fatalf("a model that does not see: %d images; log %v", images, th[0])
				}
				if strings.Count(joined, PictureUnseen) != 1 || !strings.Contains(joined, "(no words) "+PictureUnseen) ||
					!strings.Contains(joined, "sight] olaf, a tall man in a red cloak\n") && !strings.HasSuffix(joined, "sight] olaf, a tall man in a red cloak") {
					t.Fatalf("the words sent: %q", joined)
				}
			}
			eventually(t, "remembered", func() bool {
				frames := 0
				for _, e := range r.threads.all() {
					content, _ := e["content"].([]any)
					for _, b := range content {
						if b.(map[string]any)["type"] == "image" {
							frames++
						}
					}
				}
				return frames == 2
			})
			for _, e := range r.threads.all() {
				content, _ := e["content"].([]any)
				for _, b := range content {
					if tx, _ := b.(map[string]any)["text"].(string); strings.Contains(tx, PictureUnseen) {
						t.Fatalf("the marker went to memory: %q", tx)
					}
				}
			}
		})
	}
}

// The host asks the router once per policy: when a brain is made, again
// when its policy changes, not when the same spec is put again. The policy
// as answered shows images as resolved and how, never the key.
func TestHostAsksTheRouterOncePerPolicy(t *testing.T) {
	t.Parallel()
	threads := httptest.NewServer(&fakeThreads{})
	t.Cleanup(threads.Close)
	d, url := newRouter(t, &fakeModel{})
	_, base := startHost(t, threads.URL)
	spec := Spec{Senses: []string{"images_test"}, Policy: &PolicySpec{ModelURL: url, Model: "vision", Key: "sk-virtual"}}
	policy := func() PolicyView {
		t.Helper()
		code, raw := call(t, http.MethodGet, base+"/brains/a/policy", nil)
		var v PolicyView
		if code != http.StatusOK || json.Unmarshal(raw, &v) != nil || v.Key != "" || strings.Contains(string(raw), "sk-virtual") {
			t.Fatalf("policy: %d %s", code, raw)
		}
		return v
	}
	if code, raw := call(t, http.MethodPut, base+"/brains/a", spec); code != http.StatusCreated {
		t.Fatalf("made: %d %s", code, raw)
	}
	if v := policy(); v.Images == nil || !*v.Images || v.ImagesBy != "router" || d.asked.Load() != 1 {
		t.Fatalf("made: %+v, asked %d", v, d.asked.Load())
	}
	if code, _ := call(t, http.MethodPut, base+"/brains/a", spec); code != http.StatusOK || d.asked.Load() != 1 {
		t.Fatalf("the same spec: %d, asked %d", code, d.asked.Load())
	}
	if code, _ := call(t, http.MethodPut, base+"/brains/a/policy", PolicySpec{ModelURL: url, Model: "chat", Key: "sk-virtual"}); code != http.StatusOK {
		t.Fatalf("policy changed: %d", code)
	}
	if v := policy(); v.Images == nil || *v.Images || v.ImagesBy != "router: unknown" || d.asked.Load() != 2 {
		t.Fatalf("changed: %+v, asked %d", v, d.asked.Load())
	}
	if code, _ := call(t, http.MethodPut, base+"/brains/a/policy", PolicySpec{ModelURL: url, Model: "chat", Key: "sk-virtual", Images: yes()}); code != http.StatusOK {
		t.Fatalf("policy says: %d", code)
	}
	if v := policy(); v.Images == nil || !*v.Images || v.ImagesBy != "policy" || d.asked.Load() != 2 {
		t.Fatalf("the policy says: %+v, asked %d", v, d.asked.Load())
	}
}
