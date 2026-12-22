package scenario

import (
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/capture"
	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/fixture"
	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/record"
)

func rec(t *testing.T, kind string) *record.Record {
	t.Helper()
	data, err := fixture.Leg(kind)
	if err != nil {
		t.Fatal(err)
	}
	r, err := record.Read(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// outline is the scenario's elements in order, as "send 183", "wait CANCEL
// 1200", "play", "recv ACK", with every jump's label checked to exist.
func outline(t *testing.T, x string) []string {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(x))
	d.Strict = true
	var out []string
	labels, jumps := map[string]bool{}, []string{}
	depth := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("not XML: %v\n%s", err, x)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			depth++
			attr := map[string]string{}
			for _, a := range e.Attr {
				attr[a.Name.Local] = a.Value
			}
			for _, k := range []string{"next", "ontimeout"} {
				if v := attr[k]; v != "" {
					jumps = append(jumps, v)
				}
			}
			switch e.Name.Local {
			case "label":
				labels[attr["id"]] = true
			case "recv":
				if attr["timeout"] != "" {
					out = append(out, "wait "+attr["request"]+" "+attr["timeout"])
				} else {
					out = append(out, "recv "+attr["request"]+attr["response"])
				}
			case "exec":
				if attr["command"] != "" {
					out = append(out, "mark")
				} else {
					out = append(out, "play")
				}
			}
		case xml.CharData:
			if m := regexp.MustCompile(`(?m)^\s*(SIP/2\.0 (\d+)|BYE) `).FindStringSubmatch(string(e)); m != nil {
				if m[2] != "" {
					out = append(out, "send "+m[2])
				} else {
					out = append(out, "send BYE")
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	for _, j := range jumps {
		if !labels[j] {
			t.Fatalf("jump to %q, no such label", j)
		}
	}
	return out
}

// the handlers every scenario ends with: a CANCEL answered and the INVITE
// ended 487, a caller's BYE answered
var tail = []string{"send 200", "send 487", "recv ACK", "send 200"}

func TestEarlyMediaThenAnswerThenFarHangup(t *testing.T) {
	got := outline(t, Render(rec(t, "early_answer"), "far_end.pcap"))
	want := append([]string{"recv INVITE", "send 100",
		"wait CANCEL 1200", "send 183", "play",
		"wait CANCEL 6800", "send 200", "recv ACK",
		"wait BYE 4000", "send BYE", "recv 200"}, tail...)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("scenario\n got %v\nwant %v", got, want)
	}
}

func TestRefusedStraightAway(t *testing.T) {
	x := Render(rec(t, "refused_503"), "")
	got := outline(t, x)
	want := append([]string{"recv INVITE", "send 100", "wait CANCEL 30", "send 503", "recv ACK"}, tail...)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("scenario\n got %v\nwant %v", got, want)
	}
	if !strings.Contains(x, "Reason: Q.850;cause=34") {
		t.Fatal("the recorded Reason is not sent with the 503")
	}
}

func TestRingingUntilCancelled(t *testing.T) {
	got := outline(t, Render(rec(t, "cancelled"), ""))
	want := append([]string{"recv INVITE", "send 100", "wait CANCEL 800", "send 180", "recv CANCEL"}, tail...)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("scenario\n got %v\nwant %v", got, want)
	}
}

func TestCallerHangsUp(t *testing.T) {
	r := rec(t, "early_answer")
	r.HangupBy = record.ByCaller
	got := outline(t, Render(r, "far_end.pcap"))
	want := append([]string{"recv INVITE", "send 100",
		"wait CANCEL 1200", "send 183", "play",
		"wait CANCEL 6800", "send 200", "recv ACK", "recv BYE"}, tail...)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("scenario\n got %v\nwant %v", got, want)
	}
}

func TestRecordedValuesCannotBreakOut(t *testing.T) {
	r := rec(t, "refused_503")
	r.Final.Phrase = "Bad ]]><send>[last_Via:]"
	r.Final.Reason = "x\r\nInjected: 1"
	x := Render(r, "")
	outline(t, x)
	if strings.Contains(x, "\nInjected") {
		t.Fatal("a recorded header put a line of its own into the scenario")
	}
	// 100, 503, and the handlers' 200, 487, 200
	if strings.Count(x, "[last_Via:]") != 5 {
		t.Fatal("a recorded phrase became a SIPp keyword")
	}
}

