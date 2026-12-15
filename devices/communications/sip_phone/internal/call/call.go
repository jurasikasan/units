// Package call places outbound calls and reports what happens to them
// (phone/CONTRACT.md §2.1, §2.4, §3). It executes and reports; it decides
// nothing about what is said or whether to call again.
package call

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	pionrtp "github.com/pion/rtp"

	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/audioin"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/events"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/rtp"
	"github.com/jurasikasan/units/devices/communications/sip_phone/internal/sdp"
)

// Error codes of CONTRACT.md §2.5 that dial, hangup and answer can return.
const (
	CodeNotAnswered  = "not_answered"
	CodeBadTarget    = "bad_target"
	CodeBadDigits    = "bad_digits"
	CodeBadDuration  = "bad_duration"
	CodeBusy         = "busy"
	CodeUnknownRoute = "unknown_route"
)

// Press limits (CONTRACT §2.7).
const (
	PressDefault   = 100 * time.Millisecond // how long a digit is held unless the press says
	PressMin       = 40 * time.Millisecond
	PressMax       = 1000 * time.Millisecond
	PressGap       = 100 * time.Millisecond // between digits, and after the last of a press
	PressMaxDigits = 32
	pressQueue     = 8 // presses waiting on one call
)

const (
	CodeCapacity       = "capacity"
	CodeInvalidNumber  = "invalid_number"
	CodeFromNotAllowed = "from_not_allowed"
	CodeUnknownCall    = "unknown_call"
	CodeNotRinging     = "not_ringing"
)

// Error is a refusal a tool returns to its caller; Code is from §2.5.
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Code + ": " + e.Msg }

// End reasons, the closed list of CONTRACT.md §3.
const (
	RemoteHangup = "remote-hangup"
	LocalHangup  = "local-hangup"
	Cancelled    = "cancelled"
	Busy         = "busy"
	NoAnswer     = "no-answer"
	Declined     = "declined"
	Abandoned    = "abandoned"
	Unattended   = "unattended"
	Failed       = "failed"
)

type Config struct {
	// Trunk is host:port every call is sent to.
	Trunk string
	// AdvertiseHost is the IP the far end reaches us on: Contact, SDP c=.
	AdvertiseHost string
	SIPPort       int
	RTPPortMin    int
	RTPPortMax    int
	MaxCalls      int
	RingDefault   time.Duration
	RingMax       time.Duration
	// Username and Password answer a 401/407 digest challenge.
	Username string
	Password string
	// DefaultFrom is the caller ID when dial gives none; empty leaves it to the trunk.
	DefaultFrom string
	// FromAllow, when not empty, is the only caller IDs dial accepts.
	FromAllow []string
	// StripPlus and Prefix turn E.164 into what the trunk dials.
	StripPlus bool
	Prefix    string
	// Routes are named prefixes (SIP_ROUTES, CONTRACT §4): a dial naming one
	// has its digits put in front of the number instead of Prefix.
	Routes map[string]string
	// AudioInHost is the host part of the audio_in address the answered
	// event reports; AudioInPortMin/Max bound the per-call audio_in port.
	AudioInHost    string
	AudioInPortMin int
	AudioInPortMax int
	// InboundAnswerTimeout is how long a ringing inbound call may wait to be
	// answered before phone declines it with 480 (INBOUND_ANSWER_TIMEOUT,
	// CONTRACT §6.1); zero means the 30s contract default.
	InboundAnswerTimeout time.Duration
	// RTPIdleTimeout ends an answered inbound call that carries no inbound
	// RTP for this long (RTP_IDLE_TIMEOUT, CONTRACT §6.1); zero means the
	// 60s contract default.
	RTPIdleTimeout time.Duration
	// InboundAllow, when not empty, is the only source addresses an inbound
	// INVITE is accepted from, IPs and CIDRs; anything else gets 403
	// (SIP_INBOUND_ALLOW).
	InboundAllow []netip.Prefix
}

type DialRequest struct {
	To    string
	Route string // a name in Config.Routes; empty: Prefix
	// Host, Port and Transport name the call's destination itself (§4.3):
	// the INVITE goes to Host:Port (DefaultSIPPort when 0) over udp, To as
	// given, none of the trunk's prefix or credentials. Empty Host: Route,
	// else SIP_TRUNK.
	Host      string
	Port      int
	Transport string
	// Label is a name the driver gives the call (a leg: tested, alt), on
	// every event of the call; empty: none.
	Label       string
	From        string
	RingTimeout time.Duration
	Traceparent string
}

var e164 = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

var (
	errHangup   = errors.New("hung up by the caller of phone")
	errNoAnswer = errors.New("ring timeout")
)

// Call is one call from dial (or an inbound INVITE) to ended.
type Call struct {
	ID          string
	traceparent string
	route       string      // the route dialled, "" for none and for inbound calls
	label       string      // the driver's name for the call, "" for none
	direct      bool        // dialled to dial's own host (§4.3): no trunk credentials
	scrub       [][2]string // what stays off every log line, and what stands for it
	media       *rtp.Session
	listener    *rtp.Out                // §2.3 egress; set once in Dial, moved by Listen
	hangup      context.CancelCauseFunc // cancels the ringing phase (outbound)
	hangupCh    chan struct{}           // closed by Hangup once answered or not
	hangupOnce  sync.Once
	answeredAt  time.Time
	mu          sync.Mutex
	answered    bool
	// early is media up before the answer: a 180/183 with SDP (§2.3). listen
	// is allowed from then on, and the far end's audio flows to it across the
	// 200 OK on the same stream.
	early    bool
	readOnce sync.Once // the far end's audio is read once: outbound from the INVITE, inbound from the answer
	// farReason is the far end's Reason header (RFC 3326) on whatever ended
	// the call: its BYE, CANCEL or final response. First one wins.
	farReason atomic.Pointer[FarReason]
	sipCallID string // the dialog's Call-ID, for a BYE to find its call
	// agreed is the G.711 last agreed with the far end (§3, codec): set when
	// early media comes up and at the answer, read by ended; "" while none
	// was. Under mu.
	agreed string
	// first is the first SIP response of any kind to an outbound call's
	// INVITE (§3.5, first_response): set once, read by ended; nil while none
	// came. Under mu.
	first *firstResponse

	// Inbound (taken) calls. The dialog context is the source of truth:
	// CANCEL cancels it with sip.ErrTransactionCanceled (sipgo has sent 487),
	// the caller's BYE ends it with no cause.
	inbound    bool
	dlg        *sipgo.DialogServerSession
	codec      rtp.PayloadType // chosen at the offer; the 200 OK answers with it
	answerCh   chan struct{}   // closed by Answer, once
	answerOnce sync.Once

	// presses waiting to go down the line, played one after another by the
	// call's press worker (§2.7); made when the call is answered.
	presses chan press
}

