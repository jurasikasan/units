package voice

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbedAsksAndReads(t *testing.T) {
	var gotModel, gotAuth string
	var wavLen int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/embeddings" {
			http.NotFound(w, r)
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "no file", 400)
			return
		}
		raw, _ := io.ReadAll(f)
		wavLen = len(raw)
		gotModel, gotAuth = r.FormValue("model"), r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.6,0.8]}],"model":"campplus"}`)
	}))
	defer srv.Close()
	e, err := Embed(context.Background(), Door{URL: srv.URL + "/v1/", Key: "k", Model: "voice"}, nil, make([]int16, 1600))
	if err != nil {
		t.Fatal(err)
	}
	if e.Model != "campplus" || len(e.Vector) != 2 || e.Vector[1] != 0.8 {
		t.Fatalf("got %+v", e)
	}
	if gotModel != "voice" || gotAuth != "Bearer k" || wavLen != 44+3200 {
		t.Fatalf("asked model %q auth %q wav %d", gotModel, gotAuth, wavLen)
	}
}

func TestEmbedFailures(t *testing.T) {
	for name, answer := range map[string]func(http.ResponseWriter){
		"5xx":      func(w http.ResponseWriter) { http.Error(w, "boom", 500) },
		"no data":  func(w http.ResponseWriter) { _, _ = io.WriteString(w, `{"data":[]}`) },
		"not json": func(w http.ResponseWriter) { _, _ = io.WriteString(w, `nope`) },
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { answer(w) }))
			defer srv.Close()
			if _, err := Embed(context.Background(), Door{URL: srv.URL, Model: "m"}, nil, make([]int16, 10)); err == nil {
				t.Fatal("no error")
			} else if name == "5xx" && !strings.Contains(err.Error(), "500") {
				t.Fatalf("error %v does not name the status", err)
			}
		})
	}
}
