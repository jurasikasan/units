// Package rtpin receives RTP audio on one UDP port and turns it into
// time-placed streams of 16 kHz mono samples, one per sender.
//
// Rules implemented (C5 section 4):
//   - one port per session, several senders on it: each SSRC is a stream
//     of its own, with its own jitter buffer and time placement, up to a
//     cap of streams at once; a packet of a new SSRC over the cap is
//     dropped;
//   - a stream follows its sender's payload type (RFC 3550 §5.1 lets one
//     SSRC change it): between payload types of one clock (PCMU and PCMA)
//     each packet is decoded by its own type and nothing else changes;
//     onto another clock (G.711 and L16) the stream starts over, its time
//     base read anew from arrival but never behind what it already placed,
//     and what waited in the jitter buffer is dropped; a payload type
//     outside the three (a telephone-event, comfort noise) is dropped;
//   - PT 0 (PCMU) and PT 8 (PCMA) at 8 kHz are decoded per ITU-T G.711
//     and linearly interpolated to 16 kHz; PT 96 (L16 48 kHz mono,
//     network byte order) is averaged every 3 to 16 kHz;
//   - a sequence-ordered jitter buffer of 60 ms releases packets in
//     order; a sequence gap that stays missing for the buffer window is
//     filled with silence (one lost packet is one silence fill);
//   - sequence numbers are extended past the 16-bit wrap, so a stream
//     goes on past 65,536 packets; a packet older than the next expected
//     one (late past the window, or a duplicate) is dropped;
//   - RTP timestamps are extended past the 32-bit wrap (about 24.85 h at
//     48 kHz), the wrap cycle chosen so the RTP time since the previous
//     packet agrees with the arrival clock to within half a wrap; times
//     still come from the timestamps, arrival only picks the cycle.
package rtpin

import (
	"bytes"
	"encoding/binary"
	"net"
	"regexp"
	"sync"
	"time"

	rtp "github.com/pion/rtp"

	"github.com/jurasikasan/units/senses/hearing/internal/g711"
	"github.com/jurasikasan/units/senses/hearing/internal/resample"
)

// JitterWindow is how long a missing sequence number is buffered before
// it is filled with silence.
const JitterWindow = 60 * time.Millisecond

// Frame is a burst of 16 kHz samples of one stream, with the RTP-placed
// time of its first sample. On an In that observes, it carries the packet
// that released it too, and a packet that released no samples (a late one,
// a duplicate, one held in the jitter buffer) comes as a Frame with Packets
// and no Pcm.
type Frame struct {
	Source    uint32 // the stream's SSRC
	Name      string // who its sender says it is (cname); "" when it does not
	Pcm       []int16
	FirstTime time.Time
	Packets   []Packet
}

// Packet is how one packet of a stream came, for whoever measures the way
// (a recogniser of RTP quality taps rtpin, not the samples). Every
// packet of a stream's SSRC is one, whatever became of it: placed, held,
// dropped as late or as a duplicate, or not sound at all.
type Packet struct {
	Seq       uint16
	Timestamp uint32
	// Rate is the payload type's clock; 0 for a payload type that is not
	// sound (a telephone-event), whose timestamps are not the sound's.
	Rate    int
	Arrival time.Time // the arrival clock's
	// Played is whether its place had been played out already when it
	// came: the jitter buffer had released the packets after it, or filled
	// its place with silence.
	Played bool
}

// In is one session's audio input socket.
type In struct {
	conn *net.UDPConn
	out  chan Frame

	closeOnce sync.Once
	closed    chan struct{}

	// maxSources caps the streams at once; 0 is no cap.
	maxSources int
	// now is the arrival clock; nil is time.Now. Tests set it.
	now func() time.Time
	// observe makes every packet of a stream a Packet in the frames (Observe).
	observe bool

	mu         sync.Mutex
	streams    map[uint32]*stream
	lastPacket time.Time // of any stream
}

// stream is one sender's audio on the port: one SSRC.
type stream struct {
	ssrc         uint32
	name         string // the last its packets said (cname); "" none did
	pt           byte
	rate         int // the payload type's clock: 8000 (PT 0/8) or 48000 (PT 96)
	baseSeq      uint16
	nextOffset   int
	pending      map[int]*pend
	resampler    resample.Resampler
	outAcc       []int16
	outAccStart  time.Time
	haveAccStart bool
	firstTS      int64     // the extended RTP timestamp of the first accepted packet
	srcTotal     int64     // source samples placed so far (for lost-packet times)
	firstWall    time.Time // the wall clock, read once, at the stream's first packet
	extTS        int64     // the newest extended RTP timestamp seen
	refWall      time.Time // when the packet that set extTS arrived
	placedEnd    time.Time // where the last sample placed so far ends
	lastPacket   time.Time
	lastSrcCount int
}

