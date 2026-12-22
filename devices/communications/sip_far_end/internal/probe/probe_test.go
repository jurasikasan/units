package probe

import (
	"bytes"
	"testing"
	"time"

	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/fixture"
	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/record"
)

func early(t *testing.T) *record.Record {
	t.Helper()
	data, err := fixture.Leg("early_answer")
	if err != nil {
		t.Fatal(err)
	}
	r, err := record.Read(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func replayOf(r *record.Record, shift int64) *Observed {
	o := &Observed{payloads: map[string]int{}}
	for _, p := range r.Provisional {
		o.Provisional = append(o.Provisional, Seen{p.Status, p.AtMs + shift, p.Media.Formats})
	}
	o.Final = &Seen{r.Final.Status, r.Final.AtMs + shift, r.Media.Formats}
	bye := *r.HangupMs + shift
	o.FarByeMs = &bye
	a := *r.AudioMs + shift
	o.AudioMs = &a
	for _, p := range r.Audio {
		o.payloads[string(rtpPayload(p.Payload))]++
		o.AudioPackets++
	}
	return o
}

func TestWithinTolerance(t *testing.T) {
	r := early(t)
	c := Compare(r, replayOf(r, 150), 200*time.Millisecond, 0.9)
	if !c.OK || c.MaxDeltaMs != 150 || c.AudioMatched != len(r.Audio) {
		t.Fatalf("%+v: a replay 150 ms late with all the audio is within 200 ms", c)
	}
}

func TestLate(t *testing.T) {
	r := early(t)
	if c := Compare(r, replayOf(r, 250), 200*time.Millisecond, 0.9); c.OK {
		t.Fatalf("%+v: a replay 250 ms late passed a 200 ms tolerance", c)
	}
}

// A 200 that offers the 183's codec where the record's had its own is no
// replay of it (UNIT-251).
func TestOtherCodecAtTheAnswer(t *testing.T) {
	data, err := fixture.Leg("codec_at_answer")
	if err != nil {
		t.Fatal(err)
	}
	r, err := record.Read(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	o := replayOf(r, 0)
	if c := Compare(r, o, 200*time.Millisecond, 0.9); !c.OK {
		t.Fatalf("%+v: the record's own codecs did not pass", c)
	}
	o.Final.Formats = o.Provisional[0].Formats
	if c := Compare(r, o, 200*time.Millisecond, 0.9); c.OK {
		t.Fatalf("%+v: the 183's codec in the 200 passed", c)
	}
}

func TestOtherAudio(t *testing.T) {
	r := early(t)
	o := replayOf(r, 0)
	o.payloads = map[string]int{"something else": o.AudioPackets}
	if c := Compare(r, o, 200*time.Millisecond, 0.9); c.OK || c.AudioMatched != 0 {
		t.Fatalf("%+v: audio that is not the record's passed", c)
	}
}

func TestProgressWhereNoneWas(t *testing.T) {
	data, _ := fixture.Leg("refused_503")
	r, err := record.Read(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	o := &Observed{Provisional: []Seen{{Status: 183, AtMs: 10}}, Final: &Seen{Status: 503, AtMs: 30}}
	if c := Compare(r, o, 200*time.Millisecond, 0.9); c.OK {
		t.Fatalf("%+v: a 183 before a recorded bare 503 passed", c)
	}
}
