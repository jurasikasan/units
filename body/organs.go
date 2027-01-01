package body

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jurasikasan/units/shared/events"
)

// Organs (CONTRACT §1, §2.7): the body's ear, eye and mouth. Each is a
// place of its own, a UDP port (the eye a pair: RTP, RTCP above) from the
// host's range, and everything that reaches a sense, or leaves the ability,
// goes through one. The ear and the eye relay what arrives to their sense's
// session, unchanged; the mouth takes what speaking sends and copies it to
// every target paired with it, under its own SSRC.

// Event types of the organs, on the body's stream.
const (
	organOpened   = "body.organ-opened"
	organClosed   = "body.organ-closed"
	organPaired   = "body.organ-paired"
	organUnpaired = "body.organ-unpaired"
	// A sense's session got behind an organ, or left it: from attached on,
	// what the organ takes reaches the sense (its ready bus answers).
	senseAttached = "body.sense-attached"
	senseDetached = "body.sense-detached"
)

// Event types of the body itself, on its stream: made (new, or anew from
// another spec — its organs new) and let go.
const (
	bodyMade  = "body.made"
	bodyLetGo = "body.let-go"
)

// rtpClock is the mouth's clock rate: speaking's L16 at 48 kHz.
const rtpClock = 48000

// ErrNoPorts is an organ that found no free port in the host's range.
var ErrNoPorts = errors.New("no_ports")

// portPool hands out the host's organ ports. min 0: any free port the
// system gives (tests), on 127.0.0.1.
type portPool struct {
	host     string // the host the addresses are given out with
	min, max int

	mu   sync.Mutex
	used map[int]bool
}

func newPortPool(host string, min, max int) *portPool {
	return &portPool{host: host, min: min, max: max, used: map[int]bool{}}
}

// take binds n consecutive UDP ports (n 2: an even one and the one above,
// RTP and RTCP) and gives their sockets.
func (p *portPool) take(n int) ([]*net.UDPConn, error) {
	if p.min == 0 {
		return takeAny(n)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	step := 1
	start := p.min
	if n == 2 {
		step = 2
		start += start % 2
	}
	for base := start; base+n-1 <= p.max; base += step {
		if p.used[base] || (n == 2 && p.used[base+1]) {
			continue
		}
		conns, err := bindAt("", base, n)
		if err != nil {
			continue // taken by someone else on the box
		}
		for i := 0; i < n; i++ {
			p.used[base+i] = true
		}
		return conns, nil
	}
	return nil, fmt.Errorf("%w: no %d free in %d-%d", ErrNoPorts, n, p.min, p.max)
}

func (p *portPool) give(conns []*net.UDPConn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range conns {
		delete(p.used, c.LocalAddr().(*net.UDPAddr).Port)
		_ = c.Close()
	}
}

func (p *portPool) address(c *net.UDPConn) string {
	return net.JoinHostPort(p.host, strconv.Itoa(c.LocalAddr().(*net.UDPAddr).Port))
}

func bindAt(ip string, base, n int) ([]*net.UDPConn, error) {
	var conns []*net.UDPConn
	for i := 0; i < n; i++ {
		c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(ip), Port: base + i})
		if err != nil {
			for _, c := range conns {
				_ = c.Close()
			}
			return nil, err
		}
		conns = append(conns, c)
	}
	return conns, nil
}

func takeAny(n int) ([]*net.UDPConn, error) {
	for try := 0; try < 64; try++ {
		c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			return nil, err
		}
		if n == 1 {
			return []*net.UDPConn{c}, nil
		}
		port := c.LocalAddr().(*net.UDPAddr).Port
		_ = c.Close()
		if port%2 == 1 || port+1 > 65535 {
			continue
		}
		if conns, err := bindAt("127.0.0.1", port, 2); err == nil {
			return conns, nil
		}
	}
	return nil, fmt.Errorf("%w: no free pair", ErrNoPorts)
}

