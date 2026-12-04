package sniff

import "golang.org/x/net/bpf"

// Filter is the classic BPF program the kernel runs on every frame: IPv4 UDP
// to or from the SIP port or a port in the RTP range, and every fragment that
// is not a datagram's first (it carries no ports; the cutter puts it back
// with its first). The rest never reaches the process.
func Filter(sipPort, rtpMin, rtpMax uint16) []bpf.Instruction {
	const drop, accept = 15, 16
	skip := func(from, to int) uint8 { return uint8(to - from - 1) }
	return []bpf.Instruction{
		/* 0 */ bpf.LoadAbsolute{Off: 12, Size: 2}, // ethertype
		/* 1 */ bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: 0x0800, SkipTrue: skip(1, drop)},
		/* 2 */ bpf.LoadAbsolute{Off: 23, Size: 1}, // IP protocol
		/* 3 */ bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: 17, SkipTrue: skip(3, drop)},
		/* 4 */ bpf.LoadAbsolute{Off: 20, Size: 2}, // flags, fragment offset
		/* 5 */ bpf.JumpIf{Cond: bpf.JumpBitsSet, Val: 0x1fff, SkipTrue: skip(5, accept)},
		/* 6 */ bpf.LoadMemShift{Off: 14}, // X = IP header length
		/* 7 */ bpf.LoadIndirect{Off: 14, Size: 2}, // source port
		/* 8 */ bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(sipPort), SkipTrue: skip(8, accept)},
		/* 9 */ bpf.JumpIf{Cond: bpf.JumpLessThan, Val: uint32(rtpMin), SkipTrue: skip(9, 11)},
		/* 10 */ bpf.JumpIf{Cond: bpf.JumpLessOrEqual, Val: uint32(rtpMax), SkipTrue: skip(10, accept)},
		/* 11 */ bpf.LoadIndirect{Off: 16, Size: 2}, // destination port
		/* 12 */ bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(sipPort), SkipTrue: skip(12, accept)},
		/* 13 */ bpf.JumpIf{Cond: bpf.JumpLessThan, Val: uint32(rtpMin), SkipTrue: skip(13, drop)},
		/* 14 */ bpf.JumpIf{Cond: bpf.JumpLessOrEqual, Val: uint32(rtpMax), SkipTrue: skip(14, accept)},
		/* 15 */ bpf.RetConstant{Val: 0},
		/* 16 */ bpf.RetConstant{Val: 262144},
	}
}
