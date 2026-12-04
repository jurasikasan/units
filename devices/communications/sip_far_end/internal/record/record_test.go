package record

import (
	"bytes"
	"testing"

	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/fixture"
)

func read(t *testing.T, kind string) *Record {
	t.Helper()
	data, err := fixture.Leg(kind)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := Read(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestEarlyMediaThenAnswer(t *testing.T) {
	rec := read(t, "early_answer")
	if len(rec.Provisional) != 1 || rec.Provisional[0].Status != 183 || !rec.Provisional[0].SDP || rec.Provisional[0].AtMs != fixture.EarlyAt {
		t.Fatalf("provisional %+v: want one 183 with SDP at %d ms (100 Trying left out)", rec.Provisional, fixture.EarlyAt)
	}
	if !rec.Answered() || rec.Final.AtMs != fixture.AnswerAt {
		t.Fatalf("final %+v: want 200 at %d ms", rec.Final, fixture.AnswerAt)
	}
	if rec.HangupBy != ByFarEnd || rec.HangupMs == nil || *rec.HangupMs != fixture.HangupAt {
		t.Fatalf("hangup %q %v: want the far end at %d ms", rec.HangupBy, rec.HangupMs, fixture.HangupAt)
	}
	if rec.Media == nil || rec.Media.Formats[0] != "8" {
		t.Fatalf("media %+v: want PCMA first", rec.Media)
	}
	want := (fixture.HangupAt - fixture.EarlyAt) / 20
	if rec.AudioPackets != want || rec.AudioMs == nil || *rec.AudioMs != fixture.EarlyAt {
		t.Fatalf("audio %d packets from %v: want %d from %d ms", rec.AudioPackets, rec.AudioMs, want, fixture.EarlyAt)
	}
}

func TestRefused(t *testing.T) {
	rec := read(t, "refused_503")
	if len(rec.Provisional) != 0 {
		t.Fatalf("provisional %+v: want none", rec.Provisional)
	}
	if rec.Final == nil || rec.Final.Status != 503 || rec.Final.AtMs != fixture.RefusedAt || rec.Final.Reason == "" {
		t.Fatalf("final %+v: want 503 at %d ms with its Reason", rec.Final, fixture.RefusedAt)
	}
	if rec.AudioPackets != 0 || rec.HangupMs != nil {
		t.Fatalf("audio %d, hangup %v: want neither", rec.AudioPackets, rec.HangupMs)
	}
}

func TestCancelledIsNoFinal(t *testing.T) {
	rec := read(t, "cancelled")
	if len(rec.Provisional) != 1 || rec.Provisional[0].Status != 180 || rec.Provisional[0].SDP {
		t.Fatalf("provisional %+v: want one 180 without SDP", rec.Provisional)
	}
	if rec.CancelMs == nil || *rec.CancelMs != fixture.CancelAt {
		t.Fatalf("cancel %v: want %d ms", rec.CancelMs, fixture.CancelAt)
	}
	if rec.Final != nil {
		t.Fatalf("final %+v: the 487 answers the CANCEL, it is not the far end's own", rec.Final)
	}
}

func TestNoInvite(t *testing.T) {
	if _, err := FromDatagrams(nil); err == nil {
		t.Fatal("a capture without an INVITE read as a call")
	}
}
