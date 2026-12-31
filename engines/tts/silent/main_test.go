package main

import (
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func ask(t *testing.T, url, body string) (int, http.Header, []byte) {
	t.Helper()
	resp, err := http.Post(url+"/v1/audio/speech", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, raw
}

func TestSpeechIsSilenceOfTheTextsLength(t *testing.T) {
	srv := httptest.NewServer(handler())
	defer srv.Close()
	const text = "Good evening, Olaf, is it still snowing outside?"
	code, h, wav := ask(t, srv.URL, `{"model":"silent","voice":"any","input":"`+text+`","response_format":"wav"}`)
	if code != http.StatusOK || h.Get("Content-Type") != "audio/wav" {
		t.Fatalf("%d %v", code, h)
	}
	if string(wav[:4]) != "RIFF" || string(wav[8:16]) != "WAVEfmt " || string(wav[36:40]) != "data" ||
		int(binary.LittleEndian.Uint32(wav[4:])) != len(wav)-8 || int(binary.LittleEndian.Uint32(wav[40:])) != len(wav)-44 {
		t.Fatalf("not a WAV: % x", wav[:44])
	}
	seconds := float64(len(wav)-44) / 2 / float64(binary.LittleEndian.Uint32(wav[24:]))
	if want := saying(text).Seconds(); seconds < want-0.001 || seconds > want+0.001 {
		t.Errorf("%.3f s, want %.3f", seconds, want)
	}
	for _, b := range wav[44:] {
		if b != 0 {
			t.Fatal("not silent")
		}
	}
}

func TestSpeechRefused(t *testing.T) {
	srv := httptest.NewServer(handler())
	defer srv.Close()
	for name, c := range map[string]struct {
		body string
		want int
	}{
		"not JSON":      {`hello`, 400},
		"no input":      {`{"voice":"any"}`, 400},
		"another voice": {`{"voice":"ru_vera","input":"Hi"}`, 400},
		"mp3":           {`{"voice":"any","input":"Hi","response_format":"mp3"}`, 400},
		"endless":       {`{"voice":"any","input":"` + strings.Repeat("a", maxBody) + `"}`, 413},
	} {
		if code, _, raw := ask(t, srv.URL, c.body); code != c.want || !strings.Contains(string(raw), `"message"`) {
			t.Errorf("%s: %d %s, want %d", name, code, raw, c.want)
		}
	}
}