type press struct {
	digits string
	dur    time.Duration
}

// Answered reports whether the callee picked up and the call is still up.
func (c *Call) Answered() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.answered
}

// Media is the call's RTP session; its codec and remote are set once answered.
func (c *Call) Media() *rtp.Session { return c.media }

// Traceparent is the trace the call was dialled under, for events about it.
func (c *Call) Traceparent() string { return c.traceparent }

type Manager struct {
	cfg     Config
	dc      *sipgo.DialogClientCache
	dsc     *sipgo.DialogServerCache
	contact sip.ContactHeader
	pub     events.Publisher

	mu         sync.Mutex
	calls      map[string]*Call
	seenIDs    sync.Map // every call_id we ever gave out: answer of an ended call is not_ringing, not unknown_call
	inboundDlg sync.Map // *sipgo.DialogServerSession -> *Call, for re-INVITEs in the dialog
	bySIPCall  sync.Map // SIP Call-ID -> *Call, for the Reason of a BYE
	wg         sync.WaitGroup

	// OnAnswered runs once media is up, before answered is published: what
	// reacts to answered may speak at once. OnEnding runs before ended is
	// published, so whatever it reports about the call comes first.
	OnAnswered func(*Call)
	OnEnding   func(*Call)
}

func NewManager(cfg Config, client *sipgo.Client, pub events.Publisher) *Manager {
	contact := sip.ContactHeader{Address: sip.Uri{Scheme: "sip", User: "phone", Host: cfg.AdvertiseHost, Port: cfg.SIPPort}}
	return &Manager{
		cfg:     cfg,
		dc:      sipgo.NewDialogClientCache(client, contact),
		dsc:     sipgo.NewDialogServerCache(client, contact),
		contact: contact,
		pub:     pub,
		calls:   map[string]*Call{},
	}
}

// inboundAnswerTimeout applies the contract default (30s) when unset.
func (m *Manager) inboundAnswerTimeout() time.Duration {
	if t := m.cfg.InboundAnswerTimeout; t > 0 {
		return t
	}
	return 30 * time.Second
}

// rtpIdleTimeout applies the contract default (60s) when unset.
func (m *Manager) rtpIdleTimeout() time.Duration {
	if t := m.cfg.RTPIdleTimeout; t > 0 {
		return t
	}
	return 60 * time.Second
}

// OnBye is the SIP server's BYE handler: the callee hung up.
// OnBye answers a BYE in a dialog phone has in either direction: an inbound
// call the caller is hanging up (dsc) or an outbound one (dc). A dialog
// phone never had gets 481.
func (m *Manager) OnBye(req *sip.Request, tx sip.ServerTransaction) {
	// The Reason goes on the call before the dialog ends: ending it is what
	// lets the call's goroutine publish ended.
	if cid := req.CallID(); cid != nil {
		if cv, ok := m.bySIPCall.Load(cid.Value()); ok {
			cv.(*Call).noteFarReason(req)
		}
	}
	if err := m.dsc.ReadBye(req, tx); err != nil {
		if err := m.dc.ReadBye(req, tx); err != nil {
			_ = tx.Respond(sip.NewResponseFromRequest(req, sip.StatusCallTransactionDoesNotExists, "Call/Transaction Does Not Exist", nil))
		}
	}
}

// sourceIP is the network source of a request, no port: what
// SIP_INBOUND_ALLOW lists.
func sourceIP(req *sip.Request) string {
	src := req.Source()
	host, _, err := net.SplitHostPort(src)
	if err != nil {
		return src
	}
	return host
}

// inboundAllowed says whether src, a request's source IP, is in
// SIP_INBOUND_ALLOW. A source that is no IP is not.
func inboundAllowed(allow []netip.Prefix, src string) bool {
	a, err := netip.ParseAddr(src)
	return err == nil && inPrefixes(allow, a)
}

// viaSourceIP is where a request came from: the Via received= an SBC stamped,
// else the Via host. nil when neither is an IP.
func viaSourceIP(req *sip.Request) net.IP {
	via := req.Via()
	if via == nil {
		return nil
	}
	if received, ok := via.Params.Get("received"); ok {
		if ip := net.ParseIP(received); ip != nil {
			return ip
		}
	}
	return net.ParseIP(via.Host)
}

