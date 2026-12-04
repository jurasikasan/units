// Package cut sorts the phone's packets into calls: a call is its SIP Call-ID,
// and the RTP that goes to or from the media addresses its SDP named. When a
// call is over, and a short while after (stragglers, the ACK), it is handed
// out whole, its frames in the order seen.
//
// Direction comes from the capture: what the phone sent is Out. The phone's
// own media is matched by port, since the address it puts in SDP may be one
// it is reached on rather than one it has; the far end's by address and port.
package cut

import (
	"net/netip"
	"sort"
	"time"

	"github.com/jurasikasan/units/devices/communications/sip_capture/internal/pcap"
)

// Packet is one frame the phone sent (Out) or received.
type Packet struct {
	At   time.Time
	Data []byte
	Out  bool
}

// How a call's capture was closed.
const (
	CutEnded = "ended" // its BYE was answered, or its INVITE refused
	CutIdle  = "idle"  // nothing of it was seen for Config.Idle
)

// Config is what the cutter needs of the phone and of its own patience.
type Config struct {
	SIPPort  uint16        // the phone's SIP port
	Linger   time.Duration // kept open after the end, for what still comes
	Idle     time.Duration // a call nothing is seen of this long is closed
	MaxBytes int           // a call's frames beyond this are not kept
}

// Call is one call's capture.
type Call struct {
	SIPCallID string
	From, To  string // the INVITE's, their URIs
	Started   time.Time
	Ended     time.Time
	Cut       string // CutEnded | CutIdle
	Truncated bool   // frames past MaxBytes were left out
	Frames    []pcap.Frame
}

type call struct {
	Call
	last     time.Time
	endAt    time.Time
	answered bool
	bytes    int
	local    map[uint16]bool         // the phone's media ports
	remote   map[netip.AddrPort]bool // the far end's media addresses
}

// Cutter holds the calls in progress. It is not safe for concurrent use.
type Cutter struct {
	cfg   Config
	calls map[string]*call
	frags map[fragKey]*fragBuf
}

// New makes a cutter.
func New(cfg Config) *Cutter {
	return &Cutter{cfg: cfg, calls: map[string]*call{}, frags: map[fragKey]*fragBuf{}}
}

// Add takes one frame. What belongs to no call is dropped.
func (c *Cutter) Add(p Packet) {
	d, ok := c.udp(p)
	if !ok {
		return
	}
	if (d.out && d.src.Port() == c.cfg.SIPPort) || (!d.out && d.dst.Port() == c.cfg.SIPPort) {
		c.sip(d)
		return
	}
	for _, k := range c.calls {
		if k.media(d) {
			c.keep(k, d)
			return
		}
	}
}

func (c *Cutter) sip(d datagram) {
	m, ok := parseSIP(d.payload)
	if !ok {
		return
	}
	k := c.calls[m.callID]
	if k == nil {
		if m.method != "INVITE" || m.toTag {
			return // not a call's start: OPTIONS, REGISTER, a dialog already gone
		}
		k = &call{
			Call:   Call{SIPCallID: m.callID, From: uri(m.from), To: uri(m.to), Started: d.at},
			local:  map[uint16]bool{},
			remote: map[netip.AddrPort]bool{},
		}
		c.calls[m.callID] = k
	}
	c.keep(k, d)
	for _, a := range m.media {
		if d.out {
			k.local[a.Port()], k.local[a.Port()+1] = true, true
		} else {
			k.remote[a] = true
			k.remote[netip.AddrPortFrom(a.Addr(), a.Port()+1)] = true
		}
	}
	if m.status >= 200 && k.endAt.IsZero() {
		switch {
		case m.cseqMethod == "INVITE" && m.status < 300:
			k.answered = true
		case m.cseqMethod == "INVITE" && !k.answered:
			k.endAt = d.at
		case m.cseqMethod == "BYE":
			k.endAt = d.at
		}
	}
}

func (k *call) media(d datagram) bool {
	if d.out {
		return k.local[d.src.Port()] || k.remote[d.dst]
	}
	return k.local[d.dst.Port()] || k.remote[d.src]
}

func (c *Cutter) keep(k *call, d datagram) {
	k.last = d.at
	for _, f := range d.frames {
		if c.cfg.MaxBytes > 0 && k.bytes+len(f.Data) > c.cfg.MaxBytes {
			k.Truncated = true
			continue
		}
		k.bytes += len(f.Data)
		k.Frames = append(k.Frames, pcap.Frame{At: f.At, Data: f.Data})
	}
}

// Due hands out the calls whose capture is closed by now, oldest first, and
// forgets them.
func (c *Cutter) Due(now time.Time) []Call {
	var out []Call
	for id, k := range c.calls {
		switch {
		case !k.endAt.IsZero() && now.Sub(k.endAt) >= c.cfg.Linger:
			k.Cut, k.Ended = CutEnded, k.endAt
		case now.Sub(k.last) >= c.cfg.Idle:
			k.Cut, k.Ended = CutIdle, k.last
		default:
			continue
		}
		delete(c.calls, id)
		out = append(out, k.Call)
	}
	for key, b := range c.frags {
		if now.Sub(b.first) > 30*time.Second {
			delete(c.frags, key)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.Before(out[j].Started) })
	return out
}

// Open is how many calls are in progress.
func (c *Cutter) Open() int { return len(c.calls) }
