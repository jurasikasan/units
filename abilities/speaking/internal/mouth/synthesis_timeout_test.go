package mouth

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/abilities/speaking/internal/tts"
)

// slowDoor is an audio door, as the real client reaches one, whose every
// answer takes this long: 0.1 s of 48 kHz silence.
type slowDoor time.Duration

func (d slowDoor) RoundTrip(r *http.Request) (*http.Response, error) {
	select {
	case <-time.After(time.Duration(d)):
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
	pcm := make([]byte, 2*4800)
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+len(pcm)))
	b.WriteString("WAVEfmt ")
	_ = binary.Write(&b, binary.LittleEndian, []uint32{16, 1<<16 | 1, 48000, 96000, 16<<16 | 2})
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(pcm)))
	b.Write(pcm)
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(&b), Request: r}, nil
}

// UNIT-294: the synthesis timeout is the only bound on a piece's synthesis:
// the client under the mouth has none of its own (it had 30 s). The clock is
// synctest's, so the minutes here take no time.
func TestSynthesisTimeout_IsTheOnlyBound(t *testing.T) {
	for _, c := range []struct {
		name          string
		door, timeout time.Duration
		cause         string
		spoken        string
		after         time.Duration // at least; a second more at most
	}{
		{"slower than 30 s, allowed", 50 * time.Second, time.Minute, CauseNormal, "Раз.", 50 * time.Second},
		{"minutes, allowed", 10 * time.Minute, 11 * time.Minute, CauseNormal, "Раз.", 10 * time.Minute},
		{"slower than allowed, above 30 s", 50 * time.Second, 40 * time.Second, CauseError, "", 40 * time.Second},
		{"slower than allowed, below it", 50 * time.Second, 10 * time.Second, CauseError, "", 10 * time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client := tts.New("http://door/v1", "")
				client.HTTP.Transport = slowDoor(c.door)
				played := make(chan Played, 1)
				m := New(client, newSink(-1), func(p Played) { played <- p })
				defer m.Close()
				start := time.Now()
				_, err := m.SpeakWith(Request{Text: "Раз.", Voice: "zonos3_anna", SynthesisTimeout: c.timeout})
				require.NoError(t, err)
				p := <-played
				took := time.Since(start)
				assert.Equal(t, c.cause, p.Cause)
				assert.Equal(t, c.spoken, p.Spoken)
				assert.GreaterOrEqual(t, took, c.after)
				assert.Less(t, took, c.after+time.Second)
			})
		})
	}
}
