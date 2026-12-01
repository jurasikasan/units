package recorder

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeStore is artifact_store's PUT /v1/{space}/{name}, as its swagger says it
// answers: the file's name, sha256 and size.
type fakeStore struct {
	mu    sync.Mutex
	files map[string][]byte
	fail  bool
}

func newFakeStore(t *testing.T) (*fakeStore, *httptest.Server) {
	fs := &fakeStore{files: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || !strings.HasPrefix(r.URL.Path, "/v1/") {
			http.NotFound(w, r)
			return
		}
		if fs.fail {
			http.Error(w, "S3 unavailable", http.StatusServiceUnavailable)
			return
		}
		body, _ := io.ReadAll(r.Body)
		fs.mu.Lock()
		fs.files[strings.TrimPrefix(r.URL.Path, "/v1/")] = body
		fs.mu.Unlock()
		sum := sha256.Sum256(body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"name":%q,"sha256":%q,"size":%d,"content_type":%q}`,
			r.URL.Path, hex.EncodeToString(sum[:]), len(body), r.Header.Get("Content-Type"))
	}))
	t.Cleanup(srv.Close)
	return fs, srv
}

func (fs *fakeStore) get(path string) []byte {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return fs.files[path]
}

var nextPorts = struct {
	sync.Mutex
	n int
}{n: 47600}

func newService(t *testing.T, store Store, idle time.Duration) (*Service, *MemorySink) {
	nextPorts.Lock()
	lo := nextPorts.n
	nextPorts.n += 20
	nextPorts.Unlock()
	sink := &MemorySink{}
	return NewService(Config{Host: "127.0.0.1", PortMin: lo, PortMax: lo + 19, MaxSessions: 2,
		MaxDuration: time.Minute, IdleTimeout: idle, Space: "calls", Store: store, Sink: sink}), sink
}

// sender sends paced RTP to a leg, as a line does: 20 ms packets in real time.
type sender struct {
	conn *net.UDPConn
	ssrc uint32
	seq  uint16
	ts   uint32
}

func newSender(t *testing.T, to string, ssrc uint32) *sender {
	a, err := net.ResolveUDPAddr("udp", to)
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.DialUDP("udp", nil, a)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return &sender{conn: c, ssrc: ssrc}
}

func (s *sender) packet(pt uint8, payload []byte) []byte {
	h := make([]byte, 12, 12+len(payload))
	h[0] = 0x80
	h[1] = pt
	binary.BigEndian.PutUint16(h[2:], s.seq)
	binary.BigEndian.PutUint32(h[4:], s.ts)
	binary.BigEndian.PutUint32(h[8:], s.ssrc)
	return append(h, payload...)
}

// tone sends hz for d: PCMU at 8 kHz (pt 0) or L16 at 48 kHz (pt 96).
func (s *sender) tone(t *testing.T, pt uint8, hz float64, d time.Duration) [][]byte {
	rate, per := 8000, 160
	if pt == ptL16 {
		rate, per = 48000, 960
	}
	var sent [][]byte
	start := time.Now()
	for i := 0; i < int(d/(20*time.Millisecond)); i++ {
		var payload []byte
		for k := 0; k < per; k++ {
			v := int16(8000 * math.Sin(2*math.Pi*hz*float64(int(s.ts)+k)/float64(rate)))
			if pt == ptL16 {
				payload = binary.BigEndian.AppendUint16(payload, uint16(v))
			} else {
				payload = append(payload, ulaw(v))
			}
		}
		p := s.packet(pt, payload)
		if _, err := s.conn.Write(p); err != nil {
			return sent // the leg is gone (ICMP refused): the recording ended
		}
		sent = append(sent, p)
		s.seq++
		s.ts += uint32(per)
		time.Sleep(time.Until(start.Add(time.Duration(i+1) * 20 * time.Millisecond)))
	}
	return sent
}

// ulaw is G.711 µ-law encoding, for the tests' sender.
func ulaw(v int16) byte {
	const bias, clip = 0x84, 32635
	s := int(v)
	sign := 0
	if s < 0 {
		s, sign = -s, 0x80
	}
	if s > clip {
		s = clip
	}
	s += bias
	exp := 7
	for mask := 0x4000; s&mask == 0 && exp > 0; mask >>= 1 {
		exp--
	}
	mant := (s >> (exp + 3)) & 0x0F
	return ^byte(sign | exp<<4 | mant)
}

// power of hz in pcm[from:to] (Goertzel), normalised per sample.
func power(pcm []int16, from, to int, hz float64) float64 {
	if to > len(pcm) {
		to = len(pcm)
	}
	w := 2 * math.Cos(2*math.Pi*hz/Rate)
	var s1, s2 float64
	for _, v := range pcm[from:to] {
		s1, s2 = float64(v)+w*s1-s2, s1
	}
	n := float64(to - from)
	return (s1*s1 + s2*s2 - w*s1*s2) / (n * n)
}

func samples(t *testing.T, b []byte) []int16 {
	if len(b) < 44 || string(b[:4]) != "RIFF" {
		t.Fatalf("not a WAV: %d bytes", len(b))
	}
	out := make([]int16, (len(b)-44)/2)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(b[44+2*i:]))
	}
	return out
}

// The whole of it: two legs, the far one relayed on, a tone on each at its own
// time, closed; each track holds its own tone where it was sent, the mix both,
// the relay every packet as it came, the events in order.
func TestRecordTwoLegs(t *testing.T) {
	fs, srv := newFakeStore(t)
	svc, sink := newService(t, ArtifactStore{Base: srv.URL}, 0)

	onward, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = onward.Close() }()
	var relayed [][]byte
	var rmu sync.Mutex
	go func() {
		buf := make([]byte, 2048)
		for {
			n, _, err := onward.ReadFromUDP(buf)
			if err != nil {
				return
			}
			rmu.Lock()
			relayed = append(relayed, append([]byte(nil), buf[:n]...))
			rmu.Unlock()
		}
	}()

	tp := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	id, legs, err := svc.Open(context.Background(), Options{Name: "call-1", Relay: map[string]string{"far": onward.LocalAddr().String()}}, tp)
	if err != nil {
		t.Fatal(err)
	}
	if len(legs) != 2 || legs[0].Name != "far" || legs[1].Name != "near" {
		t.Fatalf("legs %v, want far and near", legs)
	}
	far := newSender(t, legs[0].Address, 0x11111111)
	near := newSender(t, legs[1].Address, 0x22222222)

	var sent [][]byte
	done := make(chan struct{})
	go func() { sent = far.tone(t, ptPCMU, 440, 400*time.Millisecond); close(done) }()
	time.Sleep(600 * time.Millisecond)
	<-done
	near.tone(t, ptL16, 1000, 400*time.Millisecond)
	time.Sleep(50 * time.Millisecond)

	rec, err := svc.Close(id)
	if err != nil {
		t.Fatal(err)
	}
	if rec.CompletionCause != CauseStopped || rec.Name != "call-1" || rec.Space != "calls" {
		t.Fatalf("record %+v", rec)
	}
	if rec.DurationMS < 900 || rec.DurationMS > 1300 {
		t.Fatalf("duration %d ms, want about 1000", rec.DurationMS)
	}
	if rec.Tracks[0].Packets != 20 || rec.Tracks[1].Packets != 20 || rec.Tracks[0].Relayed != 20 {
		t.Fatalf("tracks %+v, want 20 packets each and far's 20 relayed", rec.Tracks)
	}
	if rec.Mix == nil || rec.Tracks[0].File == nil || rec.Tracks[1].File == nil {
		t.Fatalf("files missing: %+v", rec)
	}
	if !strings.HasSuffix(rec.Tracks[0].File.URL, "/v1/calls/call-1.far.wav") || rec.Mix.MediaType != "audio/wav" {
		t.Fatalf("far file %+v, mix %+v", rec.Tracks[0].File, rec.Mix)
	}

	farPCM := samples(t, fs.get("calls/call-1.far.wav"))
	nearPCM := samples(t, fs.get("calls/call-1.near.wav"))
	mixPCM := samples(t, fs.get("calls/call-1.mix.wav"))
	if len(farPCM) != len(nearPCM) || len(farPCM) != len(mixPCM) {
		t.Fatalf("lengths far %d near %d mix %d, want one timeline", len(farPCM), len(nearPCM), len(mixPCM))
	}
	ms := func(n int) int { return n * Rate / 1000 }
	// far: 440 Hz in its first 400 ms, nothing of near's tone; after it, silence.
	if p := power(farPCM, ms(50), ms(350), 440); p < 1e6 {
		t.Errorf("far has no 440 Hz where it was sent: %.0f", p)
	}
	if p := power(farPCM, ms(50), ms(350), 1000); p > 1e5 {
		t.Errorf("far has 1000 Hz: %.0f", p)
	}
	if p := power(farPCM, ms(700), ms(950), 440); p > 1e5 {
		t.Errorf("far not silent after its tone: %.0f", p)
	}
	// near: silence first, then 1000 Hz from about 600 ms.
	if p := power(nearPCM, ms(50), ms(350), 1000); p > 1e5 {
		t.Errorf("near not silent before its tone: %.0f", p)
	}
	if p := power(nearPCM, ms(700), ms(950), 1000); p < 1e6 {
		t.Errorf("near has no 1000 Hz where it was sent: %.0f", p)
	}
	// mix: each where it was.
	if power(mixPCM, ms(50), ms(350), 440) < 1e6 || power(mixPCM, ms(700), ms(950), 1000) < 1e6 {
		t.Error("mix lacks one of the tones")
	}

	rmu.Lock()
	if len(relayed) != len(sent) {
		t.Fatalf("relayed %d packets, sent %d", len(relayed), len(sent))
	}
	for i := range sent {
		if string(relayed[i]) != string(sent[i]) {
			t.Fatalf("relayed packet %d differs from what was sent", i)
		}
	}
	rmu.Unlock()

	evs := sink.Events()
	if len(evs) != 3 || evs[0].Type != TypeStartOfInput || evs[0].Data["leg"] != "far" ||
		evs[1].Type != TypeStartOfInput || evs[1].Data["leg"] != "near" || evs[2].Type != TypeRecordComplete {
		t.Fatalf("events %+v", evs)
	}
	for _, e := range evs {
		if e.Subject != id || e.Traceparent != tp {
			t.Fatalf("event %s: subject %q traceparent %q", e.Type, e.Subject, e.Traceparent)
		}
	}
	if evs[2].Data["completion_cause"] != CauseStopped || evs[2].Data["mix"] == nil {
		t.Fatalf("record-complete data %v", evs[2].Data)
	}

	// Closing again answers the same record, with no second event.
	again, err := svc.Close(id)
	if err != nil || again.Mix == nil || again.Mix.SHA256 != rec.Mix.SHA256 || len(sink.Events()) != 3 {
		t.Fatalf("second close: %+v, %v, %d events", again, err, len(sink.Events()))
	}
}

func TestNothingHeard(t *testing.T) {
	fs, srv := newFakeStore(t)
	svc, sink := newService(t, ArtifactStore{Base: srv.URL}, 0)
	id, _, err := svc.Open(context.Background(), Options{}, "")
	if err != nil {
		t.Fatal(err)
	}
	rec, _ := svc.Close(id)
	if rec.CompletionCause != CauseNoInput || rec.Mix != nil || len(fs.files) != 0 {
		t.Fatalf("record %+v, files %d", rec, len(fs.files))
	}
	if evs := sink.Events(); len(evs) != 1 || evs[0].Type != TypeRecordComplete {
		t.Fatalf("events %+v", evs)
	}
}

func TestEndsByItself(t *testing.T) {
	_, srv := newFakeStore(t)
	svc, sink := newService(t, ArtifactStore{Base: srv.URL}, 300*time.Millisecond)
	waitComplete := func() map[string]any {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			for _, e := range sink.Events() {
				if e.Type == TypeRecordComplete {
					return e.Data
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("no record-complete")
		return nil
	}

	id, legs, err := svc.Open(context.Background(), Options{Legs: []string{"line"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	newSender(t, legs[0].Address, 7).tone(t, ptPCMU, 440, 100*time.Millisecond)
	if d := waitComplete(); d["completion_cause"] != CauseSilence {
		t.Fatalf("after silence: %v", d)
	}
	if rec, _ := svc.Close(id); rec.CompletionCause != CauseSilence {
		t.Fatalf("close after it ended: %+v", rec)
	}

	sink.mu.Lock()
	sink.events = nil
	sink.mu.Unlock()
	_, legs, err = svc.Open(context.Background(), Options{Legs: []string{"line"}, MaxDuration: 200 * time.Millisecond}, "")
	if err != nil {
		t.Fatal(err)
	}
	sending := make(chan struct{})
	go func() {
		defer close(sending)
		newSender(t, legs[0].Address, 8).tone(t, ptPCMU, 440, 400*time.Millisecond)
	}()
	if d := waitComplete(); d["completion_cause"] != CauseMaxtime {
		t.Fatalf("at the longest: %v", d)
	}
	<-sending
}

func TestStoreRefuses(t *testing.T) {
	fs, srv := newFakeStore(t)
	fs.fail = true
	svc, _ := newService(t, ArtifactStore{Base: srv.URL}, 0)
	id, legs, _ := svc.Open(context.Background(), Options{Legs: []string{"line"}}, "")
	newSender(t, legs[0].Address, 9).tone(t, ptPCMU, 440, 60*time.Millisecond)
	time.Sleep(30 * time.Millisecond)
	rec, _ := svc.Close(id)
	if rec.CompletionCause != CauseURIFail || !strings.Contains(rec.Error, "503") {
		t.Fatalf("record %+v", rec)
	}
}

func TestRefusals(t *testing.T) {
	svc, _ := newService(t, nil, 0)
	ctx := context.Background()
	code := func(err error) string {
		var e *Error
		if errors.As(err, &e) {
			return e.Code
		}
		return fmt.Sprint(err)
	}
	for _, c := range []struct {
		o    Options
		want string
	}{
		{Options{Legs: []string{"Far"}}, "bad_argument"},
		{Options{Legs: []string{"mix"}}, "bad_argument"},
		{Options{Legs: []string{"a", "a"}}, "bad_argument"},
		{Options{Legs: []string{"a", "b", "c", "d", "e"}}, "bad_argument"},
		{Options{Name: "a/b"}, "bad_argument"},
		{Options{Space: "X"}, "bad_argument"},
		{Options{Relay: map[string]string{"side": "127.0.0.1:9"}}, "unknown_leg"},
		{Options{Relay: map[string]string{"far": "nowhere"}}, "bad_target"},
	} {
		if _, _, err := svc.Open(ctx, c.o, ""); code(err) != c.want {
			t.Errorf("open %+v: %v, want %s", c.o, err, c.want)
		}
	}
	a, _, _ := svc.Open(ctx, Options{}, "")
	_, _, _ = svc.Open(ctx, Options{}, "")
	if _, _, err := svc.Open(ctx, Options{}, ""); code(err) != "capacity" {
		t.Errorf("third open of two: %v", err)
	}
	if err := svc.Relay(a, "side", ""); code(err) != "unknown_leg" {
		t.Errorf("relay of no leg: %v", err)
	}
	if err := svc.Relay("rec-00000000", "far", ""); code(err) != "unknown_session" {
		t.Errorf("relay of no session: %v", err)
	}
	if _, err := svc.Close("rec-00000000"); code(err) != "unknown_session" {
		t.Errorf("close of no session: %v", err)
	}
}

func TestMCP(t *testing.T) {
	_, srv := newFakeStore(t)
	svc, _ := newService(t, ArtifactStore{Base: srv.URL}, 0)
	ctx := context.Background()
	t1, t2 := mcp.NewInMemoryTransports()
	ss, err := NewMCPServer(svc).Connect(ctx, t1, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close(); _ = ss.Wait() }()

	call := func(name string, args any) *mcp.CallToolResult {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := call("open", map[string]any{"legs": []string{"line"}, "idle_timeout_ms": 0})
	out, _ := res.StructuredContent.(map[string]any)
	id, _ := out["session_id"].(string)
	if res.IsError || !strings.HasPrefix(id, "rec-") {
		t.Fatalf("open: %+v", res)
	}
	if res := call("relay", map[string]any{"session_id": id, "leg": "line", "to": ""}); res.IsError {
		t.Fatalf("relay: %+v", res)
	}
	res = call("close", map[string]any{"session_id": id})
	out, _ = res.StructuredContent.(map[string]any)
	if res.IsError || out["completion_cause"] != CauseNoInput {
		t.Fatalf("close: %+v", res)
	}
	res = call("close", map[string]any{"session_id": "rec-ffffffff"})
	if !res.IsError {
		t.Fatal("close of no session is not an error")
	}
	if tc, ok := res.Content[0].(*mcp.TextContent); !ok || !strings.HasPrefix(tc.Text, "unknown_session") {
		t.Fatalf("error text %+v", res.Content)
	}
}
