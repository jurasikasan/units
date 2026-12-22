package record

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/fixture"
	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/sip"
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

// A move with a codec switch: the far end's PCMU before the caller's
// re-INVITE and its PCMA to the new port after it are one timeline, and the
// offer names both.
func TestMoveWithCodecSwitch(t *testing.T) {
	rec := read(t, "moved_codec")
	if !rec.Answered() || rec.Final.AtMs != fixture.MovedAnswerAt || rec.ReInvites != 1 {
		t.Fatalf("final %+v, reinvites %d: want 200 at %d ms and one re-INVITE", rec.Final, rec.ReInvites, fixture.MovedAnswerAt)
	}
	if len(rec.MediaMoves) != 1 {
		t.Fatalf("moves %+v: want one", rec.MediaMoves)
	}
	if mv := rec.MediaMoves[0]; mv.AtMs != fixture.MoveAt || mv.By != ByCaller || mv.To != fixture.MovedTo || strings.Join(mv.Formats, " ") != "8 101" {
		t.Fatalf("move %+v: want the caller's at %d ms to %s, answered 8 101", mv, fixture.MoveAt, fixture.MovedTo)
	}
	if got := strings.Join(rec.Media.Formats, " "); got != "0 101 8" {
		t.Fatalf("offer %q: want the first answer's 0 101, then 8", got)
	}
	if got := strings.Join(rec.Media.Attrs, "|"); got != "rtpmap:0 PCMU/8000|rtpmap:101 telephone-event/8000|fmtp:101 0-15|ptime:20|rtpmap:8 PCMA/8000" {
		t.Fatalf("offer attrs %q", got)
	}
	before, after := (fixture.MoveAt-fixture.MovedAnswerAt)/20, (fixture.MovedHangupAt-fixture.MoveAt-40)/20
	if rec.AudioPackets != before+after || rec.AudioMs == nil || *rec.AudioMs != fixture.MovedAnswerAt {
		t.Fatalf("audio %d packets from %v: want %d+%d from %d ms", rec.AudioPackets, rec.AudioMs, before, after, fixture.MovedAnswerAt)
	}
	for i, p := range rec.Audio {
		if i > 0 && p.At < rec.Audio[i-1].At {
			t.Fatalf("packet %d at %v before %v", i, p.At, rec.Audio[i-1].At)
		}
		want := byte(0)
		if i >= before {
			want = 8
		}
		if pt := p.Payload[1] & 0x7f; pt != want {
			t.Fatalf("packet %d at %v: PT %d, want %d", i, p.At, pt, want)
		}
	}
	if last := rec.Audio[len(rec.Audio)-1].At.Milliseconds(); last < fixture.MoveAt {
		t.Fatalf("last packet at %d ms: the audio after the move at %d ms is missing", last, fixture.MoveAt)
	}
	js, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf(`"media_moves":[{"at_ms":%d,"by":"caller","to":"%s","formats":["8","101"]}]`, fixture.MoveAt, fixture.MovedTo); !strings.Contains(string(js), want) {
		t.Fatalf("record.json %s: want %s", js, want)
	}
}

// A move without a codec change: the same audio, the offer as the first
// answer gave it.
func TestMoveSameCodec(t *testing.T) {
	rec := read(t, "moved")
	if len(rec.MediaMoves) != 1 || rec.MediaMoves[0].To != fixture.MovedTo {
		t.Fatalf("moves %+v: want one to %s", rec.MediaMoves, fixture.MovedTo)
	}
	if got := strings.Join(rec.Media.Formats, " "); got != "0 101" {
		t.Fatalf("offer %q: want 0 101 unchanged", got)
	}
	if got := len(rec.Media.Attrs); got != 4 {
		t.Fatalf("offer attrs %v: want the first answer's four", rec.Media.Attrs)
	}
	want := (fixture.MoveAt-fixture.MovedAnswerAt)/20 + (fixture.MovedHangupAt-fixture.MoveAt-40)/20
	if rec.AudioPackets != want {
		t.Fatalf("audio %d packets: want %d, before and after the move", rec.AudioPackets, want)
	}
}

