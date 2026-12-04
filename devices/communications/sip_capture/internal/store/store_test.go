package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"
)

func TestName(t *testing.T) {
	n := Name(time.Date(2026, 12, 5, 10, 1, 2, 345e6, time.FixedZone("x", 3600)), "a1b2/c3@host:5070")
	if n != "20261205T090102.345Z-a1b2_c3_host_5070.pcap" {
		t.Errorf("name = %s", n)
	}
	// artifact_store's own alphabet for a name
	if !regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,254}$`).MatchString(Name(time.Now(), string(make([]byte, 400)))) {
		t.Error("a long Call-ID breaks the store's name alphabet")
	}
}

func TestPut(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if r.Method != http.MethodPut || r.URL.Path != "/v1/captures/x.pcap" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		s := sha256.Sum256(b)
		_, _ = w.Write([]byte(`{"name":"x.pcap","sha256":"` + hex.EncodeToString(s[:]) + `"}`))
	}))
	defer srv.Close()
	got, err := Client{Base: srv.URL + "/", Space: "captures", HTTP: srv.Client()}.Put(context.Background(), "x.pcap", []byte("pcap"))
	if err != nil {
		t.Fatal(err)
	}
	s := sha256.Sum256([]byte("pcap"))
	want := hex.EncodeToString(s[:])
	if got.Sha256 != want || got.URL != srv.URL+"/v1/_sha256/"+want || got.Bytes != 4 || calls != 2 {
		t.Errorf("got %+v after %d calls", got, calls)
	}
}
