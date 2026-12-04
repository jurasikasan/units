package cut

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"
)

var (
	phone  = netip.MustParseAddr("10.0.0.2")
	farEnd = netip.MustParseAddr("10.0.0.3")
	t0     = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
)

// frame builds an Ethernet frame of one UDP datagram; fragOff/more make it a
// fragment carrying ipPayload as is.
func frame(src, dst netip.AddrPort, payload []byte) []byte {
	udp := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint16(udp[0:], src.Port())
	binary.BigEndian.PutUint16(udp[2:], dst.Port())
	binary.BigEndian.PutUint16(udp[4:], uint16(len(udp)))
	copy(udp[8:], payload)
	return ipFrame(src.Addr(), dst.Addr(), 1, 0, false, udp)
}

func ipFrame(src, dst netip.Addr, id uint16, off int, more bool, body []byte) []byte {
	f := make([]byte, 14+20+len(body))
	binary.BigEndian.PutUint16(f[12:], 0x0800)
	ip := f[14:]
	ip[0] = 0x45
	binary.BigEndian.PutUint16(ip[2:], uint16(20+len(body)))
	binary.BigEndian.PutUint16(ip[4:], id)
	fl := uint16(off / 8)
	if more {
		fl |= 0x2000
	}
	binary.BigEndian.PutUint16(ip[6:], fl)
	ip[8], ip[9] = 64, 17
	s, d := src.As4(), dst.As4()
	copy(ip[12:], s[:])
	copy(ip[16:], d[:])
	copy(ip[20:], body)
	return f
}

func sipText(first, callID, cseq string, toTag bool, sdp string) []byte {
	to := "<sip:+15550199@10.0.0.3>"
	if toTag {
		to += ";tag=far"
	}
	h := fmt.Sprintf("%s\r\nVia: SIP/2.0/UDP 10.0.0.2:5070\r\nFrom: \"Line\" <sip:100@10.0.0.2>;tag=near\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %s\r\n", first, to, callID, cseq)
	if sdp != "" {
		h += "Content-Type: application/sdp\r\n"
	}
	return []byte(h + fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(sdp), sdp))
}

func sdp(addr netip.Addr, port int) string {
	return fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 %s\r\ns=-\r\nc=IN IP4 %s\r\nt=0 0\r\nm=audio %d RTP/AVP 8 101\r\na=rtpmap:8 PCMA/8000\r\n", addr, addr, port)
}

type call1 struct {
	c   *Cutter
	at  time.Time
	got int // frames fed that belong to the call
}

func (k *call1) send(out bool, src, dst netip.AddrPort, payload []byte, belongs bool) {
	k.at = k.at.Add(20 * time.Millisecond)
	k.c.Add(Packet{At: k.at, Data: frame(src, dst, payload), Out: out})
	if belongs {
		k.got++
	}
}

var (
	phoneSIP = netip.AddrPortFrom(phone, 5070)
	farSIP   = netip.AddrPortFrom(farEnd, 5060)
	phoneRTP = netip.AddrPortFrom(phone, 42000)
	farRTP   = netip.AddrPortFrom(farEnd, 6000)
)

func newCutter() *Cutter {
	return New(Config{SIPPort: 5070, Linger: 2 * time.Second, Idle: 30 * time.Second})
}