// OnInvite takes an inbound INVITE (CONTRACT §6.1) or answers a re-INVITE in
// a dialog phone already has. A new call gets 100, then 180, and the
// phone.call.incoming event; the 200 OK (with the answer SDP) goes only when
// answer is called, or 480 after INBOUND_ANSWER_TIMEOUT.
func (m *Manager) OnInvite(req *sip.Request, tx sip.ServerTransaction) {
	if m.handleReInvite(req, tx) {
		return
	}
	if allow := m.cfg.InboundAllow; len(allow) > 0 && !inboundAllowed(allow, sourceIP(req)) {
		_ = tx.Respond(sip.NewResponseFromRequest(req, sip.StatusForbidden, "Forbidden", nil))
		return
	}
	m.mu.Lock()
	full := m.cfg.MaxCalls > 0 && len(m.calls) >= m.cfg.MaxCalls
	m.mu.Unlock()
	if full {
		_ = tx.Respond(sip.NewResponseFromRequest(req, sip.StatusServiceUnavailable, "Service Unavailable", nil))
		return
	}
	offer, err := sdp.ParseOffer(string(req.Body()))
	if err != nil {
		log.Printf("[call] inbound INVITE: %v", err)
		_ = tx.Respond(sip.NewResponseFromRequest(req, sip.StatusBadRequest, "Bad Request", nil))
		return
	}
	codec, ok := sdp.ChooseCodec(offer.Formats)
	if !ok {
		// §6.1: an offer with neither PCMU nor PCMA gets 488, no events.
		_ = tx.Respond(sip.NewResponseFromRequest(req, sip.StatusNotAcceptableHere, "Not Acceptable Here", nil))
		return
	}
	if ip := offer.Addr.IP; ip == nil || ip.IsUnspecified() {
		// c= is 0.0.0.0 (a phone behind carrier NAT) or a hostname, which
		// RFC 4566 §6 allows: media goes to the caller's own address instead,
		// so our first packets reach the carrier's media gateway and latch it.
		if via := viaSourceIP(req); via != nil {
			offer.Addr = &net.UDPAddr{IP: via, Port: offer.Addr.Port}
		}
	}
	c := &Call{
		ID:       newCallID("call-in-"),
		inbound:  true,
		codec:    codec,
		hangupCh: make(chan struct{}),
		answerCh: make(chan struct{}),
	}
	if cid := req.CallID(); cid != nil {
		c.sipCallID = cid.Value()
	}
	// Registered before ReadInvite's own: sipgo runs CANCEL callbacks in the
	// order given, and the dialog's ends the call, so its Reason must already
	// be on it.
	tx.OnCancel(func(r *sip.Request) { c.noteFarReason(r) })
	dlg, err := m.dsc.ReadInvite(req, tx)
	if err != nil {
		log.Printf("[call] inbound INVITE: %v", err)
		_ = tx.Respond(sip.NewResponseFromRequest(req, sip.StatusRequestTimeout, "Request Timeout", nil))
		return
	}
	c.dlg = dlg
	media, err := rtp.NewSession(offer.Addr, m.cfg.RTPPortMin, m.cfg.RTPPortMax, codec)
	if err != nil {
		_ = dlg.Close()
		_ = tx.Respond(sip.NewResponseFromRequest(req, sip.StatusServiceUnavailable, "Service Unavailable", nil))
		return
	}
	media.SetDTMF(offer.DTMF)
	c.media = media
	c.listener = media.NewOut()

	m.mu.Lock()
	for m.calls[c.ID] != nil {
		c.ID = newCallID("call-in-")
	}
	m.calls[c.ID] = c
	m.mu.Unlock()
	m.seenIDs.Store(c.ID, struct{}{})
	m.inboundDlg.Store(dlg, c)
	if c.sipCallID != "" {
		m.bySIPCall.Store(c.sipCallID, c)
	}
	m.wg.Add(1)

	// Provisionals are fire-and-forget; the final 200 SDP comes from
	// runInbound, after answer.
	_ = dlg.Respond(sip.StatusTrying, "Trying", nil)
	_ = dlg.Respond(sip.StatusRinging, "Ringing", nil)

	fromUser := ""
	if fh := req.From(); fh != nil {
		fromUser = fh.Address.User
	}
	m.publish(c, events.CallIncoming, map[string]any{
		"from":       fromUser,
		"to":         req.Recipient.User,
		"offered_at": time.Now().UTC().Format(time.RFC3339Nano),
	})
	// Not in a goroutine: sipgo terminates the INVITE transaction as soon as
	// this handler returns without a final response on it.
	m.runInbound(c, dlg, offer.Addr)
}

// OnAck lets sipgo complete the dialog bookkeeping for the INVITE's ACK.
func (m *Manager) OnAck(req *sip.Request, tx sip.ServerTransaction) {
	if err := m.dsc.ReadAck(req, tx); err != nil {
		// ACK for a dialog we no longer track: nothing left to do with it.
		log.Printf("[call] ACK: %v", err)
	}
}

// OnOptions answers OPTIONS with the methods phone supports.
func (m *Manager) OnOptions(req *sip.Request, tx sip.ServerTransaction) {
	res := sip.NewResponseFromRequest(req, sip.StatusOK, "OK", nil)
	res.AppendHeader(sip.NewHeader("Allow", "INVITE, ACK, BYE, CANCEL, OPTIONS, UPDATE"))
	res.AppendHeader(&m.contact)
	_ = tx.Respond(res)
}

// OnUpdate answers UPDATE with 200, as the contract requires.
func (m *Manager) OnUpdate(req *sip.Request, tx sip.ServerTransaction) {
	res := sip.NewResponseFromRequest(req, sip.StatusOK, "OK", nil)
	res.AppendHeader(&m.contact)
	_ = tx.Respond(res)
}

// handleReInvite answers a re-INVITE in an already-open inbound dialog
// (CONTRACT §6.1): 200 with the same one-codec answer SDP, and the RTP leg
// pointed at the offer's new c=/port. It reports whether the request
// belonged to a known dialog.
func (m *Manager) handleReInvite(req *sip.Request, tx sip.ServerTransaction) bool {
	dlg, err := m.dsc.MatchDialogRequest(req)
	if err != nil {
		return false
	}
	cv, ok := m.inboundDlg.Load(dlg)
	if !ok {
		return false
	}
	c := cv.(*Call)
	if !c.Answered() {
		// A re-INVITE while still ringing: nothing to change, decline it.
		_ = tx.Respond(sip.NewResponseFromRequest(req, sip.StatusTemporarilyUnavailable, "Temporarily Unavailable", nil))
		return true
	}
	if offer, err := sdp.ParseOffer(string(req.Body())); err == nil && offer.Addr != nil {
		c.media.SetRemote(offer.Addr)
	}
	res := sip.NewResponseFromRequest(req, sip.StatusOK, "OK", sdp.BuildAnswer(m.cfg.AdvertiseHost, c.media.LocalPort(), c.codec, c.media.DTMF()))
	res.AppendHeader(sip.NewHeader("Content-Type", "application/sdp"))
	res.AppendHeader(&m.contact)
	_ = tx.Respond(res)
	return true
}

