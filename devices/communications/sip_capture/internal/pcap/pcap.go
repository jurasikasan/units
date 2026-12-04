// Package pcap writes a classic pcap (libpcap's own format, microsecond
// timestamps, little endian) of Ethernet frames. Nothing else: no pcapng, no
// reading.
package pcap

import (
	"encoding/binary"
	"io"
	"time"
)

// LinkEthernet is the link type of every frame written.
const LinkEthernet = 1

// Snaplen is the largest frame the file says it may hold.
const Snaplen = 262144

// Frame is one link-layer frame and when it was seen.
type Frame struct {
	At   time.Time
	Data []byte
}

// HeaderSize and RecordHeaderSize are what the format adds around the frames.
const (
	HeaderSize       = 24
	RecordHeaderSize = 16
)

// Write writes the file header and the frames, in the order given.
func Write(w io.Writer, frames []Frame) error {
	var hdr [HeaderSize]byte
	le := binary.LittleEndian
	le.PutUint32(hdr[0:4], 0xa1b2c3d4)
	le.PutUint16(hdr[4:6], 2)
	le.PutUint16(hdr[6:8], 4)
	// thiszone and sigfigs stay 0
	le.PutUint32(hdr[16:20], Snaplen)
	le.PutUint32(hdr[20:24], LinkEthernet)
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	var rec [RecordHeaderSize]byte
	for _, f := range frames {
		us := f.At.UnixMicro()
		le.PutUint32(rec[0:4], uint32(us/1e6))
		le.PutUint32(rec[4:8], uint32(us%1e6))
		le.PutUint32(rec[8:12], uint32(len(f.Data)))
		le.PutUint32(rec[12:16], uint32(len(f.Data)))
		if _, err := w.Write(rec[:]); err != nil {
			return err
		}
		if _, err := w.Write(f.Data); err != nil {
			return err
		}
	}
	return nil
}
