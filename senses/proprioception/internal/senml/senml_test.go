package senml

import (
	"testing"
	"time"
)

var now = time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

func TestBaseFieldsValuesAndTimes(t *testing.T) {
	recs, err := Parse([]byte(`[{"bn":"urn:body:a:","bt":1764237600.25,"n":"hands","v":2},
		{"bn":"urn:thing:cup:","n":"put","t":1.5,"vs":"a cup","by":"b"},
		{"bt":0,"n":"taken","t":-2.5,"vb":false,"is_state":true}]`), now)
	if err != nil || len(recs) != 3 {
		t.Fatalf("%v, %v", recs, err)
	}
	at := time.Date(2025, 11, 27, 10, 0, 0, 250e6, time.UTC)
	if r := recs[0]; r.Name != "urn:body:a:hands" || r.Kind() != "hands" || r.Source() != "urn:body:a:" || *r.Number != 2 || !r.Time.Equal(at) {
		t.Errorf("%+v", r)
	}
	if r := recs[1]; !r.HasString || r.String != "a cup" || r.By != "b" || r.Number != nil || !r.Time.Equal(at.Add(1500*time.Millisecond)) {
		t.Errorf("%+v", r)
	}
	// Under 2**28 a time is relative to when the pack arrived (RFC 8428 §4.5.3).
	if r := recs[2]; r.Bool == nil || *r.Bool || !r.IsState || !r.Time.Equal(now.Add(-2500*time.Millisecond)) {
		t.Errorf("%+v", r)
	}
}

func TestRefused(t *testing.T) {
	for _, bad := range []string{`{}`, `[{"v":1}]`, `[{"n":"hands","must_":1}]`, `[{"n":"hands","bver":11}]`, `[{"n":"hands","v":"two"}]`} {
		if _, err := Parse([]byte(bad), now); err == nil {
			t.Errorf("taken: %s", bad)
		}
	}
}