// organCounts are an organ's packets: in, out, and dropped by reason.
type organCounts struct {
	In, Out                   atomic.Int64
	Closed, NoSense, NoTarget atomic.Int64
	Bad, Errors               atomic.Int64
	WordsOut, WordsRefused    atomic.Int64 // the mouth's, to targets of words (words.go)
}

func (c *organCounts) snapshot() map[string]int64 {
	return map[string]int64{"in": c.In.Load(), "out": c.Out.Load(),
		"dropped_closed": c.Closed.Load(), "dropped_no_sense": c.NoSense.Load(),
		"dropped_no_target": c.NoTarget.Load(), "dropped_bad": c.Bad.Load(), "errors": c.Errors.Load()}
}

// organ is an ear, an eye or a mouth.
type organ struct {
	kind  string         // ear, eye, mouth
	conns []*net.UDPConn // the eye's: RTP, RTCP
	addr  string         // where it is reached: the first port's host:port
	n     organCounts

	mu      sync.Mutex
	open    bool
	dest    []*net.UDPAddr    // the ear's and the eye's: their sense session's input, one per port
	session string            // the ear's and the eye's: the id of that session; empty while there is none
	taps    map[string]*tap   // the ear's and the eye's: id → who listens to it (taps.go)
	silent  bool              // the ear's and the eye's: the sense did not answer its last check
	gone    bool              // its body was let go: no tap is attached any more
	targets map[string]target // the mouth's: id → where it sends
	voice   voiceState        // the mouth's rewriting state
}

type target struct {
	to   string       // where its sound goes; "" nowhere
	addr *net.UDPAddr // to, resolved
	in   string       // where its words go; "" nowhere
	as   string       // whom the mouth is to that target; "" its SSRC says
	ext  []byte       // as, as the packets there carry it (cnameExt)
}

// cnameID is the local identifier of the CNAME header extension
// (urn:ietf:params:rtp-hdrext:sdes:cname, RFC 7941) on a mouth's packets and
// in its listener (hearing CONTRACT §4.1), fixed as payload type 96 is: there is no
// signalling between them to agree on one.
const cnameID = 1

// asRule is a SenML name (RFC 8428 §4.5.1) that is a URN, as a body or a
// thing is named to a sense.
var asRule = regexp.MustCompile(`^urn:[A-Za-z0-9:./_-]{1,251}$`)

// cnameExt is as in an RTP header extension: RFC 8285's two-byte header (a
// name may be longer than the one-byte form's 16), one element, padded to
// whole words.
func cnameExt(as string) []byte {
	if as == "" {
		return nil
	}
	words := (2 + len(as) + 3) / 4
	ext := make([]byte, 4+4*words)
	binary.BigEndian.PutUint16(ext, 0x1000)
	binary.BigEndian.PutUint16(ext[2:], uint16(words))
	ext[4], ext[5] = cnameID, byte(len(as))
	copy(ext[6:], as)
	return ext
}

// putExt is pkt with ext in its header; pkt itself when there is none to put,
// or it has an extension already (speaking sends none).
func putExt(pkt, ext []byte) []byte {
	head := 12 + 4*int(pkt[0]&0x0f)
	if len(ext) == 0 || pkt[0]&0x10 != 0 || len(pkt) < head {
		return pkt
	}
	out := make([]byte, 0, len(pkt)+len(ext))
	out = append(append(append(out, pkt[:head]...), ext...), pkt[head:]...)
	out[0] |= 0x10
	return out
}

// voiceState carries the mouth's own stream across speaking's sessions: one
// SSRC, its sequence and timestamp going on where they were.
type voiceState struct {
	ssrc            uint32
	started         bool
	inSSRC          uint32
	seqOff          uint16
	tsOff           uint32
	lastSeq, lastTS uint32
	lastAt          time.Time
}

