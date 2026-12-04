package sniff

import (
	"encoding/binary"
	"testing"

	"golang.org/x/net/bpf"
)

func udpFrame(proto byte, sport, dport uint16, fragOff uint16) []byte {
	f := make([]byte, 14+20+8+4)
	binary.BigEndian.PutUint16(f[12:], 0x0800)
	ip := f[14:]
	ip[0], ip[9] = 0x45, proto
	binary.BigEndian.PutUint16(ip[6:], fragOff)
	binary.BigEndian.PutUint16(ip[20:], sport)
	binary.BigEndian.PutUint16(ip[22:], dport)
	return f
}

func TestFilter(t *testing.T) {
	vm, err := bpf.NewVM(Filter(5070, 42000, 42199))
	if err != nil {
		t.Fatal(err)
	}
	arp := make([]byte, 60)
	binary.BigEndian.PutUint16(arp[12:], 0x0806)
	cases := []struct {
		name  string
		frame []byte
		keep  bool
	}{
		{"SIP sent", udpFrame(17, 5070, 5060, 0), true},
		{"SIP received", udpFrame(17, 5060, 5070, 0), true},
		{"RTP sent, low end", udpFrame(17, 42000, 6000, 0), true},
		{"RTP received, high end", udpFrame(17, 6000, 42199, 0), true},
		{"audio_in, out of range", udpFrame(17, 50000, 43000, 0), false},
		{"just past the range", udpFrame(17, 6000, 42200, 0), false},
		{"TCP on the SIP port", udpFrame(6, 5070, 5060, 0), false},
		{"a later fragment", udpFrame(17, 1, 2, 185), true},
		{"a first fragment out of range", udpFrame(17, 1, 2, 0x2000), false},
		{"ARP", arp, false},
	}
	for _, c := range cases {
		n, err := vm.Run(c.frame)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if (n > 0) != c.keep {
			t.Errorf("%s: kept=%v, want %v", c.name, n > 0, c.keep)
		}
	}
}