func TestAnsweredCallIsOneCapture(t *testing.T) {
	k := &call1{c: newCutter(), at: t0}
	rtp := make([]byte, 172)
	rtp[0] = 0x80

	k.send(true, phoneSIP, farSIP, sipText("OPTIONS sip:10.0.0.3 SIP/2.0", "keepalive", "1 OPTIONS", false, ""), false)
	k.send(true, phoneSIP, farSIP, sipText("INVITE sip:+15550199@10.0.0.3 SIP/2.0", "abc@10.0.0.2", "1 INVITE", false, sdp(phone, 42000)), true)
	k.send(false, farSIP, phoneSIP, sipText("SIP/2.0 100 Trying", "abc@10.0.0.2", "1 INVITE", false, ""), true)
	k.send(false, farSIP, phoneSIP, sipText("SIP/2.0 183 Session Progress", "abc@10.0.0.2", "1 INVITE", true, sdp(farEnd, 6000)), true)
	for i := 0; i < 5; i++ {
		k.send(false, farRTP, phoneRTP, rtp, true)
	}
	// someone else's UDP in the same range, to and from elsewhere
	k.send(false, netip.MustParseAddrPort("10.0.0.9:6000"), netip.MustParseAddrPort("10.0.0.2:42100"), rtp, false)
	k.send(false, farSIP, phoneSIP, sipText("SIP/2.0 200 OK", "abc@10.0.0.2", "1 INVITE", true, sdp(farEnd, 6000)), true)
	k.send(true, phoneSIP, farSIP, sipText("ACK sip:+15550199@10.0.0.3 SIP/2.0", "abc@10.0.0.2", "1 ACK", true, ""), true)
	for i := 0; i < 5; i++ {
		k.send(true, phoneRTP, farRTP, rtp, true)
		k.send(false, farRTP, phoneRTP, rtp, true)
	}
	k.send(false, farSIP, phoneSIP, sipText("BYE sip:100@10.0.0.2:5070 SIP/2.0", "abc@10.0.0.2", "2 BYE", true, ""), true)
	k.send(true, phoneSIP, farSIP, sipText("SIP/2.0 200 OK", "abc@10.0.0.2", "2 BYE", true, ""), true)
	end := k.at
	k.send(false, farRTP, phoneRTP, rtp, true) // a straggler inside the linger

	if due := k.c.Due(end.Add(time.Second)); len(due) != 0 {
		t.Fatalf("handed out inside the linger: %d", len(due))
	}
	due := k.c.Due(end.Add(2 * time.Second))
	if len(due) != 1 {
		t.Fatalf("calls = %d, want 1", len(due))
	}
	c := due[0]
	if c.SIPCallID != "abc@10.0.0.2" || c.Cut != CutEnded || !c.Ended.Equal(end) {
		t.Errorf("call = %s %s ended %v, want abc@10.0.0.2 ended at %v", c.SIPCallID, c.Cut, c.Ended, end)
	}
	if c.From != "sip:100@10.0.0.2" || c.To != "sip:+15550199@10.0.0.3" {
		t.Errorf("from/to = %q %q", c.From, c.To)
	}
	if len(c.Frames) != k.got {
		t.Errorf("frames = %d, want %d", len(c.Frames), k.got)
	}
	if k.c.Open() != 0 {
		t.Errorf("open after hand-out: %d", k.c.Open())
	}
}

func TestRefusedCallEnds(t *testing.T) {
	k := &call1{c: newCutter(), at: t0}
	k.send(true, phoneSIP, farSIP, sipText("INVITE sip:+1@10.0.0.3 SIP/2.0", "r1", "1 INVITE", false, sdp(phone, 42002)), true)
	k.send(false, farSIP, phoneSIP, sipText("SIP/2.0 503 Service Unavailable", "r1", "1 INVITE", true, ""), true)
	k.send(true, phoneSIP, farSIP, sipText("ACK sip:+1@10.0.0.3 SIP/2.0", "r1", "1 ACK", true, ""), true)
	due := k.c.Due(k.at.Add(3 * time.Second))
	if len(due) != 1 || due[0].Cut != CutEnded || len(due[0].Frames) != 3 {
		t.Fatalf("got %+v", due)
	}
}

