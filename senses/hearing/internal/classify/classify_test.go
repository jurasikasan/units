package classify

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClassify(t *testing.T) {
	var topK, model string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/classifications" {
			http.NotFound(w, r)
			return
		}
		if _, _, err := r.FormFile("file"); err != nil {
			http.Error(w, "no file", http.StatusBadRequest)
			return
		}
		topK, model = r.FormValue("top_k"), r.FormValue("model")
		_, _ = io.WriteString(w, `{"object":"list","data":[{"index":137,"label":"Music","score":0.77},{"index":0,"label":"Speech","score":0.1}],"model":"ced"}`)
	}))
	defer srv.Close()
	r, err := Classify(context.Background(), Door{URL: srv.URL + "/v1", Model: "sound"}, nil, make([]int16, 100), 5)
	if err != nil {
		t.Fatal(err)
	}
	if r.Model != "ced" || len(r.Scores) != 2 || r.Scores[0].Class != "Music" || r.Scores[0].Score != 0.77 {
		t.Fatalf("%+v", r)
	}
	if topK != "5" || model != "sound" {
		t.Fatalf("asked top_k %q model %q", topK, model)
	}
}

func TestClassifyFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "boom", http.StatusBadGateway) }))
	defer srv.Close()
	if _, err := Classify(context.Background(), Door{URL: srv.URL}, nil, make([]int16, 10), 5); err == nil {
		t.Fatal("no error")
	}
}