// OrganView is an organ as GET /bodies/<name>/organs and health tell it.
type OrganView struct {
	Address string `json:"address"`
	Open    bool   `json:"open"`
	Sense   bool   `json:"sense,omitempty"`
	Session string `json:"session,omitempty"` // the ear's and the eye's: the sense session behind it (UNIT-223)
	// Answers is false, and present only then, while the sense behind it does
	// not answer: it is down, and the session may be gone with it (UNIT-285).
	Answers *bool              `json:"answers,omitempty"`
	Targets map[string]string  `json:"targets,omitempty"`
	Words   map[string]string  `json:"words,omitempty"` // the mouth's: which targets are told in words, and where
	Taps    map[string]TapView `json:"taps,omitempty"`  // the ear's and the eye's: who listens to it
	Counts  map[string]int64   `json:"counts"`
}

func (o *organ) view() OrganView {
	o.mu.Lock()
	defer o.mu.Unlock()
	v := OrganView{Address: o.addr, Open: o.open, Sense: o.dest != nil, Counts: o.n.snapshot()}
	if v.Sense {
		v.Session = o.session
		if o.silent {
			v.Answers = new(bool)
		}
	}
	if o.kind == "mouth" {
		v.Sense = false
		v.Targets = map[string]string{}
		for id, t := range o.targets {
			v.Targets[id] = t.to
			if t.in != "" {
				if v.Words == nil {
					v.Words = map[string]string{}
				}
				v.Words[id] = t.in
			}
		}
		v.Counts["words_out"], v.Counts["words_refused"] = o.n.WordsOut.Load(), o.n.WordsRefused.Load()
	}
	if len(o.taps) > 0 {
		v.Taps = map[string]TapView{}
		for id, t := range o.taps {
			v.Taps[id] = t.view()
		}
	}
	return v
}

// attach points the ear or the eye at its sense's session input (host:port;
// the eye's RTCP goes to the port above), session the id of that session, or
// at nothing.
func (o *organ) attach(at, session string) error {
	o.setSilent(false)
	if at == "" {
		o.mu.Lock()
		o.dest, o.session = nil, ""
		o.mu.Unlock()
		return nil
	}
	first, err := net.ResolveUDPAddr("udp", at)
	if err != nil {
		o.mu.Lock()
		o.dest, o.session = nil, ""
		o.mu.Unlock()
		return err
	}
	dest := []*net.UDPAddr{first}
	for i := 1; i < len(o.conns); i++ {
		next := *first
		next.Port = first.Port + i
		dest = append(dest, &next)
	}
	o.mu.Lock()
	o.dest, o.session = dest, session
	o.mu.Unlock()
	return nil
}

// setSilent notes whether the sense behind it answers; changed: it was not so.
func (o *organ) setSilent(silent bool) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	changed := o.silent != silent
	o.silent = silent
	return changed
}

// relay forwards what arrives on port i to the sense, while the organ is
// open and has a sense, and then to its taps, while it is open; until the
// socket closes.
func (o *organ) relay(i int) {
	buf := make([]byte, 65536)
	for {
		n, _, err := o.conns[i].ReadFromUDP(buf)
		if err != nil {
			return
		}
		o.n.In.Add(1)
		o.mu.Lock()
		open, dest, taps := o.open, o.dest, o.tapsNow()
		o.mu.Unlock()
		switch {
		case !open:
			o.n.Closed.Add(1)
		case dest == nil:
			o.n.NoSense.Add(1)
		default:
			if _, err := o.conns[i].WriteToUDP(buf[:n], dest[i]); err != nil {
				o.n.Errors.Add(1)
			} else {
				o.n.Out.Add(1)
			}
		}
		if open && len(taps) > 0 {
			raw := bytes.Clone(buf[:n])
			for _, t := range taps {
				t.packet(tapPacket{port: i, raw: raw})
			}
		}
	}
}

