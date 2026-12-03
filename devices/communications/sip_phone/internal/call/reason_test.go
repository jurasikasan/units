package call

import (
	"testing"

	"github.com/emiago/sipgo/sip"
	"github.com/stretchr/testify/assert"
)

// The Reason header (RFC 3326) as ended reports it (CONTRACT §3, revision 6).
func TestFarReasonOf(t *testing.T) {
	cases := []struct {
		name    string
		headers []string
		want    FarReason
	}{
		{"absent", nil, FarReason{}},
		{"q850 with text", []string{`Q.850;cause=16;text="Normal call clearing"`},
			FarReason{Q850Cause: 16, Q850Text: "Normal call clearing"}},
		{"both in one header, comma in the text", []string{`SIP;cause=486;text="Busy, really", Q.850 ; cause=17`},
			FarReason{Q850Cause: 17, SIPCause: 486, SIPText: "Busy, really"}},
		{"two headers, first per protocol wins", []string{`Q.850;cause=31`, `q.850;cause=16;text="later"`},
			FarReason{Q850Cause: 31}},
		{"escaped quote in text", []string{`Q.850;cause=21;text="call \"rejected\""`},
			FarReason{Q850Cause: 21, Q850Text: `call "rejected"`}},
		{"no cause, bad cause, other protocol", []string{`Q.850;text="x"`, `SIP;cause=abc`, `X.int;cause=5`},
			FarReason{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := sip.NewRequest(sip.BYE, sip.Uri{Scheme: "sip", Host: "127.0.0.1"})
			for _, h := range tc.headers {
				req.AppendHeader(sip.NewHeader("Reason", h))
			}
			assert.Equal(t, tc.want, farReasonOf(req))
		})
	}
}

func TestFarReasonFields(t *testing.T) {
	d := map[string]any{}
	FarReason{}.fields(d)
	assert.Empty(t, d, "no Reason header: no fields")

	FarReason{Q850Cause: 16, Q850Text: "Normal call clearing", SIPCause: 200}.fields(d)
	assert.Equal(t, map[string]any{"q850_cause": 16, "q850_text": "Normal call clearing", "sip_reason_cause": 200}, d)
}