func TestInboundCallMatchesPhonePortsFromItsAnswer(t *testing.T) {
	k := &call1{c: newCutter(), at: t0}
	rtp := make([]byte, 20)
	// the far end calls in; phone's SDP names an address it is reached on, not its own
	k.send(false, farSIP, phoneSIP, sipText("INVITE sip:100@10.0.0.2 SIP/2.0", "in1", "1 INVITE", false, sdp(farEnd, 6010)), true)
	k.send(true, phoneSIP, farSIP, sipText("SIP/2.0 200 OK", "in1", "1 INVITE", true, sdp(netip.MustParseAddr("203.0.113.5"), 42004)), true)
	k.send(true, netip.AddrPortFrom(phone, 42004), netip.MustParseAddrPort("10.0.0.3:6010"), rtp, true)
	// the far end's RTP comes from somewhere its SDP did not name (NAT); it is to phone's port
	k.send(false, netip.MustParseAddrPort("10.0.0.3:7777"), netip.AddrPortFrom(phone, 42004), rtp, true)
	k.send(false, farSIP, phoneSIP, sipText("BYE sip:100@10.0.0.2 SIP/2.0", "in1", "2 BYE", true, ""), true)
	k.send(true, phoneSIP, farSIP, sipText("SIP/2.0 200 OK", "in1", "2 BYE", true, ""), true)
	due := k.c.Due(k.at.Add(3 * time.Second))
	if len(due) != 1 || len(due[0].Frames) != k.got {
		t.Fatalf("frames = %v, want %d", due, k.got)
	}
}

func TestIdleCallIsClosed(t *testing.T) {
	k := &call1{c: newCutter(), at: t0}
	k.send(true, phoneSIP, farSIP, sipText("INVITE sip:+1@10.0.0.3 SIP/2.0", "lost", "1 INVITE", false, ""), true)
	last := k.at
	if due := k.c.Due(last.Add(29 * time.Second)); len(due) != 0 {
		t.Fatal("closed before idle")
	}
	due := k.c.Due(last.Add(30 * time.Second))
	if len(due) != 1 || due[0].Cut != CutIdle || !due[0].Ended.Equal(last) {
		t.Fatalf("got %+v", due)
	}
}

func TestFragmentedInviteIsPutBackTogether(t *testing.T) {
	c := newCutter()
	pad := "a=x-pad:" + strings.Repeat("p", 2000) + "\r\n"
	payload := sipText("INVITE sip:+1@10.0.0.3 SIP/2.0", "frag", "1 INVITE", false, sdp(phone, 42006)+pad)
	whole := frame(phoneSIP, farSIP, payload)[14+20:] // the UDP datagram
	at := t0
	for off := 0; off < len(whole); off += 1480 {
		end := min(off+1480, len(whole))
		at = at.Add(time.Millisecond)
		c.Add(Packet{At: at, Data: ipFrame(phone, farEnd, 77, off, end < len(whole), whole[off:end]), Out: true})
	}
	c.Add(Packet{At: at.Add(time.Millisecond), Data: frame(netip.AddrPortFrom(phone, 42006), farRTP, []byte{0x80, 8}), Out: true})
	due := c.Due(at.Add(time.Minute))
	if len(due) != 1 || due[0].SIPCallID != "frag" || len(due[0].Frames) != 3 {
		t.Fatalf("got %d calls: %+v", len(due), due)
	}
}

func TestMaxBytesTruncates(t *testing.T) {
	c := New(Config{SIPPort: 5070, Linger: time.Second, Idle: time.Minute, MaxBytes: 1000})
	k := &call1{c: c, at: t0}
	k.send(true, phoneSIP, farSIP, sipText("INVITE sip:+1@10.0.0.3 SIP/2.0", "big", "1 INVITE", false, sdp(phone, 42008)), true)
	for i := 0; i < 20; i++ {
		k.send(true, netip.AddrPortFrom(phone, 42008), farRTP, make([]byte, 172), false)
	}
	due := c.Due(k.at.Add(time.Hour))
	if len(due) != 1 || !due[0].Truncated {
		t.Fatalf("got %+v", due)
	}
	n := 0
	for _, f := range due[0].Frames {
		n += len(f.Data)
	}
	if n > 1000 {
		t.Errorf("kept %d bytes over 1000", n)
	}
}