// Get returns a call that has not ended, or nil.
func (m *Manager) Get(id string) *Call {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls[id]
}

// Wait blocks until every call has ended; for shutdown and tests.
func (m *Manager) Wait() { m.wg.Wait() }

// Dial starts a call and returns before anyone answers.
func (m *Manager) Dial(req DialRequest) (string, error) {
	dir, isDirect, err := directOf(req)
	if err != nil {
		return "", err
	}
	if !isDirect && !e164.MatchString(req.To) {
		return "", &Error{CodeInvalidNumber, fmt.Sprintf("to %q is not E.164", req.To)}
	}
	if req.Label != "" && !routeName.MatchString(req.Label) {
		return "", &Error{CodeBadLabel, fmt.Sprintf("label %q: 1 to 32 of A-Z a-z 0-9 _ -", req.Label)}
	}
	from := req.From
	if from == "" {
		from = m.cfg.DefaultFrom
	}
	if len(m.cfg.FromAllow) > 0 && !slices.Contains(m.cfg.FromAllow, from) {
		return "", &Error{CodeFromNotAllowed, fmt.Sprintf("from %q is not on the allowlist", from)}
	}
	prefix := m.cfg.Prefix
	if req.Route != "" {
		digits, ok := m.cfg.Routes[req.Route]
		if !ok {
			return "", &Error{CodeUnknownRoute, fmt.Sprintf("no route %q", req.Route)}
		}
		prefix = digits
	}
	ring := req.RingTimeout
	if ring <= 0 {
		ring = m.cfg.RingDefault
	}
	if m.cfg.RingMax > 0 && ring > m.cfg.RingMax {
		ring = m.cfg.RingMax
	}

	m.mu.Lock()
	if m.cfg.MaxCalls > 0 && len(m.calls) >= m.cfg.MaxCalls {
		m.mu.Unlock()
		return "", &Error{CodeCapacity, fmt.Sprintf("%d calls already up", len(m.calls))}
	}
	c := &Call{ID: newCallID("call-"), traceparent: req.Traceparent, route: req.Route, label: req.Label, direct: isDirect, hangupCh: make(chan struct{})}
	switch {
	case isDirect:
		// Longest first: host:port before the host alone.
		c.scrub = [][2]string{{dir.dest, "[host]"}, {dir.host, "[host]"}, {req.To, "[to]"}}
	case req.Route != "":
		c.scrub = [][2]string{{prefix, "[" + req.Route + "]"}}
	}
	for m.calls[c.ID] != nil {
		c.ID = newCallID("call-")
	}
	m.calls[c.ID] = c
	m.mu.Unlock()
	m.seenIDs.Store(c.ID, struct{}{})

	media, err := rtp.NewSession(nil, m.cfg.RTPPortMin, m.cfg.RTPPortMax, rtp.PayloadTypePCMA)
	if err != nil {
		m.forget(c.ID)
		return "", &Error{CodeCapacity, "no free RTP port: " + err.Error()}
	}
	c.media = media
	c.listener = media.NewOut()

	ringCtx, hangup := context.WithCancelCause(context.Background())
	c.hangup = hangup
	m.wg.Add(1)
	to := m.uri(req.To, prefix, m.cfg.Trunk)
	if isDirect {
		_ = sip.ParseUri("sip:"+req.To+"@"+dir.dest, &to)
	}
	go m.run(c, ringCtx, ring, to, from)
	return c.ID, nil
}

// Listen moves the call's far-end audio to to (host:port, UDP) — §2.3: the
// G.711 the call carries as it arrives, no transcoding. One destination per
// call: a second Listen with a different to moves the stream there. to:""
// stops it. Refusals: unknown_call, not_answered (before answered and with
// no early media yet), bad_target (to is not a resolvable host:port).
func (m *Manager) Listen(id, to string) error {
	c := m.Get(id)
	if c == nil {
		return &Error{CodeUnknownCall, fmt.Sprintf("no call %s", id)}
	}
	if !c.hasMedia() {
		return &Error{CodeNotAnswered, fmt.Sprintf("call %s has not answered yet and has no early media", id)}
	}
	if to == "" {
		c.listener.SetDest(nil)
		return nil
	}
	dst, err := resolveTarget(to)
	if err != nil {
		return &Error{CodeBadTarget, fmt.Sprintf("to %q: %v", to, err)}
	}
	c.listener.SetDest(dst)
	return nil
}

// Press queues digits to go down an answered call (§2.7), each held for dur
// (0: PressDefault), PressGap apart; presses on one call go in the order
// given. It returns at once; each digit is reported as pressed once it is
// over. Refusals: unknown_call, not_answered, bad_digits (empty, over
// PressMaxDigits, or a key outside 0-9 * # A-D), bad_duration (outside
// PressMin..PressMax), busy (pressQueue presses already waiting).
func (m *Manager) Press(id, digits string, dur time.Duration) error {
	c := m.Get(id)
	if c == nil {
		return &Error{CodeUnknownCall, fmt.Sprintf("no call %s", id)}
	}
	digits = strings.ToUpper(digits)
	if digits == "" || len(digits) > PressMaxDigits || strings.Trim(digits, rtp.Digits) != "" {
		return &Error{CodeBadDigits, fmt.Sprintf("digits %q: 1 to %d of 0-9 * # A-D", digits, PressMaxDigits)}
	}
	if dur == 0 {
		dur = PressDefault
	}
	if dur < PressMin || dur > PressMax {
		return &Error{CodeBadDuration, fmt.Sprintf("duration %v: from %v to %v", dur, PressMin, PressMax)}
	}
	c.mu.Lock()
	answered, presses := c.answered, c.presses
	c.mu.Unlock()
	if !answered || presses == nil {
		return &Error{CodeNotAnswered, fmt.Sprintf("call %s has not answered", id)}
	}
	select {
	case presses <- press{digits: digits, dur: dur}:
		return nil
	default:
		return &Error{CodeBusy, fmt.Sprintf("call %s has %d presses waiting", id, pressQueue)}
	}
}