type pend struct {
	pt      byte
	payload []byte
	ts      int64 // the packet's extended RTP timestamp
	t       time.Time
}

// New listens for RTP on port, on every interface: a sender reaches it
// by whatever name resolves to this host on its own network. port 0 lets
// the kernel pick a free port. maxSources caps the senders heard at once;
// 0 is no cap.
func New(port, maxSources int) (*In, error) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: port})
	if err != nil {
		return nil, err
	}
	in := &In{
		conn:       conn,
		out:        make(chan Frame, 64),
		closed:     make(chan struct{}),
		maxSources: maxSources,
		streams:    map[uint32]*stream{},
	}
	go in.readLoop()
	return in, nil
}

// Out is the stream of decoded frames. It is closed when Stop is called.
func (in *In) Out() <-chan Frame { return in.out }

// Port is the port as bound.
func (in *In) Port() int { return in.conn.LocalAddr().(*net.UDPAddr).Port }

func (in *In) clock() time.Time {
	if in.now != nil {
		return in.now()
	}
	return time.Now()
}

// LastPacket is the wall-clock time of the last accepted packet of any
// stream.
func (in *In) LastPacket() time.Time {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.lastPacket
}

// Sources is the streams heard now, each with the wall-clock time of its
// last accepted packet.
func (in *In) Sources() map[uint32]time.Time {
	in.mu.Lock()
	defer in.mu.Unlock()
	out := make(map[uint32]time.Time, len(in.streams))
	for ssrc, st := range in.streams {
		out[ssrc] = st.lastPacket
	}
	return out
}

// DropIdle forgets the streams with no packet since before, and says which:
// their places are free for new senders. A forgotten SSRC that sends again
// is a new stream.
func (in *In) DropIdle(before time.Time) []uint32 {
	in.mu.Lock()
	defer in.mu.Unlock()
	var gone []uint32
	for ssrc, st := range in.streams {
		if st.lastPacket.Before(before) {
			delete(in.streams, ssrc)
			gone = append(gone, ssrc)
		}
	}
	return gone
}

// Observe makes the frames carry every packet of a stream as it came
// (Frame.Packets), for a recogniser of the way rather than the sound. An In
// that does not observe carries none and pays nothing for it.
func (in *In) Observe() {
	in.mu.Lock()
	in.observe = true
	in.mu.Unlock()
}

// Stop closes the socket and the frame stream.
func (in *In) Stop() {
	in.closeOnce.Do(func() {
		close(in.closed)
		_ = in.conn.Close()
	})
}

func (in *In) readLoop() {
	defer close(in.out)
	buf := make([]byte, 65536)
	for {
		n, _, err := in.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		select {
		case <-in.closed:
			return
		default:
		}
		pkt := &rtp.Packet{}
		if err := pkt.Unmarshal(buf[:n]); err != nil {
			continue
		}
		select {
		case <-in.closed:
			return
		default:
		}
		frame, have := in.handle(pkt)
		if have {
			select {
			case in.out <- frame:
			case <-in.closed:
				return
			}
		}
	}
}

func (in *In) handle(pkt *rtp.Packet) (Frame, bool) {
	in.mu.Lock()
	defer in.mu.Unlock()

	now := in.clock()
	if !in.observe {
		frame, have := in.place(pkt, now)
		frame.Name = in.nameOf(pkt)
		return frame, have
	}
	// Observed before it is placed: whether its place was played out yet is
	// the stream's state before this packet.
	var seen *Packet
	if st := in.streams[pkt.SSRC]; st != nil {
		seen = st.observe(pkt, now)
	}
	frame, have := in.place(pkt, now)
	if seen == nil && in.streams[pkt.SSRC] != nil {
		seen = &Packet{Seq: pkt.SequenceNumber, Timestamp: pkt.Timestamp, Rate: clockOf(pkt.PayloadType), Arrival: now}
	}
	if seen == nil {
		return frame, have // not a stream: over the cap, or not sound
	}
	frame.Source, frame.Name = pkt.SSRC, in.nameOf(pkt)
	frame.Packets = []Packet{*seen}
	return frame, true
}

// CNAMEID is the local identifier of the CNAME header extension
// (urn:ietf:params:rtp-hdrext:sdes:cname, RFC 7941), fixed by C5 §4.1 as the
// payload types are: there is no signalling to agree on one.
const CNAMEID = 1

// nameRule is a SenML name (RFC 8428 §4.5.1) that is a URN: what else a
// sender may put under that identifier is no name to hearing.
var nameRule = regexp.MustCompile(`^urn:[A-Za-z0-9:./_-]{1,251}$`)

