package body

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// UNIT-288: a tap on the ear or the eye gets what the organ takes, byte for
// byte, and nothing that becomes of it is felt by the sense.

func putTap(t *testing.T, a *running, path string, tap map[string]any, want int) OrganView {
	t.Helper()
	code, raw := do(t, http.MethodPut, a.srv.URL+"/bodies/a/"+path, tap)
	if code != want {
		t.Fatalf("PUT %s %v: %d %s, want %d", path, tap, code, raw, want)
	}
	var v OrganView
	if code < 300 {
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
	}
	return v
}

func postIn(t *testing.T, a *running, kind, pack string) int {
	t.Helper()
	resp, err := http.Post(a.srv.URL+"/bodies/a/"+kind+"/in", "application/senml+json", strings.NewReader(pack))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// same wants the packets at s in this order, each from port.
func same(t *testing.T, who string, s *sink, port byte, want [][]byte) {
	t.Helper()
	for i, w := range want {
		if p := s.next(2 * time.Second); p == nil || p[0] != port || !bytes.Equal(p[1:], w) {
			t.Fatalf("%s, packet %d: %x, want %x", who, i, p, w)
		}
	}
}

func TestATapOnTheEar(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing"}
	hs := hearing.server()
	defer hs.Close()
	a := startBody(t, rdb, Config{Name: "a", HearingURL: hs.URL})
	eventually(t, "an ear", func() bool { return senseOn(a.body, "ear") })
	ear := a.body.organs.ear.addr

	tapped := newSink(t, 1)
	v := putTap(t, a, "ear/taps/web", map[string]any{"to": tapped.addr()}, http.StatusCreated)
	if v.Taps["web"].To != tapped.addr() {
		t.Fatalf("the ear's view: %+v", v)
	}
	putTap(t, a, "ear/taps/web", map[string]any{"to": tapped.addr()}, http.StatusOK) // the same again: nothing

	// Two mouths at once, one of them named to this ear.
	var said [][]byte
	name := cnameExt("urn:body:b:")
	for i := range 20 {
		said = append(said, putExt(rtp(0xb0b0b0b0, uint16(i), uint32(960*i), fmt.Sprintf("b%d", i)), name),
			rtp(0xc0c0c0c0, uint16(900+i), uint32(77+960*i), fmt.Sprintf("c%d", i)))
	}
	send := func() {
		for _, p := range said {
			sendUDP(t, ear, p)
		}
	}
	send()
	same(t, "the tap", tapped, 0, said)
	same(t, "hearing", hearing.sinkOf(0), 0, said)

	if got := getSelf(t, a.srv.URL).Ears[0].Taps["web"]; got.To != tapped.addr() || got.Counts["sent"] != 40 {
		t.Fatalf("GET of the body tells the tap: %+v", got)
	}

	// Closed, the ear gives it nothing.
	do(t, http.MethodPut, a.srv.URL+"/bodies/a/ear", map[string]any{"open": false})
	send()
	eventually(t, "dropped as closed", func() bool { return a.body.organs.ear.n.Closed.Load() == 40 })
	if p := tapped.next(200 * time.Millisecond); p != nil {
		t.Fatalf("a closed ear gave its tap %x", p)
	}
	do(t, http.MethodPut, a.srv.URL+"/bodies/a/ear", map[string]any{"open": true})

	// Hearing's session gone and opened again: the tap is the body's.
	publish(t, rdb, HearingStream, "/senses/hearing", "speechrecog.session-closed", "hs-1",
		map[string]any{"session_id": "hs-1", "reason": "failed"})
	eventually(t, "hearing opened again", func() bool { return hearing.openCount() == 2 && senseOn(a.body, "ear") })
	send()
	same(t, "the tap after hearing was opened again", tapped, 0, said)
	same(t, "hearing opened again", hearing.sinkOf(1), 0, said)

	// Taken off: nothing more; and it is gone once.
	if code, _ := do(t, http.MethodDelete, a.srv.URL+"/bodies/a/ear/taps/web", nil); code != http.StatusNoContent {
		t.Fatalf("DELETE: %d", code)
	}
	if code, _ := do(t, http.MethodDelete, a.srv.URL+"/bodies/a/ear/taps/web", nil); code != http.StatusNotFound {
		t.Fatalf("DELETE again: %d", code)
	}
	send()
	same(t, "hearing with no tap", hearing.sinkOf(1), 0, said)
	if p := tapped.next(200 * time.Millisecond); p != nil {
		t.Fatalf("a tap taken off got %x", p)
	}
	var organ []string
	for _, e := range entries(t, rdb, "body_a_events") {
		if typ := fmt.Sprint(e["ce_type"]); strings.HasPrefix(typ, "body.organ-") {
			organ = append(organ, typ)
		}
	}
	if !equal(organ, []string{organTapped, organClosed, organOpened, organUntapped}) {
		t.Fatalf("recorded: %v", organ)
	}
}

// The eye takes a stream and packs, and so does its tap: either or both.
func TestATapOnTheEye(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	sight := &fakeSense{kind: "sight"}
	ss := sight.server()
	defer ss.Close()
	a := startBody(t, rdb, Config{Name: "a", SightURL: ss.URL})
	eventually(t, "an eye", func() bool { return senseOn(a.body, "eye") })
	eye := a.body.organs.eye.conns

	packs := make(chan string, 8)
	page := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		packs <- r.Header.Get("Content-Type") + " " + string(raw)
	}))
	defer page.Close()
	video := newSink(t, 2)
	putTap(t, a, "eye/taps/both", map[string]any{"to": video.addr(), "in": page.URL + "/see"}, http.StatusCreated)

	rtpPkt, rtcp := rtp(5, 1, 90, "picture"), []byte{0x80, 200, 0, 1, 0, 0, 0, 5}
	sendUDP(t, eye[0].LocalAddr().String(), rtpPkt)
	same(t, "the tap's RTP", video, 0, [][]byte{rtpPkt})
	sendUDP(t, eye[1].LocalAddr().String(), rtcp)
	same(t, "the tap's RTCP", video, 1, [][]byte{rtcp})

	seen := `[ {"bn":"urn:space:tavern:painting:", "n":"description","vs":"a ship in a storm"} ]`
	if code := postIn(t, a, "eye", seen); code != http.StatusAccepted {
		t.Fatalf("the eye's ready bus: %d", code)
	}
	select {
	case got := <-packs:
		if got != "application/senml+json "+seen {
			t.Fatalf("the tap's pack: %s", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the tap got no pack")
	}
	if got := sight.posted(); len(got) != 1 || !strings.HasSuffix(got[0], seen) {
		t.Fatalf("sight got %v", got)
	}

	do(t, http.MethodPut, a.srv.URL+"/bodies/a/eye", map[string]any{"open": false})
	if code := postIn(t, a, "eye", seen); code != http.StatusConflict {
		t.Fatalf("a closed eye: %d", code)
	}
	sendUDP(t, eye[0].LocalAddr().String(), rtpPkt)
	if p := video.next(200 * time.Millisecond); p != nil || len(packs) != 0 {
		t.Fatalf("a closed eye gave its tap %x, %d packs", p, len(packs))
	}
}

// Nobody at the address, and one who takes a pack and never answers: hearing
// gets all of it, no later than with no tap.
func TestATapGoneOrStuckCostsTheSenseNothing(t *testing.T) { // not parallel: it holds a tap to 200 ms
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing"}
	hs := hearing.server()
	defer hs.Close()
	a := startBody(t, rdb, Config{Name: "a", HearingURL: hs.URL})
	eventually(t, "an ear", func() bool { return senseOn(a.body, "ear") })
	ear := a.body.organs.ear.addr

	hold := make(chan struct{})
	stuck := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-hold }))
	defer stuck.Close()
	defer close(hold)
	dead := newSink(t, 1)
	deadAddr := dead.addr()
	_ = dead.conns[0].Close()
	putTap(t, a, "ear/taps/dead", map[string]any{"to": deadAddr}, http.StatusCreated)
	putTap(t, a, "ear/taps/stuck", map[string]any{"in": stuck.URL}, http.StatusCreated)

	for i := range 50 {
		p := rtp(1, uint16(i), uint32(960*i), "x")
		began := time.Now()
		sendUDP(t, ear, p)
		same(t, "hearing", hearing.sinkOf(0), 0, [][]byte{p})
		if d := time.Since(began); d > 200*time.Millisecond {
			t.Fatalf("packet %d took %v to reach hearing", i, d)
		}
	}
	began := time.Now()
	for i := range 20 {
		if code := postIn(t, a, "ear", fmt.Sprintf(`[{"n":"speech","vs":"%d"}]`, i)); code != http.StatusAccepted {
			t.Fatalf("pack %d: %d", i, code)
		}
	}
	if d := time.Since(began); d > 2*time.Second {
		t.Fatalf("hearing waited for a tap: %v for 20 packs", d)
	}
	if got := hearing.posted(); len(got) != 20 {
		t.Fatalf("hearing got %d packs of 20", len(got))
	}
	taps := a.body.organs.ear.view().Taps
	if taps["dead"].Counts["errors"] == 0 {
		t.Fatalf("nobody at its address, and it does not show: %+v", taps["dead"])
	}
	if n := taps["stuck"].Counts["dropped"]; n < 20-tapPacks-1 {
		t.Fatalf("the stuck tap: %+v", taps["stuck"])
	}
}