// pressWorker plays a call's presses one after another until the call ends;
// what is still queued then is dropped, a digit cut short is not reported.
func (m *Manager) pressWorker(ctx context.Context, c *Call, presses <-chan press) {
	for {
		var p press
		select {
		case <-ctx.Done():
			return
		case p = <-presses:
		}
		for i := 0; i < len(p.digits); i++ {
			done, err := c.media.PressDigit(ctx, p.digits[i], p.dur)
			if err != nil {
				if ctx.Err() == nil {
					c.logf("press %q: %v", p.digits[i], err)
				}
				return
			}
			m.publish(c, events.CallPressed, map[string]any{
				"digit":       string(done.Digit),
				"method":      done.Method,
				"pressed_at":  done.At.UTC().Format(time.RFC3339Nano),
				"duration_ms": done.Duration.Milliseconds(),
			})
			select {
			case <-ctx.Done():
				return
			case <-time.After(PressGap):
			}
		}
	}
}

// resolveTarget is a listen target: host:port, resolved, with a usable port.
func resolveTarget(to string) (*net.UDPAddr, error) {
	host, portStr, err := net.SplitHostPort(to)
	if err != nil {
		return nil, errors.New("want host:port")
	}
	if host == "" {
		return nil, errors.New("missing host")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("bad port %q", portStr)
	}
	ips, err := net.LookupHost(host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("does not resolve")
	}
	return &net.UDPAddr{IP: net.ParseIP(ips[0]), Port: port}, nil
}

// Hangup ends a call: CANCEL while it rings, BYE once answered. A call that
// has already ended, or never existed, is not an error.
func (m *Manager) Hangup(id string) {
	c := m.Get(id)
	if c == nil {
		return
	}
	c.hangupOnce.Do(func() {
		if c.hangup != nil { // inbound calls ring on a dialog, not a context
			c.hangup(errHangup)
		}
		close(c.hangupCh)
	})
}

// Answer takes a ringing inbound call (CONTRACT §2.6, §6.1): phone replies 200
// OK with its own one-codec SDP. unknown_call if phone never gave that id;
// not_ringing if the call is outbound, already answered, or already ended.
func (m *Manager) Answer(id string) error {
	c := m.Get(id)
	if c == nil {
		if _, seen := m.seenIDs.Load(id); seen {
			return &Error{CodeNotRinging, fmt.Sprintf("call %s is not ringing", id)}
		}
		return &Error{CodeUnknownCall, fmt.Sprintf("no call %s", id)}
	}
	if !c.inbound || c.Answered() {
		return &Error{CodeNotRinging, fmt.Sprintf("call %s is not ringing", id)}
	}
	c.answerOnce.Do(func() { close(c.answerCh) })
	return nil
}

func (m *Manager) uri(e164, prefix, dest string) sip.Uri {
	user := e164
	if m.cfg.StripPlus {
		user = strings.TrimPrefix(user, "+")
	}
	user = prefix + user
	var u sip.Uri
	_ = sip.ParseUri("sip:"+user+"@"+dest, &u)
	return u
}

func (m *Manager) run(c *Call, ringCtx context.Context, ring time.Duration, to sip.Uri, from string) {
	defer m.wg.Done()
	defer c.media.Close() //nolint:errcheck

	ctx, cancel := context.WithTimeoutCause(ringCtx, ring, errNoAnswer)
	defer cancel()

	// sipgo sends the body as given; a trunk refuses it unlabelled with 415.
	headers := []sip.Header{sip.NewHeader("Content-Type", "application/sdp")}
	if from != "" {
		fromHdr := &sip.FromHeader{Address: sip.Uri{Scheme: "sip", User: from, Host: m.cfg.AdvertiseHost}, Params: sip.NewParams()}
		fromHdr.Params.Add("tag", sip.GenerateTagN(16))
		headers = append(headers, fromHdr)
	}
	offer := sdp.BuildOffer(m.cfg.AdvertiseHost, c.media.LocalPort())

	sess, err := m.dc.Invite(ctx, to, offer, headers...)
	if err != nil {
		m.end(c, Failed, 0, fmt.Errorf("invite: %w", err))
		return
	}
	defer sess.Close() //nolint:errcheck
	if cid := sess.InviteRequest.CallID(); cid != nil {
		c.sipCallID = cid.Value()
		m.bySIPCall.Store(c.sipCallID, c)
	}

	// The far end's audio is read from the INVITE on until the call ends: one
	// stream across the answer (§2.3), and every packet the far end sends is
	// counted for far_media (§3), whether or not early media was agreed.
	mediaCtx, stopMedia := context.WithCancel(context.Background())
	defer stopMedia()
	m.startReading(mediaCtx, c)
	rang := false
	opts := sipgo.AnswerOptions{
		OnResponse: func(r *sip.Response) error {
			c.noteResponse(r)
			m.provisional(mediaCtx, c, r, &rang)
			return nil
		},
	}
	// The trunk's credentials are the trunk's: a host dial named gets none,
	// and its 401/407 ends the call failed with that code.
	if !c.direct {
		opts.Username, opts.Password = m.cfg.Username, m.cfg.Password
	}
	for {
		err = sess.WaitAnswer(ctx, opts)
		if !tooManyResponses(ctx, err, sess) {
			break
		}
	}
	// A response sipgo read while cancelling (the ring timeout or a hangup
	// before anything came) passes no OnResponse; it is still the first.
	if sess.InviteResponse != nil {
		c.noteResponse(sess.InviteResponse)
	}
	if err != nil {
		var dr *sipgo.ErrDialogResponse
		if errors.As(err, &dr) {
			c.noteFarReason(dr.Res)
		}
		reason, status := notAnswered(err, context.Cause(ctx))
		m.end(c, reason, status, err)
		return
	}

	if err := sess.Ack(context.Background()); err != nil {
		c.logf("ACK: %v", err)
	}
	ans, err := sdp.ParseAnswer(string(sess.InviteResponse.Body()))
	if err != nil {
		// Answered, but there is no media phone can speak into: hang up
		// rather than hold a silent line.
		_ = sess.Bye(context.Background())
		m.end(c, Failed, 0, err)
		return
	}
	c.media.Answered(ans.Addr, ans.Codec)
	c.media.SetDTMF(ans.DTMF)

	upCtx, stopUp := context.WithCancel(context.Background())
	defer stopUp()
	ln, err := m.up(upCtx, c)
	if err != nil {
		// Answered, but there is no inbound audio pipe: hang up rather than
		// hold a one-way line.
		_ = sess.Bye(context.Background())
		m.end(c, Failed, 0, err)
		return
	}
	defer ln.Close() //nolint:errcheck

	select {
	case <-c.hangupCh:
		byeCtx, cancelBye := context.WithTimeout(context.Background(), 5*time.Second)
		if err := sess.Bye(byeCtx); err != nil {
			c.logf("BYE: %v", err)
		}
		cancelBye()
		m.end(c, LocalHangup, 0, nil)
	case <-sess.Context().Done():
		m.end(c, RemoteHangup, 0, nil)
	}
}