// cname is who pkt says its sender is: its CNAME in a header extension of
// RFC 8285's two-byte form, "" when it says none.
func cname(pkt *rtp.Packet) string {
	if !pkt.Extension || pkt.ExtensionProfile != 0x1000 {
		return ""
	}
	if b := pkt.GetExtension(CNAMEID); nameRule.Match(b) {
		return string(b)
	}
	return ""
}

// nameOf is the name of pkt's stream, by pkt when it says one: a sender need
// not say it on every packet.
func (in *In) nameOf(pkt *rtp.Packet) string {
	st := in.streams[pkt.SSRC]
	if st == nil {
		return ""
	}
	if n := cname(pkt); n != "" {
		st.name = n
	}
	return st.name
}

// observe is what a packet of the stream says about the way it came.
func (st *stream) observe(pkt *rtp.Packet, now time.Time) *Packet {
	expected := st.baseSeq + uint16(st.nextOffset)
	return &Packet{
		Seq:       pkt.SequenceNumber,
		Timestamp: pkt.Timestamp,
		Rate:      clockOf(pkt.PayloadType),
		Arrival:   now,
		Played:    int16(pkt.SequenceNumber-expected) < 0,
	}
}

// place takes a packet into its stream, and gives the samples it releases.
func (in *In) place(pkt *rtp.Packet, now time.Time) (Frame, bool) {
	st, known := in.streams[pkt.SSRC]
	if !known {
		if pkt.SSRC == 0 {
			return Frame{}, false
		}
		if in.maxSources > 0 && len(in.streams) >= in.maxSources {
			return Frame{}, false // the ear is full: a new sender waits for a place
		}
		rate := clockOf(pkt.PayloadType)
		if rate == 0 {
			return Frame{}, false
		}
		st = newStream(pkt, rate, now)
		in.streams[pkt.SSRC] = st
	} else if clockOf(pkt.PayloadType) == 0 {
		return Frame{}, false // a telephone-event, comfort noise: not sound to hear
	}

	// The offset is extended past the 16-bit wrap (RFC 3550 A.1): it is
	// read as the signed distance from the next expected sequence number,
	// so a stream longer than 65,536 packets keeps its order.
	expected := st.baseSeq + uint16(st.nextOffset)
	offset := st.nextOffset + int(int16(pkt.SequenceNumber-expected))
	if offset < st.nextOffset {
		return Frame{}, false // late past its window, or a duplicate
	}

	// The sender changed its payload type (RFC 3550 §5.1 allows it within
	// an SSRC; a line switches G.711 flavour when the answer picks another
	// than early media had). On the same clock each packet is decoded by its
	// own type (pushPayload), and the sequence, the time base and the
	// interpolation go on. On another clock the timestamps of before and
	// after cannot be read against each other (RFC 7160), so the stream
	// starts over from this packet: its times are read anew from arrival,
	// never behind what was already placed, and packets still waiting in
	// the jitter buffer, at most JitterWindow of them, are dropped. A late
	// packet of the old clock is then older than the new start and dropped
	// above, so it cannot switch the stream back.
	if pkt.PayloadType != st.pt {
		if rate := clockOf(pkt.PayloadType); rate != st.rate {
			from := now
			if st.placedEnd.After(from) {
				from = st.placedEnd
			}
			name := st.name
			st = newStream(pkt, rate, from)
			st.refWall, st.name = now, name
			in.streams[pkt.SSRC] = st
			offset = 0
		}
		st.pt = pkt.PayloadType
	}

	ts := st.extend(pkt.Timestamp, now)
	if ts > st.extTS {
		st.extTS, st.refWall = ts, now
	}
	st.lastPacket = now
	in.lastPacket = now

	if offset == st.nextOffset {
		st.pushPayload(pkt.PayloadType, pkt.Payload, ts)
		st.nextOffset++
		st.drainPending()
	} else if _, exists := st.pending[offset]; !exists {
		// Its own copy: the payload is a slice of readLoop's buffer, which
		// the next packet is read into.
		st.pending[offset] = &pend{pt: pkt.PayloadType, payload: bytes.Clone(pkt.Payload), ts: ts, t: now}
		st.flushStale(now)
	}

	if len(st.outAcc) == 0 {
		return Frame{}, false
	}
	frame := Frame{Source: st.ssrc, Pcm: st.outAcc, FirstTime: st.outAccStart}
	st.outAcc = nil
	st.haveAccStart = false
	return frame, true
}

// clockOf is a payload type's RTP clock, or 0 for one hearing does not hear.
func clockOf(pt byte) int {
	switch pt {
	case 0, 8:
		return 8000
	case 96:
		return 48000
	}
	return 0
}

