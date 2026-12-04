package cut

import (
	"encoding/binary"
	"net/netip"
	"sort"
	"time"
)

// datagram is one UDP datagram, put back together when it came in fragments,
// with the frames that carried it.
type datagram struct {
	at       time.Time
	out      bool
	src, dst netip.AddrPort
	payload  []byte
	frames   []Packet
}

type fragKey struct {
	src, dst [4]byte
	id       uint16
}

type fragment struct {
	offset int
	more   bool
	data   []byte // the IP payload of this fragment
}

type fragBuf struct {
	first  time.Time
	frags  []fragment
	frames []Packet
}

// ipv4 finds the IPv4 header in an Ethernet frame, VLAN tags allowed.
func ipv4(frame []byte) []byte {
	if len(frame) < 14 {
		return nil
	}
	off := 12
	et := binary.BigEndian.Uint16(frame[off:])
	for et == 0x8100 || et == 0x88a8 {
		off += 4
		if len(frame) < off+2 {
			return nil
		}
		et = binary.BigEndian.Uint16(frame[off:])
	}
	if et != 0x0800 {
		return nil
	}
	ip := frame[off+2:]
	if len(ip) < 20 || ip[0]>>4 != 4 {
		return nil
	}
	total := int(binary.BigEndian.Uint16(ip[2:4]))
	if total < 20 || total > len(ip) {
		total = len(ip) // a frame cut short, or padded: take what is there
	}
	return ip[:total]
}

// udp reads a UDP datagram out of p, through fragments when it has to. ok is
// false for what is not UDP over IPv4, and for a fragment that does not yet
// complete its datagram (it is kept until it does).
func (c *Cutter) udp(p Packet) (datagram, bool) {
	ip := ipv4(p.Data)
	if ip == nil || ip[9] != 17 {
		return datagram{}, false
	}
	ihl := int(ip[0]&0x0f) * 4
	if ihl < 20 || ihl > len(ip) {
		return datagram{}, false
	}
	var src, dst [4]byte
	copy(src[:], ip[12:16])
	copy(dst[:], ip[16:20])
	flags := binary.BigEndian.Uint16(ip[6:8])
	more, offset := flags&0x2000 != 0, int(flags&0x1fff)*8
	body := ip[ihl:]
	frames := []Packet{p}
	if more || offset > 0 {
		key := fragKey{src, dst, binary.BigEndian.Uint16(ip[4:6])}
		buf := c.frags[key]
		if buf == nil {
			buf = &fragBuf{first: p.At}
			c.frags[key] = buf
		}
		buf.frags = append(buf.frags, fragment{offset, more, append([]byte(nil), body...)})
		buf.frames = append(buf.frames, p)
		whole, ok := buf.whole()
		if !ok {
			return datagram{}, false
		}
		delete(c.frags, key)
		body, frames = whole, buf.frames
	}
	if len(body) < 8 {
		return datagram{}, false
	}
	sp, dp := binary.BigEndian.Uint16(body[0:2]), binary.BigEndian.Uint16(body[2:4])
	return datagram{
		at:      frames[0].At,
		out:     p.Out,
		src:     netip.AddrPortFrom(netip.AddrFrom4(src), sp),
		dst:     netip.AddrPortFrom(netip.AddrFrom4(dst), dp),
		payload: body[8:],
		frames:  frames,
	}, true
}

// whole is the datagram's IP payload once every piece of it is here.
func (b *fragBuf) whole() ([]byte, bool) {
	sort.Slice(b.frags, func(i, j int) bool { return b.frags[i].offset < b.frags[j].offset })
	end := 0
	for _, f := range b.frags {
		if f.offset > end {
			return nil, false
		}
		if e := f.offset + len(f.data); e > end {
			end = e
		}
	}
	last := b.frags[len(b.frags)-1]
	if last.more {
		return nil, false
	}
	out := make([]byte, end)
	for _, f := range b.frags {
		copy(out[f.offset:], f.data)
	}
	return out, true
}