// speak copies what speaking sends to every target of sound, under the mouth's own
// SSRC, its sequence and timestamp continuous across speaking's sessions, and
// to a target paired with an as, under that name too.
func (o *organ) speak() {
	buf := make([]byte, 65536)
	for {
		n, _, err := o.conns[0].ReadFromUDP(buf)
		if err != nil {
			return
		}
		o.n.In.Add(1)
		pkt := buf[:n]
		if n < 12 || pkt[0]>>6 != 2 {
			o.n.Bad.Add(1)
			continue
		}
		o.mu.Lock()
		o.voice.rewrite(pkt, time.Now())
		open := o.open
		ts := make([]target, 0, len(o.targets))
		for _, t := range o.targets {
			if t.addr != nil {
				ts = append(ts, t)
			}
		}
		o.mu.Unlock()
		switch {
		case !open:
			o.n.Closed.Add(1)
		case len(ts) == 0:
			o.n.NoTarget.Add(1)
		default:
			for _, t := range ts {
				if _, err := o.conns[0].WriteToUDP(putExt(pkt, t.ext), t.addr); err != nil {
					o.n.Errors.Add(1)
				} else {
					o.n.Out.Add(1)
				}
			}
		}
	}
}

// rewrite puts pkt under the mouth's SSRC. A new incoming SSRC (speaking
// opened another session) goes on from where the last one ended: the next
// sequence number, the timestamp moved on by the wall time between them.
func (v *voiceState) rewrite(pkt []byte, now time.Time) {
	inSSRC := binary.BigEndian.Uint32(pkt[8:12])
	inSeq := binary.BigEndian.Uint16(pkt[2:4])
	inTS := binary.BigEndian.Uint32(pkt[4:8])
	if !v.started || inSSRC != v.inSSRC {
		if v.started {
			gap := uint32(now.Sub(v.lastAt).Seconds() * rtpClock)
			if gap == 0 {
				gap = rtpClock / 50
			}
			v.seqOff = uint16(v.lastSeq) + 1 - inSeq
			v.tsOff = v.lastTS + gap - inTS
		}
		v.started, v.inSSRC = true, inSSRC
	}
	seq := inSeq + v.seqOff
	ts := inTS + v.tsOff
	binary.BigEndian.PutUint16(pkt[2:4], seq)
	binary.BigEndian.PutUint32(pkt[4:8], ts)
	binary.BigEndian.PutUint32(pkt[8:12], v.ssrc)
	v.lastSeq, v.lastTS, v.lastAt = uint32(seq), ts, now
}

// voiceSSRC is a body's mouth's SSRC: from its id, the same on every start,
// so its voice stays one source to whoever hears it.
func voiceSSRC(id string) uint32 {
	sum := sha256.Sum256([]byte("urn:units:body:voice:" + id))
	return binary.BigEndian.Uint32(sum[:4])
}

// newOrgan binds an organ's ports and starts it, open.
func newOrgan(pool *portPool, kind string, ports int) (*organ, error) {
	conns, err := pool.take(ports)
	if err != nil {
		return nil, err
	}
	o := &organ{kind: kind, conns: conns, addr: pool.address(conns[0]), open: true,
		targets: map[string]target{}, taps: map[string]*tap{}}
	if kind == "mouth" {
		go o.speak()
	} else {
		for i := range conns {
			go o.relay(i)
		}
	}
	return o, nil
}

// organs is a body's set: an ear with hearing, an eye with sight, a mouth
// with a voice.
type organs struct {
	pool            *portPool
	ear, eye, mouth *organ
}

func (b *Body) makeOrgans() error {
	pool := b.Cfg.pool
	if pool == nil {
		pool = newPortPool("127.0.0.1", 0, 0)
	}
	b.organs.pool = pool
	var err error
	if b.hearing != nil {
		if b.organs.ear, err = newOrgan(pool, "ear", 1); err != nil {
			b.closeOrgans()
			return err
		}
		b.hearing.organ = b.organs.ear
	}
	if b.sight != nil {
		if b.organs.eye, err = newOrgan(pool, "eye", 2); err != nil {
			b.closeOrgans()
			return err
		}
		b.sight.organ = b.organs.eye
	}
	if b.speaking != nil {
		if b.organs.mouth, err = newOrgan(pool, "mouth", 1); err != nil {
			b.closeOrgans()
			return err
		}
		b.organs.mouth.voice.ssrc = voiceSSRC(b.Cfg.ID.String())
	}
	return nil
}