// A later SDP that reuses a payload type number for another codec does not
// change what the number was offered as.
func TestReusedPayloadTypeKeepsFirstMeaning(t *testing.T) {
	first := sip.SDP{Formats: []string{"0", "101"}, Attrs: []string{"rtpmap:0 PCMU/8000", "rtpmap:101 telephone-event/8000"}}
	later := sip.SDP{Formats: []string{"101", "18"}, Attrs: []string{"rtpmap:101 G722/8000", "rtpmap:18 G729/8000", "fmtp:18 annexb=no"}}
	m := offered(first, []*exchange{{answer: &later}})
	if got := strings.Join(m.Formats, " "); got != "0 101 18" {
		t.Fatalf("formats %q: want 0 101 18", got)
	}
	if got := strings.Join(m.Attrs, "|"); got != "rtpmap:0 PCMU/8000|rtpmap:101 telephone-event/8000|rtpmap:18 G729/8000|fmtp:18 annexb=no" {
		t.Fatalf("attrs %q", got)
	}
}

// packets is how many 20 ms packets start in [from, to).
func packets(from, to int) int { return (to - from + 19) / 20 }

// The far end re-INVITEs and the caller answers with a new port, as on the
// real legs: the far end's PCMU, its PCMA still to the old port, its PCMA to
// the new one and a stray packet are one timeline; the offer adds what the
// caller answered (8), not what the far end only offered (18).
func TestFarEndMoves(t *testing.T) {
	rec := read(t, "far_moved")
	if rec.HangupBy != ByCaller || rec.HangupMs == nil || *rec.HangupMs != fixture.FarHangupAt || rec.ReInvites != 1 {
		t.Fatalf("hangup %q %v, reinvites %d: want the caller at %d ms, one re-INVITE", rec.HangupBy, rec.HangupMs, rec.ReInvites, fixture.FarHangupAt)
	}
	if len(rec.MediaMoves) != 1 {
		t.Fatalf("moves %+v: want one", rec.MediaMoves)
	}
	if mv := rec.MediaMoves[0]; mv.AtMs != fixture.FarMoveAt || mv.By != ByFarEnd || mv.To != fixture.MovedTo || strings.Join(mv.Formats, " ") != "8 101" {
		t.Fatalf("move %+v: want the far end's at %d ms, the caller to %s, answered 8 101", mv, fixture.FarMoveAt, fixture.MovedTo)
	}
	if got := strings.Join(rec.Media.Formats, " "); got != "0 101 8" {
		t.Fatalf("offer %q: want 0 101 8, no 18", got)
	}
	if got := rec.Media.Attrs[len(rec.Media.Attrs)-1]; got != "rtpmap:8 PCMA/8000" {
		t.Fatalf("offer attrs %v: want PCMA's rtpmap last", rec.Media.Attrs)
	}
	pcmu := packets(fixture.FarAnswerAt, fixture.FarSwitchAt)
	old := packets(fixture.FarSwitchAt, fixture.FarMoveAt+10)
	moved := packets(fixture.FarMoveAt+20, fixture.FarHangupAt)
	if want := pcmu + old + moved + 1; rec.AudioPackets != want {
		t.Fatalf("audio %d packets: want %d PCMU + %d PCMA to the old port + %d to the new + 1 stray", rec.AudioPackets, pcmu, old, moved)
	}
	var pts []byte
	for i, p := range rec.Audio {
		if i > 0 && p.At < rec.Audio[i-1].At {
			t.Fatalf("packet %d at %v before %v", i, p.At, rec.Audio[i-1].At)
		}
		if pt := p.Payload[1] & 0x7f; len(pts) == 0 || pts[len(pts)-1] != pt {
			pts = append(pts, pt)
		}
	}
	if want := []byte{0, 8, fixture.FarStrayPT, 8}; !bytes.Equal(pts, want) {
		t.Fatalf("payload types in turn %v: want %v", pts, want)
	}
}

// Each response keeps the SDP it had; the record's offer is the answer's.
func TestEachResponseKeepsItsSDP(t *testing.T) {
	rec := read(t, "codec_at_answer")
	if len(rec.Provisional) != 1 || rec.Provisional[0].Media == nil || rec.Final == nil || rec.Final.Media == nil {
		t.Fatalf("%+v, final %+v: want a 183 and a 200, each with its SDP", rec.Provisional, rec.Final)
	}
	for what, got := range map[string][2]string{
		"183":   {strings.Join(rec.Provisional[0].Media.Formats, " "), "8 101"},
		"200":   {strings.Join(rec.Final.Media.Formats, " "), "0 101"},
		"offer": {strings.Join(rec.Media.Formats, " "), "0 101"},
	} {
		if got[0] != got[1] {
			t.Errorf("%s names %q, want %q", what, got[0], got[1])
		}
	}
}
