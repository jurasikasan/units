package pcap

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
)

func TestWrite(t *testing.T) {
	at := time.Date(2026, 12, 5, 10, 0, 1, 250_000_999, time.UTC)
	var buf bytes.Buffer
	if err := Write(&buf, []Frame{{At: at, Data: []byte{1, 2, 3}}}); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	le := binary.LittleEndian
	if len(b) != HeaderSize+RecordHeaderSize+3 {
		t.Fatalf("len = %d", len(b))
	}
	if le.Uint32(b[0:]) != 0xa1b2c3d4 || le.Uint16(b[4:]) != 2 || le.Uint16(b[6:]) != 4 || le.Uint32(b[20:]) != LinkEthernet {
		t.Errorf("header % x", b[:24])
	}
	r := b[24:]
	if le.Uint32(r[0:]) != uint32(at.Unix()) || le.Uint32(r[4:]) != 250000 || le.Uint32(r[8:]) != 3 || le.Uint32(r[12:]) != 3 {
		t.Errorf("record header % x", r[:16])
	}
	if !bytes.Equal(r[16:], []byte{1, 2, 3}) {
		t.Errorf("data % x", r[16:])
	}
}