// sipgoResponseLimit is the error sipgo v1.6.0's WaitAnswer returns once it
// has read more than 10 responses to one INVITE. sipgo has no sentinel for
// it; TestManyProvisionalsBeforeTheAnswer fails if the text changes.
const sipgoResponseLimit = "more than 10 responses received"

// tooManyResponses says whether WaitAnswer stopped only at its response
// limit while the far end is still ringing (UNIT-175): a carrier refreshing
// its 183 through a long announcement. WaitAnswer checks the limit before it
// reads the next response, so nothing was lost, and called again it reads on
// from the same INVITE transaction. The ring timeout still ends it.
func tooManyResponses(ctx context.Context, err error, sess *sipgo.DialogClientSession) bool {
	return err != nil && err.Error() == sipgoResponseLimit && ctx.Err() == nil &&
		sess.InviteResponse != nil && sess.InviteResponse.IsProvisional()
}

// provisional handles a 180 or 183 of an outbound call (§3): the first one
// is ringing; a 180/183 with SDP brings early media up (§2.3) — before the
// event, so a driver reacting to it can listen at once. Early media that
// comes up on a later provisional, after a ringing without it, is reported
// once as progress. Runs on WaitAnswer's goroutine, one response at a time.
func (m *Manager) provisional(ctx context.Context, c *Call, r *sip.Response, rang *bool) {
	if r.StatusCode != sip.StatusRinging && r.StatusCode != sip.StatusSessionInProgress {
		return
	}
	at := time.Now().UTC().Format(time.RFC3339Nano)
	kind := strconv.Itoa(int(r.StatusCode))
	early := false
	if len(r.Body()) > 0 {
		ans, err := sdp.ParseAnswer(string(r.Body()))
		if err != nil {
			c.logf("%d with SDP phone cannot use, no early media: %v", r.StatusCode, err)
		} else {
			c.media.EarlyMedia(ans.Addr, ans.Codec)
			c.media.SetDTMF(ans.DTMF)
			early = true
		}
	}
	codec := ""
	if early {
		codec = c.media.PayloadType().Name()
	}
	c.mu.Lock()
	newlyEarly := early && !c.early
	if early {
		c.early = true
		c.agreed = codec
	}
	c.mu.Unlock()
	if newlyEarly {
		m.startReading(ctx, c)
	}
	switch {
	case !*rang:
		*rang = true
		data := map[string]any{"kind": kind, "early_media": early, "ringing_at": at}
		if early {
			data["codec"] = codec
		}
		m.publish(c, events.CallRinging, data)
	case newlyEarly:
		m.publish(c, events.CallProgress, map[string]any{"kind": kind, "early_media": true, "progress_at": at, "codec": codec})
	}
}

// firstResponse is ended's first_response (§3.5).
type firstResponse struct {
	code int
	at   time.Time
}

// noteResponse keeps the first response to the INVITE, whatever it was: 100
// Trying from the next hop, a 18x, the answer, a refusal. Later ones change
// nothing.
func (c *Call) noteResponse(r *sip.Response) {
	at := time.Now()
	c.mu.Lock()
	if c.first == nil {
		c.first = &firstResponse{code: int(r.StatusCode), at: at}
	}
	c.mu.Unlock()
}

// startReading starts mirroring the far end's audio to the listen
// destination (§2.3), once per call: an outbound call's from the INVITE, an
// inbound call's from the answer.
func (m *Manager) startReading(ctx context.Context, c *Call) {
	c.readOnce.Do(func() {
		go c.media.ReadLoop(ctx, func(pkt *pionrtp.Packet, at time.Time) {
			c.listener.Send(c.media.PayloadType(), pkt, at)
		})
	})
}

// hasMedia reports whether listen may name a destination: the call is
// answered, or early media is up.
func (c *Call) hasMedia() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.answered || c.early
}

// noteFarReason keeps the Reason header of what the far end ended the call
// with, if it carried one and none was kept before.
func (c *Call) noteFarReason(msg sip.Message) {
	if r := farReasonOf(msg); !r.empty() {
		c.farReason.CompareAndSwap(nil, &r)
	}
}