func (b *Body) closeOrgans() {
	for _, o := range []*organ{b.organs.ear, b.organs.eye, b.organs.mouth} {
		if o != nil {
			o.closeTaps()
			b.organs.pool.give(o.conns)
		}
	}
}

// Organ is the body's organ of that kind, or nil.
func (b *Body) Organ(kind string) *organ {
	switch kind {
	case "ear":
		return b.organs.ear
	case "eye":
		return b.organs.eye
	case "mouth":
		return b.organs.mouth
	}
	return nil
}

// Organs is every organ it has, as told.
func (b *Body) Organs() map[string]OrganView {
	out := map[string]OrganView{}
	for _, k := range []string{"ear", "eye", "mouth"} {
		if o := b.Organ(k); o != nil {
			out[k] = o.view()
		}
	}
	return out
}

// SetOpen opens or closes an organ; a change is recorded on the body's
// stream. changed: it was not so already.
func (b *Body) SetOpen(ctx context.Context, kind string, open bool) (bool, error) {
	o := b.Organ(kind)
	if o == nil {
		return false, fmt.Errorf("not_found: this body has no %s", kind)
	}
	o.mu.Lock()
	changed := o.open != open
	o.open = open
	o.mu.Unlock()
	if changed && !open {
		switch kind {
		case "mouth":
			b.wordsCut()
		case "ear":
			// It hears nobody now; whoever it heard begin in words may end
			// unheard, and must not hold its mouth back for that.
			b.endOfInput("")
		}
	}
	if changed {
		typ := organClosed
		if open {
			typ = organOpened
		}
		b.record(ctx, typ, map[string]any{"organ": kind})
		b.Log.Info("organ: "+map[bool]string{true: "opened", false: "closed"}[open], "organ", kind)
	}
	return changed, nil
}

// Pair aims the mouth at one more target, or moves the target of that id: to
// (host:port) takes its sound, in (a URL) its words; one of them may be
// empty. as, when not empty, is whom the mouth is to that target: said
// by whoever plays space, carried on every packet there. created: there was
// none of that id.
func (b *Body) Pair(ctx context.Context, id, to, in, as string) (bool, error) {
	o := b.organs.mouth
	if o == nil {
		return false, errors.New("not_found: this body has no mouth")
	}
	if err := CheckName(id); err != nil {
		return false, fmt.Errorf("bad_argument: target id: %v", err)
	}
	if as != "" && !asRule.MatchString(as) {
		return false, fmt.Errorf("bad_argument: as %q: a URN like urn:body:a: is wanted, of a SenML name's characters", as)
	}
	if in != "" {
		if err := checkIn(in, as); err != nil {
			return false, err
		}
	}
	var addr *net.UDPAddr
	if to != "" || in == "" {
		host, port, err := net.SplitHostPort(to)
		if err != nil || host == "" || port == "" {
			return false, fmt.Errorf("bad_argument: to %q is not host:port", to)
		}
		if addr, err = net.ResolveUDPAddr("udp", to); err != nil {
			return false, fmt.Errorf("bad_argument: to %q: %v", to, err)
		}
	}
	o.mu.Lock()
	old, had := o.targets[id]
	now := target{to: to, addr: addr, in: in, as: as, ext: cnameExt(as)}
	o.targets[id] = now
	o.mu.Unlock()
	if had && old.to == to && old.in == in && old.as == as {
		return false, nil
	}
	if had && (old.in != in || old.as != as) {
		b.wordsLeave(id, old)
	}
	data := targetData(id, now)
	if as != "" {
		data["as"] = as
	}
	b.record(ctx, organPaired, data)
	b.Log.Info("organ: paired", "organ", "mouth", "target", id, "to", to, "in", in, "as", as)
	return !had, nil
}

