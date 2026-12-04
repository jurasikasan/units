package farend

import (
	"errors"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emiago/sipgo"
	pionrtp "github.com/pion/rtp"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/rtp"
)

const (
	// AnswerWithDTMF answers with PCMA and telephone-event under DTMFPayloadType
	// — not phone's 101, so phone must send with the answer's number — and
	// logs the digits phone sends into DTMF until the call ends.
	AnswerWithDTMF = "+380000000011"
	// AnswerInband answers with PCMA alone: phone has to press in-band, and the
	// far end logs the digits it hears in the audio into DTMF.
	AnswerInband = "+380000000012"

	DTMFPayloadType = 96
)

// HeardDigit is one digit as the far end took it off the line.
type HeardDigit struct {
	Digit  byte
	Method string // rtp.MethodRFC4733 or rtp.MethodInband
	At     time.Time
	Ms     int  // its duration: from the end packet, or the frames the tones lasted
	Marker bool // RFC 4733: the event's first packet carried the marker bit
}

// DTMFLog is what a far end heard pressed. Feed it each RTP packet phone
// sends; it decodes RFC 4733 events of its payload type and the two tones of
// in-band digits in G.711.
type DTMFLog struct {
	EventPT uint8 // telephone-event payload type, 0 for none

	mu     sync.Mutex
	digits []HeardDigit
	// RFC 4733 state: the event being sent, by its timestamp.
	eventOpen  bool
	eventTS    uint32
	eventStart time.Time
	eventMark  bool
	ended      map[uint32]bool
	// Interleaved counts audio packets that arrived while an event was open:
	// the call's audio should be held back meanwhile.
	interleaved int
	// in-band state: the digit heard in the frames so far.
	toneDigit  byte
	toneFrames int
	toneStart  time.Time
}

// Digits is the digits heard so far, in order.
func (l *DTMFLog) Digits() []HeardDigit {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]HeardDigit(nil), l.digits...)
}

// String is the digits heard so far as keys, "1#9".
func (l *DTMFLog) String() string {
	var b strings.Builder
	for _, d := range l.Digits() {
		b.WriteByte(d.Digit)
	}
	return b.String()
}

// Interleaved is how many audio packets came while an event was on.
func (l *DTMFLog) Interleaved() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.interleaved
}

// Feed takes one RTP packet phone sent, arrived at at.
func (l *DTMFLog) Feed(p pionrtp.Packet, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.EventPT != 0 && p.PayloadType == l.EventPT {
		l.feedEvent(p, at)
		return
	}
	if l.eventOpen {
		l.interleaved++
	}
	l.feedAudio(rtp.PayloadType(p.PayloadType).DecodePCM(p.Payload), at)
}

func (l *DTMFLog) feedEvent(p pionrtp.Packet, at time.Time) {
	if len(p.Payload) < 4 {
		return
	}
	if l.ended == nil {
		l.ended = map[uint32]bool{}
	}
	if l.ended[p.Timestamp] {
		return // a repeat of an end already taken
	}
	if !l.eventOpen || l.eventTS != p.Timestamp {
		l.eventOpen, l.eventTS, l.eventStart, l.eventMark = true, p.Timestamp, at, p.Marker
	}
	if p.Payload[1]&0x80 == 0 {
		return
	}
	l.ended[p.Timestamp] = true
	l.eventOpen = false
	event := int(p.Payload[0])
	if event >= len(rtp.Digits) {
		return
	}
	units := int(p.Payload[2])<<8 | int(p.Payload[3])
	l.digits = append(l.digits, HeardDigit{
		Digit: rtp.Digits[event], Method: rtp.MethodRFC4733,
		At: l.eventStart, Ms: units / 8, Marker: l.eventMark,
	})
}

// feedAudio runs a Goertzel over each 20 ms frame for the eight DTMF tones:
// a digit is one row tone and one column tone each holding a good share of
// the frame's energy, for at least two frames running.
func (l *DTMFLog) feedAudio(pcm []int16, at time.Time) {
	d := detectDigit(pcm)
	if d == l.toneDigit {
		if d != 0 {
			l.toneFrames++
		}
		return
	}
	if l.toneDigit != 0 && l.toneFrames >= 2 {
		l.digits = append(l.digits, HeardDigit{
			Digit: l.toneDigit, Method: rtp.MethodInband, At: l.toneStart, Ms: l.toneFrames * 20,
		})
	}
	l.toneDigit, l.toneFrames, l.toneStart = d, 0, at
	if d != 0 {
		l.toneFrames = 1
	}
}

var (
	rowTones = []float64{697, 770, 852, 941}
	colTones = []float64{1209, 1336, 1477, 1633}
)

func detectDigit(pcm []int16) byte {
	n := float64(len(pcm))
	var energy float64
	for _, s := range pcm {
		energy += float64(s) * float64(s)
	}
	if n == 0 || energy/n < 500*500 {
		return 0 // silence, or too quiet to be a press
	}
	best := func(freqs []float64) (float64, float64) {
		var bf, bp float64
		for _, f := range freqs {
			if p := goertzel(pcm, f); p > bp {
				bf, bp = f, p
			}
		}
		return bf, bp / (n * energy)
	}
	low, lowShare := best(rowTones)
	high, highShare := best(colTones)
	// Each of two equal tones holds a quarter of n·energy.
	if lowShare < 0.12 || highShare < 0.12 {
		return 0
	}
	for _, d := range []byte(rtp.Digits) {
		if l, h, _ := rtp.DTMFTones(d); l == low && h == high {
			return d
		}
	}
	return 0
}

func goertzel(pcm []int16, freq float64) float64 {
	w := 2 * math.Pi * freq / 8000
	c := 2 * math.Cos(w)
	var s1, s2 float64
	for _, x := range pcm {
		s0 := float64(x) + c*s1 - s2
		s2, s1 = s1, s0
	}
	return s1*s1 + s2*s2 - c*s1*s2
}

// DTMFSDP is the far end's answer with telephone-event under DTMFPayloadType.
func DTMFSDP(port int) string {
	pt := strconv.Itoa(DTMFPayloadType)
	return "v=0\r\no=- 0 0 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio " +
		strconv.Itoa(port) + " RTP/AVP 8 " + pt + "\r\na=rtpmap:8 PCMA/8000\r\n" +
		"a=rtpmap:" + pt + " telephone-event/8000\r\na=fmtp:" + pt + " 0-16\r\n"
}

// answerAndLog answers on a media socket of its own, with or without
// telephone-event, and feeds everything phone sends there into fe.DTMF until
// the dialog ends.
func (fe *FarEnd) answerAndLog(t *testing.T, dlg *sipgo.DialogServerSession, events bool) {
	media, port := ListenUDP(t)
	defer media.Close() //nolint:errcheck
	body := AnswerSDP(port)
	if events {
		body = DTMFSDP(port)
	}
	if err := dlg.RespondSDP([]byte(body)); err != nil {
		return
	}
	go func() {
		<-dlg.Context().Done()
		_ = media.Close()
	}()
	ReadDTMF(media, fe.DTMF)
}

// ReadDTMF feeds every RTP packet arriving on conn into log until conn is
// closed.
func ReadDTMF(conn net.PacketConn, log *DTMFLog) {
	buf := make([]byte, 1500)
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return
		}
		var p pionrtp.Packet
		if p.Unmarshal(buf[:n]) == nil {
			log.Feed(p, time.Now())
		}
	}
}
