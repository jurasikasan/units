package body

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sync/atomic"
	"time"
)

// Taps (CONTRACT §2.7): a device attached to the ear or the eye gets a copy
// of what the organ takes, byte for byte. It only listens: each tap has its
// own queue, sockets and senders, so whatever becomes of it the sense behind
// the organ neither waits nor loses anything.

const (
	organTapped   = "body.organ-tapped"
	organUntapped = "body.organ-untapped"
)

const (
	// tapPackets is how many packets a tap may be behind: a picture of a
	// stream comes as hundreds at once.
	tapPackets = 1024
	// tapPacks is the same for packs of its ready bus, each up to 16 MB.
	tapPacks = 8
	// tapPost is how long a tap may take over one pack.
	tapPost = 5 * time.Second
)

type tapPacket struct {
	port int // the organ's: 0 RTP, 1 the eye's RTCP
	raw  []byte
}

type tapPack struct {
	contentType string
	raw         []byte
}

type tap struct {
	to, in  string
	conns   []*net.UDPConn // one per port of the organ; none without to
	client  *http.Client
	packets chan tapPacket
	packs   chan tapPack
	ctx     context.Context
	stop    context.CancelFunc

	sent, dropped, errors atomic.Int64
}

// TapView is a tap as its organ tells it.
type TapView struct {
	To     string           `json:"to,omitempty"`
	In     string           `json:"in,omitempty"`
	Counts map[string]int64 `json:"counts"`
}

func (t *tap) view() TapView {
	return TapView{To: t.to, In: t.in, Counts: map[string]int64{
		"sent": t.sent.Load(), "dropped": t.dropped.Load(), "errors": t.errors.Load()}}
}

// newTap makes a tap of an organ of so many ports, and starts it. Its sockets
// are connected, so an address where nobody listens shows in its errors.
func newTap(to, in string, ports int, client *http.Client) (*tap, error) {
	if to == "" && in == "" {
		return nil, errors.New("bad_argument: a tap needs to (host:port), in (a URL), or both")
	}
	if in != "" {
		u, err := url.Parse(in)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("bad_argument: in %q is not an http(s) URL", in)
		}
	}
	t := &tap{to: to, in: in, client: client, packets: make(chan tapPacket, tapPackets), packs: make(chan tapPack, tapPacks)}
	if to != "" {
		host, port, err := net.SplitHostPort(to)
		if err != nil || host == "" || port == "" {
			return nil, fmt.Errorf("bad_argument: to %q is not host:port", to)
		}
		addr, err := net.ResolveUDPAddr("udp", to)
		if err != nil {
			return nil, fmt.Errorf("bad_argument: to %q: %v", to, err)
		}
		if addr.Port == 0 || addr.Port+ports-1 > 65535 {
			return nil, fmt.Errorf("bad_argument: to %q: no such port, or none above it for RTCP", to)
		}
		for i := range ports {
			at := *addr
			at.Port += i
			c, err := net.DialUDP("udp", nil, &at)
			if err != nil {
				t.closeConns()
				return nil, fmt.Errorf("bad_argument: to %q: %v", to, err)
			}
			t.conns = append(t.conns, c)
		}
	}
	t.ctx, t.stop = context.WithCancel(context.Background())
	if to != "" {
		go t.sendPackets()
	}
	if in != "" {
		go t.sendPacks()
	}
	return t, nil
}

func (t *tap) closeConns() {
	for _, c := range t.conns {
		_ = c.Close()
	}
}

// close ends it: what it had queued is not sent.
func (t *tap) close() {
	t.stop()
	t.closeConns()
}

// packet and pack hand it a copy to send; full, it is dropped. They never wait.
func (t *tap) packet(p tapPacket) {
	if t.to == "" {
		return
	}
	select {
	case t.packets <- p:
	default:
		t.dropped.Add(1)
	}
}

func (t *tap) pack(p tapPack) {
	if t.in == "" {
		return
	}
	select {
	case t.packs <- p:
	default:
		t.dropped.Add(1)
	}
}

func (t *tap) sendPackets() {
	for {
		select {
		case <-t.ctx.Done():
			return
		case p := <-t.packets:
			_, err := t.conns[p.port].Write(p.raw)
			t.count(err)
		}
	}
}