// A body made anew is tapped by nobody and says so; the same spec keeps them.
func TestTapsGoWithTheBody(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing"}
	hs := hearing.server()
	defer hs.Close()
	a := startBody(t, rdb, Config{Name: "a", HearingURL: hs.URL})
	tapped := newSink(t, 1)
	putTap(t, a, "ear/taps/web", map[string]any{"to": tapped.addr()}, http.StatusCreated)
	put := func(spec map[string]any) {
		t.Helper()
		if code, raw := do(t, http.MethodPut, a.srv.URL+"/bodies/a", spec); code != http.StatusOK {
			t.Fatalf("PUT the body: %d %s", code, raw)
		}
	}
	put(map[string]any{"senses": []string{"hearing"}})
	if got := getSelf(t, a.srv.URL).Ears[0].Taps; len(got) != 1 {
		t.Fatalf("the same spec lost its taps: %v", got)
	}
	old := a.body
	put(map[string]any{"senses": []string{"hearing"}, "language": "en"})
	if got := getSelf(t, a.srv.URL).Ears[0].Taps; len(got) != 0 {
		t.Fatalf("a body made anew is tapped: %v", got)
	}
	var made []string
	for _, e := range allEntries(t, rdb, "body_a_events") {
		if e["ce_type"] == bodyMade {
			made = append(made, fmt.Sprint(e["data"]))
		}
	}
	if len(made) != 2 || strings.Contains(made[1], "taps") {
		t.Fatalf("body.made: %v", made)
	}
	if _, err := old.Tap(t.Context(), "ear", "late", tapped.addr(), ""); err == nil || !strings.HasPrefix(err.Error(), "not_found") {
		t.Fatalf("a tap on a body gone: %v", err)
	}
}

func TestATapRefused(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	hearing := &fakeSense{kind: "hearing"}
	hs := hearing.server()
	defer hs.Close()
	a := startBody(t, rdb, Config{Name: "a", HearingURL: hs.URL})
	for _, bad := range []map[string]any{
		{}, {"to": "nowhere"}, {"to": "127.0.0.1:0"}, {"to": "127.0.0.1:99999"}, {"in": "ftp://x/y"}, {"in": "x"},
		{"to": "127.0.0.1:9", "as": "urn:body:a:"},
		{"to": a.body.organs.ear.addr}, {"in": "http://body.test/bodies/a/ear/in"},
	} {
		putTap(t, a, "ear/taps/web", bad, http.StatusBadRequest)
	}
	putTap(t, a, "ear/taps/Bad.Name", map[string]any{"to": "127.0.0.1:9"}, http.StatusBadRequest)
	putTap(t, a, "eye/taps/web", map[string]any{"to": "127.0.0.1:9"}, http.StatusNotFound)
	if len(a.body.organs.ear.view().Taps) != 0 {
		t.Fatal("a refused tap was attached")
	}
}