// newStream is a stream whose first packet is pkt, its time base at wall.
// C5 §3: times are placed by the RTP timestamps. The wall clock is read
// exactly once, at the stream's first packet; from then on packet times
// derive from pkt.Timestamp, arrival only choosing the wrap cycle (extend).
func newStream(pkt *rtp.Packet, rate int, wall time.Time) *stream {
	st := &stream{
		ssrc:         pkt.SSRC,
		pt:           pkt.PayloadType,
		rate:         rate,
		baseSeq:      pkt.SequenceNumber,
		pending:      map[int]*pend{},
		firstWall:    wall,
		firstTS:      int64(pkt.Timestamp),
		extTS:        int64(pkt.Timestamp),
		refWall:      wall,
		lastSrcCount: 160,
	}
	st.resampler.SetRate(rate)
	return st
}

// extend places a 32-bit RTP timestamp on the stream's 64-bit timeline.
// Of the timestamps that read as ts modulo 2^32, it takes the one nearest
// to where the RTP clock should be by now: the newest timestamp seen, moved
// on by the wall time since its packet arrived. So a reordered packet lands
// just behind, a long session goes on past the wrap, and a silence longer
// than half a wrap (about 12.4 h at 48 kHz) still reads forward. Arrival
// only chooses the cycle; the time comes from ts itself (C5 §3).
func (st *stream) extend(ts uint32, now time.Time) int64 {
	// in microseconds, so a silence of years does not overflow the product
	expect := st.extTS + int64(now.Sub(st.refWall)/time.Microsecond)*int64(st.rate)/1e6
	return expect + int64(int32(ts-uint32(expect)))
}

func (st *stream) drainPending() {
	for {
		p, ok := st.pending[st.nextOffset]
		if !ok {
			return
		}
		delete(st.pending, st.nextOffset)
		st.pushPayload(p.pt, p.payload, p.ts)
		st.nextOffset++
	}
}

func (st *stream) flushStale(now time.Time) {
	minOff := -1
	var minP *pend
	for off, p := range st.pending {
		if minOff == -1 || off < minOff {
			minOff = off
			minP = p
		}
	}
	if minOff < 0 || now.Sub(minP.t) < JitterWindow {
		return
	}
	for st.nextOffset < minOff {
		st.pushSilence()
		st.nextOffset++
	}
	delete(st.pending, minOff)
	st.pushPayload(minP.pt, minP.payload, minP.ts)
	st.nextOffset++
	// The packets right behind it are here already: they play now, not one
	// per packet that comes later, which kept the stream a buffer behind
	// for good after every loss.
	st.drainPending()
}

// pushPayload decodes one packet by its own payload type: a sender that
// switched between PCMU and PCMA has packets of both in the buffer.
func (st *stream) pushPayload(pt byte, payload []byte, ts int64) {
	var src []int16
	switch pt {
	case 0:
		src = make([]int16, len(payload))
		for i, b := range payload {
			src[i] = g711.Ulaw(b)
		}
	case 8:
		src = make([]int16, len(payload))
		for i, b := range payload {
			src[i] = g711.Alaw(b)
		}
	case 96:
		src = make([]int16, len(payload)/2)
		for i := range src {
			src[i] = int16(binary.BigEndian.Uint16(payload[2*i:]))
		}
	}
	st.lastSrcCount = len(src)
	st.pushSamples(src, ts)
}

// pushSilence fills one lost packet with silence (size of a normal
// packet for this codec). The lost packet's own RTP timestamp is
// unknown, so it is estimated as the sender's clock continuing from
// the last known stream position.
func (st *stream) pushSilence() {
	src := make([]int16, st.lastSrcCount)
	st.pushSamples(src, st.firstTS+st.srcTotal)
}

func (st *stream) pushSamples(src []int16, ts int64) {
	at := st.firstWall.Add(ticks(ts-st.firstTS, st.rate))
	st.placedEnd = at.Add(ticks(int64(len(src)), st.rate))
	if !st.haveAccStart {
		// C5 §3: "placed by the RTP timestamps of the packets". The
		// time of this sample is firstWall + (pkt.Timestamp -
		// firstTimestamp)/rate, where rate is the payload type's clock
		// (PT 0/8: 8000, PT 96: 48000), on timestamps extended past the
		// 32-bit wrap (extend), so a session longer than a wrap keeps its
		// times increasing. Packet gaps (a sender suppressing silence) land
		// where the RTP clock says; arrival only chooses the wrap cycle.
		st.outAccStart = at
		st.haveAccStart = true
	}
	out := st.resampler.Push(src)
	st.srcTotal += int64(len(src))
	if len(out) == 0 {
		return
	}
	st.outAcc = append(st.outAcc, out...)
}

// ticks is n samples of a rate-Hz clock as a duration, whole seconds apart
// so that a session of days does not overflow the nanoseconds.
func ticks(n int64, rate int) time.Duration {
	r := int64(rate)
	return time.Duration(n/r)*time.Second + time.Duration(n%r)*time.Second/time.Duration(r)
}
