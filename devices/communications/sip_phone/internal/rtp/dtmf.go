package rtp

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"time"
)

// DTMF methods: how a digit went down the line.
const (
	MethodRFC4733 = "rfc4733" // telephone-event packets, as the SDP agreed
	MethodInband  = "inband"  // the two tones in the call's own G.711
)

// Digits are the keys a press may name, as RFC 4733 numbers them (events
// 0-15): 0-9, then * # A B C D.
const Digits = "0123456789*#ABCD"

// dtmfVolume is the events' power level, -dBm0 (RFC 4733 §2.3.4): -10 dBm0,
// what most phones send.
const dtmfVolume = 10

// endRepeats is how many times the end of an event is sent (RFC 4733
// §2.5.1.4: three, so one lost packet does not lose the end).
const endRepeats = 3

// toneAmplitude is each in-band tone's peak, about -7 dBm0 in G.711: the two
// together stay clear of clipping and well above a receiver's threshold.
const toneAmplitude = 0.3 * 32767

// dtmfLow and dtmfHigh are each digit's row and column tones, Hz (ITU-T Q.23).
var dtmfLow = map[byte]float64{
	'1': 697, '2': 697, '3': 697, 'A': 697,
	'4': 770, '5': 770, '6': 770, 'B': 770,
	'7': 852, '8': 852, '9': 852, 'C': 852,
	'*': 941, '0': 941, '#': 941, 'D': 941,
}

var dtmfHigh = map[byte]float64{
	'1': 1209, '4': 1209, '7': 1209, '*': 1209,
	'2': 1336, '5': 1336, '8': 1336, '0': 1336,
	'3': 1477, '6': 1477, '9': 1477, '#': 1477,
	'A': 1633, 'B': 1633, 'C': 1633, 'D': 1633,
}

// DTMFTones are a digit's row and column frequencies, Hz.
func DTMFTones(digit byte) (low, high float64, ok bool) {
	low, ok = dtmfLow[digit]
	high = dtmfHigh[digit]
	return low, high, ok
}

// Pressed is one digit as it went down the line.
type Pressed struct {
	Digit    byte
	Method   string
	At       time.Time     // the first packet of the digit
	Duration time.Duration // how long it was held, in whole 20 ms frames
}

// PressDigit holds one digit on the line for about dur (whole 20 ms frames,
// at least two): as RFC 4733 events when the SDP agreed telephone-event, else
// as its two tones in the call's G.711. Audio written meanwhile is dropped;
// sequence and timestamp run on across the press, one frame per packet. It
// returns once the digit is over, or with ctx's error when ctx ends first.
func (s *Session) PressDigit(ctx context.Context, digit byte, dur time.Duration) (Pressed, error) {
	event := strings.IndexByte(Digits, digit)
	if event < 0 {
		return Pressed{}, fmt.Errorf("rtp: %q is not a DTMF digit", digit)
	}
	frames := max(int(dur/(frameMs*time.Millisecond)), 2)
	p := Pressed{Digit: digit, Method: MethodInband, Duration: time.Duration(frames) * frameMs * time.Millisecond}
	if s.DTMF() != 0 {
		p.Method = MethodRFC4733
	}

	s.pressing.Store(true)
	defer s.pressing.Store(false)
	tick := time.NewTicker(frameMs * time.Millisecond)
	defer tick.Stop()

	s.writeMu.Lock()
	start := s.timestamp
	s.writeMu.Unlock()

	total := frames
	if p.Method == MethodRFC4733 {
		total += endRepeats
	}
	low, high, _ := DTMFTones(digit)
	pcm := make([]int16, SamplesPerFrame)
	for i := 0; i < total; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return p, ctx.Err()
			case <-tick.C:
			}
		}
		s.writeMu.Lock()
		var err error
		if p.Method == MethodRFC4733 {
			end := i >= frames
			units := min(i+1, frames) * SamplesPerFrame
			err = s.writeLocked(s.DTMF(), i == 0, start, telephoneEvent(byte(event), end, units))
		} else {
			for k := range pcm {
				n := float64(i*SamplesPerFrame+k) / sampleRate8kHz
				pcm[k] = int16(toneAmplitude * (math.Sin(2*math.Pi*low*n) + math.Sin(2*math.Pi*high*n)))
			}
			err = s.writeLocked(s.PayloadType(), false, s.timestamp, s.PayloadType().EncodePCM(pcm))
		}
		s.writeMu.Unlock()
		if i == 0 {
			p.At = time.Now()
		}
		if err != nil {
			return p, err
		}
	}
	return p, nil
}

// telephoneEvent is an RFC 4733 §2.3 payload: event, E bit and volume,
// duration in timestamp units since the event began.
func telephoneEvent(event byte, end bool, units int) []byte {
	b := make([]byte, 4)
	b[0] = event
	b[1] = dtmfVolume
	if end {
		b[1] |= 0x80
	}
	binary.BigEndian.PutUint16(b[2:], uint16(min(units, math.MaxUint16)))
	return b
}
