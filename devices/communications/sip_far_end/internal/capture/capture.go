// Package capture reads the UDP datagrams of a classic pcap and writes one
// RTP stream back out as a pcap. IPv4 only, over Ethernet (VLAN tags
// allowed) or Linux cooked capture; fragments are put back together.
package capture

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"time"
)

// Datagram is one UDP payload, when it was seen and between whom it went.
type Datagram struct {
	At       time.Time
	Src, Dst netip.AddrPort
	Payload  []byte
}

const (
	linkEthernet = 1
	linkRawIP    = 101
	linkLinuxSLL = 113
	maxRecord    = 1 << 18
)

// Read returns the UDP datagrams of a pcap in capture order. A capture cut
// off in the middle of a record keeps what came before it.
func Read(r io.Reader) ([]Datagram, error) {
	var hdr [24]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, fmt.Errorf("pcap header: %w", err)
	}
	var order binary.ByteOrder
	nano := false
	switch binary.LittleEndian.Uint32(hdr[0:4]) {
	case 0xa1b2c3d4:
		order = binary.LittleEndian
	case 0xa1b23c4d:
		order, nano = binary.LittleEndian, true
	case 0xd4c3b2a1:
		order = binary.BigEndian
	case 0x4d3cb2a1:
		order, nano = binary.BigEndian, true
	default:
		return nil, errors.New("not a classic pcap (pcapng is not read)")
	}
	link := order.Uint32(hdr[20:24])
	if link != linkEthernet && link != linkLinuxSLL && link != linkRawIP {
		return nil, fmt.Errorf("pcap link type %d is not read", link)
	}
	frags := map[fragKey]*fragBuf{}
	var out []Datagram
	var rec [16]byte
	for {
		if _, err := io.ReadFull(r, rec[:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return out, nil
			}
			return out, err
		}
		sec, frac, incl := order.Uint32(rec[0:4]), order.Uint32(rec[4:8]), order.Uint32(rec[8:12])
		if incl > maxRecord {
			return out, fmt.Errorf("pcap record of %d bytes", incl)
		}
		data := make([]byte, incl)
		if _, err := io.ReadFull(r, data); err != nil {
			return out, nil
		}
		ns := int64(frac) * 1000
		if nano {
			ns = int64(frac)
		}
		at := time.Unix(int64(sec), ns).UTC()
		if ip := ipv4Of(data, link); ip != nil {
			if d, ok := udpOf(ip, at, frags); ok {
				out = append(out, d)
			}
		}
	}
}

func ipv4Of(frame []byte, link uint32) []byte {
	var etherType uint16
	var rest []byte
	switch link {
	case linkRawIP:
		if len(frame) > 0 && frame[0]>>4 == 4 {
			return frame
		}
		return nil
	case linkEthernet:
		if len(frame) < 14 {
			return nil
		}
		etherType, rest = binary.BigEndian.Uint16(frame[12:14]), frame[14:]
		for etherType == 0x8100 || etherType == 0x88a8 {
			if len(rest) < 4 {
				return nil
			}
			etherType, rest = binary.BigEndian.Uint16(rest[2:4]), rest[4:]
		}
	case linkLinuxSLL:
		if len(frame) < 16 {
			return nil
		}
		etherType, rest = binary.BigEndian.Uint16(frame[14:16]), frame[16:]
	}
	if etherType != 0x0800 {
		return nil
	}
	return rest
}

type fragKey struct {
	src, dst netip.Addr
	id       uint16
}

type fragBuf struct {
	parts map[int][]byte // offset → bytes
	total int            // payload length, known once the last fragment is in
}