func TestAudioKeepsSpacing(t *testing.T) {
	r := rec(t, "early_answer")
	var b bytes.Buffer
	if err := WriteAudio(&b, r); err != nil {
		t.Fatal(err)
	}
	dgs, err := capture.Read(&b)
	if err != nil {
		t.Fatal(err)
	}
	if len(dgs) != len(r.Audio) {
		t.Fatalf("%d packets written, %d recorded", len(dgs), len(r.Audio))
	}
	for i := range dgs {
		if got, want := dgs[i].At.Sub(dgs[0].At), r.Audio[i].At-r.Audio[0].At; got != want {
			t.Fatalf("packet %d at +%v, recorded +%v", i, got, want)
		}
		if !bytes.Equal(dgs[i].Payload, r.Audio[i].Payload) {
			t.Fatalf("packet %d changed", i)
		}
		if dgs[i].Src.Port() != dgs[0].Src.Port() || dgs[i].Dst.Port() != dgs[0].Dst.Port() {
			t.Fatal("one stream is written with more than one port pair")
		}
	}
}

func TestMarkingTouchesTheStartedFileOnTheInvite(t *testing.T) {
	r := rec(t, "refused_503")
	if strings.Contains(Render(r, ""), "touch") {
		t.Fatal("Render without a marker creates a file")
	}
	x := RenderMarking(r, "", "/work/call-1/it's started")
	plain := outline(t, Render(r, ""))
	want := append([]string{plain[0], "mark"}, plain[1:]...)
	if got := outline(t, x); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("with the marker\n got %v\nwant %v", got, want)
	}
	invite := x[strings.Index(x, `<recv request="INVITE"`):strings.Index(x, "</recv>")]
	if !strings.Contains(invite, `<exec command="touch '/work/call-1/it'\''s started'"/>`) {
		t.Fatalf("the INVITE's recv does not touch the quoted marker:\n%s", invite)
	}
}

// After a move with a codec switch the answer offers both codecs, so the
// PCMA after the switch is one the caller was told of; the audio is one
// play, before and after the move.
func TestMovedCodecOfferedAndPlayedOnce(t *testing.T) {
	r := rec(t, "moved_codec")
	x := Render(r, "/tmp/far_end.pcap")
	if !strings.Contains(x, "m=audio [media_port] RTP/AVP 0 101 8\n") || !strings.Contains(x, "a=rtpmap:8 PCMA/8000\n") {
		t.Fatalf("the answer does not offer 0 101 8 with PCMA's rtpmap:\n%s", x)
	}
	if n := strings.Count(x, "play_pcap_audio"); n != 1 {
		t.Fatalf("%d plays, want one", n)
	}
	var b bytes.Buffer
	if err := WriteAudio(&b, r); err != nil {
		t.Fatal(err)
	}
	dgs, err := capture.Read(&b)
	if err != nil {
		t.Fatal(err)
	}
	if len(dgs) != len(r.Audio) || dgs[len(dgs)-1].Payload[1]&0x7f != 8 {
		t.Fatalf("%d packets written of %d, the last not PCMA", len(dgs), len(r.Audio))
	}
}

// The far end's own move, as on the real legs: the stray payload type is
// written as recorded, and the answer offers what the caller settled on.
func TestFarMovedPlaysStray(t *testing.T) {
	r := rec(t, "far_moved")
	if x := Render(r, "/tmp/far_end.pcap"); !strings.Contains(x, "m=audio [media_port] RTP/AVP 0 101 8\n") {
		t.Fatalf("the answer does not offer 0 101 8:\n%s", x)
	}
	var b bytes.Buffer
	if err := WriteAudio(&b, r); err != nil {
		t.Fatal(err)
	}
	dgs, err := capture.Read(&b)
	if err != nil {
		t.Fatal(err)
	}
	stray := 0
	for _, d := range dgs {
		if d.Payload[1]&0x7f == fixture.FarStrayPT {
			stray++
		}
	}
	if len(dgs) != len(r.Audio) || stray != 1 {
		t.Fatalf("%d packets written of %d, %d stray: want all, one stray", len(dgs), len(r.Audio), stray)
	}
}

// sdps is each SDP the scenario sends, in order, as its o= version and its
// payload types.
func sdps(x string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`(?s)o=far_end 1 (\d+) .*?RTP/AVP ([\d ]+)\n`).FindAllStringSubmatch(x, -1) {
		out = append(out, m[1]+": "+m[2])
	}
	return out
}

func TestEachResponseSendsItsOwnSDP(t *testing.T) {
	noneInAnswer := rec(t, "early_answer")
	noneInAnswer.Final.SDP, noneInAnswer.Final.Media = false, nil
	for name, c := range map[string]struct {
		r    *record.Record
		want string
	}{
		"another codec at the answer": {rec(t, "codec_at_answer"), "1: 8 101|2: 0 101"},
		"one throughout":              {rec(t, "early_answer"), "1: 8 101|1: 8 101"},
		"none in the answer":          {noneInAnswer, "1: 8 101|1: 8 101"},
		"moved after the answer":      {rec(t, "moved_codec"), "1: 0 101 8"},
	} {
		if got := strings.Join(sdps(Render(c.r, "a.pcap")), "|"); got != c.want {
			t.Errorf("%s: SDPs %q, want %q", name, got, c.want)
		}
	}
}