// up brings an answered call's media up, the same for both directions:
// the far end's audio mirrored to the listen destination (§2.3), audio_in
// opened and forwarded down the RTP leg (§2.2), then answered published.
// Both stop with ctx; the caller closes the returned audio_in once the call
// ends.
func (m *Manager) up(ctx context.Context, c *Call) (*audioin.Listener, error) {
	ln, err := audioin.New(m.cfg.AudioInPortMin, m.cfg.AudioInPortMax)
	if err != nil {
		return nil, err
	}
	m.startReading(ctx, c)

	// One sender at a time owns the call's audio_in; the next takes over once
	// it has gone quiet (see sender). Non-L16 is dropped. Only this reader
	// touches owner; keepAlive reads lastIn, the clock both go by.
	var owner sender
	var lastIn atomic.Int64 // UnixNano of the last frame forwarded from audio_in
	lastIn.Store(time.Now().UnixNano())
	go keepAlive(ctx, c.media, &lastIn)
	presses := make(chan press, pressQueue)
	go m.pressWorker(ctx, c, presses)
	go ln.Read(ctx, func(pt uint8, ssrc uint32, payload []byte) {
		if pt != audioin.L16PayloadType {
			return
		}
		quiet := time.Since(time.Unix(0, lastIn.Load()))
		ok, took, from := owner.admit(ssrc, quiet)
		if !ok {
			return
		}
		if took {
			c.logf("audio_in: sender %08x took over from %08x after %v quiet", ssrc, from, quiet.Round(time.Millisecond))
		}
		samples := audioin.L16ToSamples(payload)
		if len(samples) < 6 {
			return
		}
		// 48 kHz L16 to 8 kHz by averaging each run of 6, then the call's
		// G.711, out on the leg with its own sequence/timestamp/SSRC.
		if err := c.media.WritePayload(c.media.PayloadType().EncodePCM(rtp.DownsampleAvg6x(samples))); err != nil {
			c.logf("forward audio_in: %v", err)
		}
		lastIn.Store(time.Now().UnixNano())
	})

	codec := c.media.PayloadType().Name()
	c.mu.Lock()
	c.answered = true
	c.answeredAt = time.Now()
	c.presses = presses
	c.agreed = codec
	c.mu.Unlock()
	if m.OnAnswered != nil {
		m.OnAnswered(c)
	}
	m.publish(c, events.CallAnswered, map[string]any{
		"answered_at": c.answeredAt.UTC().Format(time.RFC3339Nano),
		"audio_in":    fmt.Sprintf("%s:%d", m.cfg.AudioInHost, ln.Port()),
		"codec":       codec,
	})
	return ln, nil
}

// silenceAfter is how long audio_in may stay quiet before keepAlive fills the
// call: three frames, past a paced sender's jitter, so fill never lands between
// frames of speech, and far inside the seconds after which a trunk drops a call
// whose RTP stopped.
const silenceAfter = 60 * time.Millisecond

// sender is the one source a call's audio_in forwards from (CONTRACT §2.2,
// "One sender"). The first SSRC to arrive owns it; another SSRC takes over
// once the owner has been quiet for silenceAfter, the moment keepAlive starts
// filling the leg, and is dropped while the owner is live. Two live streams
// are never mixed. What goes down the leg carries the call's own SSRC,
// sequence and timestamp, so the far end sees no change of sender.
type sender struct {
	has  bool
	ssrc uint32
}

// admit reports whether a frame from ssrc is forwarded, given how long
// audio_in has been quiet; took is set, with the SSRC it replaces, when the
// frame takes the call over from another sender.
func (s *sender) admit(ssrc uint32, quiet time.Duration) (ok, took bool, from uint32) {
	switch {
	case !s.has:
		s.has, s.ssrc = true, ssrc
		return true, false, 0
	case s.ssrc == ssrc:
		return true, false, 0
	case quiet >= silenceAfter:
		from, s.ssrc = s.ssrc, ssrc
		return true, true, from
	}
	return false, false, 0
}

// keepAlive holds the line (§2.2): while nothing arrives at audio_in, the call
// carries G.711 silence at one packet per 20 ms, on the leg's own stream.
func keepAlive(ctx context.Context, media *rtp.Session, lastIn *atomic.Int64) {
	silence := media.PayloadType().EncodePCM(make([]int16, rtp.SamplesPerFrame))
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if time.Since(time.Unix(0, lastIn.Load())) >= silenceAfter {
			_ = media.WritePayload(silence)
		}
	}
}