func (t *tap) sendPacks() {
	for {
		select {
		case <-t.ctx.Done():
			return
		case p := <-t.packs:
			t.count(t.post(p))
		}
	}
}

func (t *tap) count(err error) {
	if err != nil {
		t.errors.Add(1)
		return
	}
	t.sent.Add(1)
}

func (t *tap) post(p tapPack) error {
	ctx, cancel := context.WithTimeout(t.ctx, tapPost)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.in, bytes.NewReader(p.raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", p.contentType)
	resp, err := t.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("the tap answered %d", resp.StatusCode)
	}
	return nil
}

// tapsNow is who listens to the organ now. o.mu is held.
func (o *organ) tapsNow() []*tap {
	if len(o.taps) == 0 {
		return nil
	}
	ts := make([]*tap, 0, len(o.taps))
	for _, t := range o.taps {
		ts = append(ts, t)
	}
	return ts
}

// closeTaps lets every tap go with the organ; none is attached to it after.
func (o *organ) closeTaps() {
	o.mu.Lock()
	ts := o.tapsNow()
	o.taps, o.gone = nil, true
	o.mu.Unlock()
	for _, t := range ts {
		t.close()
	}
}

// perceivingOrgan is its ear or its eye, or a not_found.
func (b *Body) perceivingOrgan(kind string) (*organ, error) {
	if o := b.Organ(kind); o != nil && kind != "mouth" {
		return o, nil
	}
	return nil, fmt.Errorf("not_found: this body has no %s", kind)
}

// Tap attaches a listener to the ear or the eye: to takes the organ's RTP
// (the eye's RTCP on the port above), in its ready bus's packs; either may be
// empty. The tap of that id is replaced. created: there was none.
func (b *Body) Tap(ctx context.Context, kind, id, to, in string) (created bool, err error) {
	o, err := b.perceivingOrgan(kind)
	if err != nil {
		return false, err
	}
	if err := CheckName(id); err != nil {
		return false, fmt.Errorf("bad_argument: tap id: %v", err)
	}
	o.mu.Lock()
	old := o.taps[id]
	o.mu.Unlock()
	if old != nil && old.to == to && old.in == in {
		return false, nil
	}
	t, err := newTap(to, in, len(o.conns), b.HTTP)
	if err != nil {
		return false, err
	}
	// Its own address would send it to itself for ever.
	if (in != "" && in == b.readyURL(kind)) ||
		(len(t.conns) > 0 && slices.Contains(o.addresses(), t.conns[0].RemoteAddr().String())) {
		t.close()
		return false, fmt.Errorf("bad_argument: the tap is the %s itself", kind)
	}
	o.mu.Lock()
	if o.gone {
		o.mu.Unlock()
		t.close()
		return false, errors.New("not_found: this body was let go")
	}
	old = o.taps[id]
	o.taps[id] = t
	o.mu.Unlock()
	if old != nil {
		old.close()
	}
	b.record(ctx, organTapped, tapData(kind, id, t))
	b.Log.Info("organ: tapped", "organ", kind, "tap", id, "to", to, "in", in)
	return old == nil, nil
}

// Untap takes a tap from the ear or the eye. false: there was none of that id.
func (b *Body) Untap(ctx context.Context, kind, id string) bool {
	o, err := b.perceivingOrgan(kind)
	if err != nil {
		return false
	}
	o.mu.Lock()
	t := o.taps[id]
	delete(o.taps, id)
	o.mu.Unlock()
	if t == nil {
		return false
	}
	t.close()
	b.record(ctx, organUntapped, tapData(kind, id, t))
	b.Log.Info("organ: untapped", "organ", kind, "tap", id)
	return true
}

func tapData(kind, id string, t *tap) map[string]any {
	d := map[string]any{"organ": kind, "tap": id}
	if t.to != "" {
		d["to"] = t.to
	}
	if t.in != "" {
		d["in"] = t.in
	}
	return d
}

// addresses are the ip:port its first port is reached by, as given out.
func (o *organ) addresses() []string {
	host, port, err := net.SplitHostPort(o.addr)
	if err != nil {
		return nil
	}
	ips, _ := net.LookupHost(host)
	for i, ip := range ips {
		ips[i] = net.JoinHostPort(ip, port)
	}
	return ips
}