func udpOf(ip []byte, at time.Time, frags map[fragKey]*fragBuf) (Datagram, bool) {
	if len(ip) < 20 || ip[0]>>4 != 4 {
		return Datagram{}, false
	}
	ihl := int(ip[0]&0x0f) * 4
	total := int(binary.BigEndian.Uint16(ip[2:4]))
	if ihl < 20 || total < ihl || len(ip) < ihl {
		return Datagram{}, false
	}
	if total > len(ip) {
		total = len(ip)
	}
	if ip[9] != 17 {
		return Datagram{}, false
	}
	src, _ := netip.AddrFromSlice(ip[12:16])
	dst, _ := netip.AddrFromSlice(ip[16:20])
	body := ip[ihl:total]
	flags := binary.BigEndian.Uint16(ip[6:8])
	more, offset := flags&0x2000 != 0, int(flags&0x1fff)*8
	if more || offset > 0 {
		k := fragKey{src, dst, binary.BigEndian.Uint16(ip[4:6])}
		b := frags[k]
		if b == nil {
			b = &fragBuf{parts: map[int][]byte{}, total: -1}
			frags[k] = b
		}
		b.parts[offset] = append([]byte(nil), body...)
		if !more {
			b.total = offset + len(body)
		}
		whole, ok := b.join()
		if !ok {
			return Datagram{}, false
		}
		delete(frags, k)
		body = whole
	}
	if len(body) < 8 {
		return Datagram{}, false
	}
	sp, dp := binary.BigEndian.Uint16(body[0:2]), binary.BigEndian.Uint16(body[2:4])
	ulen := int(binary.BigEndian.Uint16(body[4:6]))
	payload := body[8:]
	if ulen >= 8 && ulen-8 <= len(payload) {
		payload = payload[:ulen-8]
	}
	return Datagram{
		At:      at,
		Src:     netip.AddrPortFrom(src, sp),
		Dst:     netip.AddrPortFrom(dst, dp),
		Payload: append([]byte(nil), payload...),
	}, true
}

func (b *fragBuf) join() ([]byte, bool) {
	if b.total < 0 {
		return nil, false
	}
	out := make([]byte, 0, b.total)
	for len(out) < b.total {
		p, ok := b.parts[len(out)]
		if !ok || len(p) == 0 {
			return nil, false
		}
		out = append(out, p...)
	}
	return out[:b.total], true
}

// Writer writes UDP datagrams into a classic pcap (microseconds, Ethernet).
type Writer struct {
	w  io.Writer
	id uint16
}

// NewWriter writes the pcap header and returns a writer for its records.
func NewWriter(w io.Writer) (*Writer, error) {
	var hdr [24]byte
	binary.LittleEndian.PutUint32(hdr[0:4], 0xa1b2c3d4)
	binary.LittleEndian.PutUint16(hdr[4:6], 2)
	binary.LittleEndian.PutUint16(hdr[6:8], 4)
	binary.LittleEndian.PutUint32(hdr[16:20], 65535)
	binary.LittleEndian.PutUint32(hdr[20:24], linkEthernet)
	if _, err := w.Write(hdr[:]); err != nil {
		return nil, err
	}
	return &Writer{w: w}, nil
}

// Write appends one datagram as an Ethernet/IPv4/UDP frame. Payloads that do
// not fit one frame are not fragmented: RTP and the SIP of a test fit.
func (pw *Writer) Write(d Datagram) error {
	if !d.Src.Addr().Is4() || !d.Dst.Addr().Is4() {
		return errors.New("only IPv4 is written")
	}
	n := len(d.Payload)
	frame := make([]byte, 14+20+8+n)
	binary.BigEndian.PutUint16(frame[12:14], 0x0800)
	ip := frame[14:]
	ip[0] = 0x45
	binary.BigEndian.PutUint16(ip[2:4], uint16(20+8+n))
	pw.id++
	binary.BigEndian.PutUint16(ip[4:6], pw.id)
	ip[8], ip[9] = 64, 17
	s, t := d.Src.Addr().As4(), d.Dst.Addr().As4()
	copy(ip[12:16], s[:])
	copy(ip[16:20], t[:])
	binary.BigEndian.PutUint16(ip[10:12], checksum(ip[:20]))
	udp := ip[20:]
	binary.BigEndian.PutUint16(udp[0:2], d.Src.Port())
	binary.BigEndian.PutUint16(udp[2:4], d.Dst.Port())
	binary.BigEndian.PutUint16(udp[4:6], uint16(8+n))
	copy(udp[8:], d.Payload)
	var rec [16]byte
	us := d.At.UnixMicro()
	binary.LittleEndian.PutUint32(rec[0:4], uint32(us/1e6))
	binary.LittleEndian.PutUint32(rec[4:8], uint32(us%1e6))
	binary.LittleEndian.PutUint32(rec[8:12], uint32(len(frame)))
	binary.LittleEndian.PutUint32(rec[12:16], uint32(len(frame)))
	if _, err := pw.w.Write(rec[:]); err != nil {
		return err
	}
	_, err := pw.w.Write(frame)
	return err
}

func checksum(b []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(b); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(b[i:]))
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	return ^uint16(sum)
}