// runInbound drives a taken call inside its INVITE handler: while it rings
// it waits for answer (200 OK), hangup (603), the caller giving up (CANCEL,
// answered 487 by sipgo) or the answer timeout (480); once answered it
// carries the audio both ways and ends on either hangup or RTP silence
// (CONTRACT §6.1). Each final response is written before the handler can
// return, and a final non-2xx waits for its ACK.
func (m *Manager) runInbound(c *Call, dlg *sipgo.DialogServerSession, remote *net.UDPAddr) {
	defer m.wg.Done()
	defer c.media.Close() //nolint:errcheck
	defer dlg.Close()     //nolint:errcheck

	timeout := time.NewTimer(m.inboundAnswerTimeout())
	defer timeout.Stop()
	select {
	case <-c.hangupCh:
		m.end(c, Declined, sip.StatusGlobalDecline, nil)
		_ = dlg.Respond(sip.StatusGlobalDecline, "Decline", nil)
		return
	case <-dlg.Context().Done():
		m.end(c, Abandoned, 0, nil)
		return
	case <-timeout.C:
		m.end(c, Unattended, sip.StatusTemporarilyUnavailable, nil)
		_ = dlg.Respond(sip.StatusTemporarilyUnavailable, "Temporarily Unavailable", nil)
		return
	case <-c.answerCh:
	}

	// 200 OK with the one-codec SDP; sipgo retransmits it until the ACK.
	c.media.Answered(remote, c.codec)
	if err := dlg.RespondSDP(sdp.BuildAnswer(m.cfg.AdvertiseHost, c.media.LocalPort(), c.codec, c.media.DTMF())); err != nil {
		// The dialog can end while the 200 waits for its ACK: a CANCEL that
		// won the race with answer, or the caller's BYE right after its ACK,
		// which sipgo may see before the ACK. Only the first is abandoned.
		if errors.Is(context.Cause(dlg.Context()), sip.ErrTransactionCanceled) {
			m.end(c, Abandoned, 0, nil)
			return
		}
		if dlg.Context().Err() != nil {
			m.end(c, RemoteHangup, 0, nil)
			return
		}
		m.byeInbound(c, dlg)
		m.end(c, Failed, 0, fmt.Errorf("200 OK: %w", err))
		return
	}

	upCtx, stopUp := context.WithCancel(context.Background())
	defer stopUp()
	ln, err := m.up(upCtx, c)
	if err != nil {
		m.byeInbound(c, dlg)
		m.end(c, Failed, 0, err)
		return
	}
	defer ln.Close() //nolint:errcheck

	// The call is up. End it on either hangup, or on the caller's silence:
	// an answered inbound call that carries no inbound RTP for
	// RTP_IDLE_TIMEOUT ends failed (§6.1).
	idle := m.rtpIdleTimeout()
	ticker := time.NewTicker(max(idle/10, 50*time.Millisecond))
	defer ticker.Stop()
	for {
		select {
		case <-c.hangupCh:
			m.byeInbound(c, dlg)
			m.end(c, LocalHangup, 0, nil)
			return
		case <-dlg.Context().Done():
			// The caller's BYE: OnBye answered it 200 and ended the dialog.
			m.end(c, RemoteHangup, 0, nil)
			return
		case <-ticker.C:
			if time.Since(c.media.LastInbound()) >= idle {
				m.byeInbound(c, dlg)
				m.end(c, Failed, 0, fmt.Errorf("no inbound RTP for %s", idle))
				return
			}
		}
	}
}

func (m *Manager) byeInbound(c *Call, dlg *sipgo.DialogServerSession) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := dlg.Bye(ctx); err != nil {
		c.logf("BYE: %v", err)
	}
}

// notAnswered maps how WaitAnswer failed onto an end reason.
func notAnswered(err, cause error) (string, int) {
	var dr *sipgo.ErrDialogResponse
	if errors.As(err, &dr) {
		switch code := int(dr.Res.StatusCode); code {
		case sip.StatusBusyHere, sip.StatusGlobalBusyEverywhere:
			return Busy, code
		case sip.StatusGlobalDecline:
			return Declined, code
		default:
			return Failed, code
		}
	}
	switch {
	case errors.Is(cause, errHangup):
		return Cancelled, 0
	case errors.Is(cause, errNoAnswer):
		return NoAnswer, 0
	}
	return Failed, 0
}

func (m *Manager) end(c *Call, reason string, status int, err error) {
	if err != nil {
		c.logf("ended %s (%d): %v", reason, status, err)
	}
	var dur int64
	c.mu.Lock()
	if c.answered {
		dur = time.Since(c.answeredAt).Milliseconds()
	}
	codec := c.agreed
	first := c.first
	c.answered = false
	c.early = false
	c.mu.Unlock()
	// Sending to the listener stops with the call, even if a packet is still
	// in the socket while the media closes.
	if c.listener != nil {
		c.listener.SetDest(nil)
	}
	if m.OnEnding != nil {
		m.OnEnding(c)
	}
	if c.dlg != nil {
		m.inboundDlg.CompareAndDelete(c.dlg, c)
	}
	if c.sipCallID != "" {
		m.bySIPCall.CompareAndDelete(c.sipCallID, c)
	}
	m.forget(c.ID)
	data := map[string]any{"reason": reason, "sip_status": status, "duration_ms": dur}
	if r := c.farReason.Load(); r != nil {
		r.fields(data)
	}
	if !c.inbound && c.media != nil {
		data["far_media"] = farMedia(c.media)
	}
	if codec != "" {
		data["codec"] = codec
	}
	if first != nil {
		data["first_response"] = map[string]any{"code": first.code, "at": first.at.UTC().Format(time.RFC3339Nano)}
	}
	m.publish(c, events.CallEnded, data)
}

// farMedia is ended's far_media (§3): the far end's first RTP packet's
// arrival, absent when none came, and how many came before the answer.
func farMedia(media *rtp.Session) map[string]any {
	first, early := media.FarMedia()
	fm := map[string]any{"early_packets": early}
	if !first.IsZero() {
		fm["first_rtp_at"] = first.UTC().Format(time.RFC3339Nano)
	}
	return fm
}

func (m *Manager) forget(id string) {
	m.mu.Lock()
	delete(m.calls, id)
	m.mu.Unlock()
}

func (m *Manager) publish(c *Call, typ string, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	data["call_id"] = c.ID
	// Written before any goroutine that publishes is started: outbound once
	// the INVITE is out (in run, before WaitAnswer), inbound before incoming.
	if c.sipCallID != "" {
		data["sip_call_id"] = c.sipCallID
	}
	if c.route != "" {
		data["route"] = c.route
	}
	if c.label != "" {
		data["label"] = c.label
	}
	if c.direct {
		data["direct"] = true
	}
	e := events.Event{Type: typ, Subject: c.ID, Data: data, Traceparent: c.traceparent, Time: time.Now()}
	if err := m.pub.Publish(context.Background(), e); err != nil {
		c.logf("publish %s: %v", typ, err)
	}
}

// newCallID is an id phone makes up: outbound "call-" plus 8 hex, inbound
// "call-in-" plus 8 hex (CONTRACT §3, §6.1).
func newCallID(prefix string) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}
