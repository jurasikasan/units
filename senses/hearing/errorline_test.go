package hearing

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestErrorLine(t *testing.T) {
	if got := errorLine(nil); got != "" {
		t.Fatalf("nil = %q", got)
	}
	got := errorLine(errors.New("stt stt: status 401:\n  bad key sk-secret\r\n Authorization: Bearer sk-other"), "sk-secret")
	if strings.Contains(got, "sk-secret") || strings.Contains(got, "sk-other") {
		t.Fatalf("secret in %q", got)
	}
	if strings.ContainsAny(got, "\r\n") || strings.Contains(got, "  ") {
		t.Fatalf("not one line: %q", got)
	}
	if want := "stt stt: status 401: bad key *** Authorization: Bearer ***"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	long := errorLine(errors.New(strings.Repeat("я", 500)))
	if n := utf8.RuneCountInString(long); n != maxErrorLine || !utf8.ValidString(long) {
		t.Fatalf("long: %d chars, valid %v", n, utf8.ValidString(long))
	}
}
