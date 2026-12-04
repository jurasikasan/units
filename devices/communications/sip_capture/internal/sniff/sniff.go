//go:build linux

// Package sniff reads the frames of the network namespace it runs in through
// a raw AF_PACKET socket (CAP_NET_RAW), the kernel filtering them first with
// Filter. Ethernet interfaces only; loopback is left out. Pure Go: no
// libpcap, no cgo.
package sniff

import (
	"errors"
	"fmt"
	"net"
	"time"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

// Frame is one frame and whether this namespace sent it.
type Frame struct {
	At   time.Time
	Data []byte
	Out  bool
}

// Socket is an open capture.
type Socket struct {
	fd       int
	loopback map[int]bool
	buf      []byte
}

func htons(v uint16) uint16 { return v<<8 | v>>8 }

// Open starts capturing on iface (every non-loopback interface when empty).
func Open(iface string, prog []bpf.Instruction) (*Socket, error) {
	raw, err := bpf.Assemble(prog)
	if err != nil {
		return nil, fmt.Errorf("sniff: filter: %w", err)
	}
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW, int(htons(unix.ETH_P_ALL)))
	if err != nil {
		return nil, fmt.Errorf("sniff: AF_PACKET socket (needs CAP_NET_RAW): %w", err)
	}
	s := &Socket{fd: fd, loopback: map[int]bool{}, buf: make([]byte, 1<<18)}
	filter := make([]unix.SockFilter, len(raw))
	for i, r := range raw {
		filter[i] = unix.SockFilter{Code: r.Op, Jt: r.Jt, Jf: r.Jf, K: r.K}
	}
	if err := unix.SetsockoptSockFprog(fd, unix.SOL_SOCKET, unix.SO_ATTACH_FILTER,
		&unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("sniff: attach filter: %w", err)
	}
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 1}); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	if iface != "" {
		ifc, err := net.InterfaceByName(iface)
		if err != nil {
			_ = unix.Close(fd)
			return nil, fmt.Errorf("sniff: %w", err)
		}
		if err := unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: htons(unix.ETH_P_ALL), Ifindex: ifc.Index}); err != nil {
			_ = unix.Close(fd)
			return nil, fmt.Errorf("sniff: bind %s: %w", iface, err)
		}
	}
	if ifs, err := net.Interfaces(); err == nil {
		for _, ifc := range ifs {
			if ifc.Flags&net.FlagLoopback != 0 {
				s.loopback[ifc.Index] = true
			}
		}
	}
	return s, nil
}

// ErrTimeout is Read's answer when nothing came for a second.
var ErrTimeout = errors.New("sniff: nothing for a second")

// Read returns the next frame, or ErrTimeout.
func (s *Socket) Read() (Frame, error) {
	for {
		n, from, err := unix.Recvfrom(s.fd, s.buf, 0)
		at := time.Now()
		if err != nil {
			if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
				return Frame{}, ErrTimeout
			}
			return Frame{}, err
		}
		ll, ok := from.(*unix.SockaddrLinklayer)
		if !ok || s.loopback[ll.Ifindex] || ll.Hatype != unix.ARPHRD_ETHER {
			continue
		}
		return Frame{At: at, Data: append([]byte(nil), s.buf[:n]...), Out: ll.Pkttype == unix.PACKET_OUTGOING}, nil
	}
}

// Close ends the capture.
func (s *Socket) Close() error { return unix.Close(s.fd) }