// targetData is a target as its pairing and unpairing are recorded.
func targetData(id string, t target) map[string]any {
	d := map[string]any{"organ": "mouth", "target": id}
	if t.to != "" {
		d["to"] = t.to
	}
	if t.in != "" {
		d["in"] = t.in
	}
	return d
}

// Unpair takes a target from the mouth. false: there was none of that id.
func (b *Body) Unpair(ctx context.Context, id string) bool {
	o := b.organs.mouth
	if o == nil {
		return false
	}
	o.mu.Lock()
	t, had := o.targets[id]
	delete(o.targets, id)
	o.mu.Unlock()
	if had {
		b.wordsLeave(id, t)
		b.record(ctx, organUnpaired, targetData(id, t))
		b.Log.Info("organ: unpaired", "organ", "mouth", "target", id)
	}
	return had
}

// listeners is how many targets the mouth has now.
func (b *Body) listeners() int {
	o := b.organs.mouth
	if o == nil {
		return 0
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.open {
		return 0
	}
	return len(o.targets)
}

// heardInSound is whether any target takes the mouth's sound.
func (o *organ) heardInSound() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, t := range o.targets {
		if t.addr != nil {
			return true
		}
	}
	return false
}

// targetIDs is the mouth's targets, sorted, for the log.
func (o *organ) targetIDs() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	ids := make([]string, 0, len(o.targets))
	for id := range o.targets {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// record puts an organ's event on the body's stream.
func (b *Body) record(ctx context.Context, typ string, data map[string]any) {
	if err := b.publish(context.WithoutCancel(ctx), events.Event{Type: typ, Subject: b.Cfg.ID.String(), Data: data}); err != nil {
		b.Counts.Errors.Add(1)
		b.Log.Warn("organ: not recorded on the stream", "type", typ, "err", err.Error())
	}
}

// ReadyIn is an organ's ready bus (§2.7): a SenML pack, already worded,
// passed to its sense's ready input (hearing_in, sight_in) as it came. It
// answers the sense's status and body; 409 closed, 503 no sense attached, or
// one that no longer has the session, which is then opened again. The
// organ's taps get the pack too, whatever the sense answers.
func (b *Body) ReadyIn(ctx context.Context, kind, contentType string, body []byte) (int, []byte, error) {
	o := b.Organ(kind)
	var s *sense
	switch kind {
	case "ear":
		s = b.hearing
	case "eye":
		s = b.sight
	}
	if o == nil || s == nil {
		return http.StatusNotFound, []byte("not_found: this body has no " + kind + "\n"), nil
	}
	o.n.In.Add(1)
	o.mu.Lock()
	open, taps := o.open, o.tapsNow()
	o.mu.Unlock()
	if !open {
		o.n.Closed.Add(1)
		return http.StatusConflict, []byte("closed: the " + kind + " is closed\n"), nil
	}
	for _, t := range taps {
		t.pack(tapPack{contentType: contentType, raw: body})
	}
	noSense := func() (int, []byte, error) {
		o.n.NoSense.Add(1)
		return http.StatusServiceUnavailable, []byte("no_sense: no " + s.channel + " session with a ready input is attached\n"), nil
	}
	at, gone := s.now()
	url := at[s.ready]
	if url == "" {
		return noSense()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := b.HTTP.Do(req)
	if err != nil {
		o.n.Errors.Add(1)
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		o.n.Errors.Add(1)
		return 0, nil, err
	}
	if sessionGone(resp.StatusCode, raw) {
		wake(gone)
		return noSense()
	}
	if resp.StatusCode < 300 {
		o.n.Out.Add(1)
	}
	return resp.StatusCode, raw, nil
}
