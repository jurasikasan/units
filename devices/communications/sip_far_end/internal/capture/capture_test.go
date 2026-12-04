package capture

import (
	"bytes"
	"net/netip"
	"testing"
	"time"
)

func TestWriteRead(t *testing.T) {
	var b bytes.Buffer
	w, err := NewWriter(&b)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 123456000, time.UTC)
	in := Datagram{At: at, Src: netip.MustParseAddrPort("192.0.2.1:1000"), Dst: netip.MustParseAddrPort("192.0.2.2:2000"), Payload: []byte("hello")}
	if err := w.Write(in); err != nil {
		t.Fatal(err)
	}
	out, err := Read(&b)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || !out[0].At.Equal(at) || out[0].Src != in.Src || out[0].Dst != in.Dst || string(out[0].Payload) != "hello" {
		t.Fatalf("read back %+v, wrote %+v", out, in)
	}
}

func TestFragmentsJoined(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), 100)
	udp := append([]byte{0x03, 0xe8, 0x07, 0xd0, 0, byte(8 + len(payload)), 0, 0}, payload...)
	frag := func(off int, more bool, part []byte) []byte {
		ip := make([]byte, 20, 20+len(part))
		ip[0] = 0x45
		ip[2], ip[3] = 0, byte(20+len(part))
		ip[5] = 7
		f := uint16(off / 8)
		if more {
			f |= 0x2000
		}
		ip[6], ip[7] = byte(f>>8), byte(f)
		ip[9] = 17
		copy(ip[12:16], []byte{192, 0, 2, 1})
		copy(ip[16:20], []byte{192, 0, 2, 2})
		return append(ip, part...)
	}
	frags := map[fragKey]*fragBuf{}
	if _, ok := udpOf(frag(0, true, udp[:56]), time.Time{}, frags); ok {
		t.Fatal("a first fragment read as a whole datagram")
	}
	d, ok := udpOf(frag(56, false, udp[56:]), time.Time{}, frags)
	if !ok || !bytes.Equal(d.Payload, payload) || d.Src.Port() != 1000 || d.Dst.Port() != 2000 {
		t.Fatalf("joined %+v %v", d, ok)
	}
}

func TestNotPcap(t *testing.T) {
	if _, err := Read(bytes.NewReader(make([]byte, 24))); err == nil {
		t.Fatal("zeros read as a pcap")
	}
}
