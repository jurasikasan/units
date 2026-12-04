package sdp

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/rtp"
)

func TestBuildOffer_CRLFAndBothG711(t *testing.T) {
	offer := string(BuildOffer("203.0.113.5", 42000))

	assert.NotContains(t, strings.ReplaceAll(offer, "\r\n", ""), "\n", "every line ends in CRLF")
	assert.Contains(t, offer, "c=IN IP4 203.0.113.5\r\n")
	assert.Contains(t, offer, "m=audio 42000 RTP/AVP 8 0 101\r\n")
	assert.Contains(t, offer, "a=rtpmap:8 PCMA/8000\r\n")
	assert.Contains(t, offer, "a=rtpmap:0 PCMU/8000\r\n")
	assert.Contains(t, offer, "a=rtpmap:101 telephone-event/8000\r\na=fmtp:101 0-16\r\n")
}

// UNIT-168: the answer's own telephone-event number is the one sent with; a
// number without its rtpmap, or an rtpmap outside the m= line, is none.
func TestParseAnswer_TelephoneEvent(t *testing.T) {
	a, err := ParseAnswer("c=IN IP4 198.51.100.7\r\nm=audio 30000 RTP/AVP 8 96\r\na=rtpmap:8 PCMA/8000\r\na=rtpmap:96 TELEPHONE-EVENT/8000\r\na=fmtp:96 0-15\r\n")
	require.NoError(t, err)
	assert.Equal(t, rtp.PayloadTypePCMA, a.Codec)
	assert.Equal(t, rtp.PayloadType(96), a.DTMF)

	a, err = ParseAnswer("c=IN IP4 198.51.100.7\r\nm=audio 30000 RTP/AVP 8 101\r\n")
	require.NoError(t, err)
	assert.Zero(t, a.DTMF, "101 with no rtpmap is not telephone-event")

	a, err = ParseAnswer("c=IN IP4 198.51.100.7\r\nm=audio 30000 RTP/AVP 8\r\na=rtpmap:101 telephone-event/8000\r\n")
	require.NoError(t, err)
	assert.Zero(t, a.DTMF, "an rtpmap for a format the m= line does not carry")
}

// An inbound offer's telephone-event is answered under the caller's number;
// with none offered, the answer carries none.
func TestInboundTelephoneEvent(t *testing.T) {
	o, err := ParseOffer("c=IN IP4 198.51.100.7\r\nm=audio 30000 RTP/AVP 0 8 100\r\na=rtpmap:100 telephone-event/8000\r\n")
	require.NoError(t, err)
	assert.Equal(t, rtp.PayloadType(100), o.DTMF)
	ans := string(BuildAnswer("203.0.113.5", 42000, rtp.PayloadTypePCMU, o.DTMF))
	assert.Contains(t, ans, "m=audio 42000 RTP/AVP 0 100\r\n")
	assert.Contains(t, ans, "a=rtpmap:100 telephone-event/8000\r\na=fmtp:100 0-16\r\n")

	ans = string(BuildAnswer("203.0.113.5", 42000, rtp.PayloadTypePCMU, 0))
	assert.Contains(t, ans, "m=audio 42000 RTP/AVP 0\r\n")
	assert.NotContains(t, ans, "telephone-event")
}

// The far end's choice wins: an answer listing PCMU first gets PCMU even though
// phone prefers PCMA.
func TestParseAnswer_TakesTheAnswersCodec(t *testing.T) {
	a, err := ParseAnswer("v=0\r\nc=IN IP4 198.51.100.7\r\nm=audio 30000 RTP/AVP 0 101\r\na=rtpmap:0 PCMU/8000\r\n")
	require.NoError(t, err)
	assert.Equal(t, rtp.PayloadTypePCMU, a.Codec)
	assert.Equal(t, "198.51.100.7:30000", a.Addr.String())
}

func TestParseAnswer_NoOfferedCodecIsAnError(t *testing.T) {
	_, err := ParseAnswer("v=0\r\nc=IN IP4 198.51.100.7\r\nm=audio 30000 RTP/AVP 18\r\n")
	assert.Error(t, err)
}

func TestParseAnswer_HostnameInC(t *testing.T) {
	a, err := ParseAnswer("c=IN IP4 sbc.example.net\nm=audio 30000 RTP/AVP 8\n")
	require.NoError(t, err)
	assert.True(t, a.Addr.IP.IsUnspecified())
	assert.Equal(t, rtp.PayloadTypePCMA, a.Codec)
}
