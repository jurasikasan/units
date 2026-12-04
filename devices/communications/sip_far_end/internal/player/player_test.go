package player

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/fixture"
)

// The test binary stands in for SIPp when FAKE_SIPP is set: it binds the
// UDP port after -p, creates "started" in its directory on the first
// datagram (as the scenario's marker does on the INVITE), and exits on a
// datagram "bye" (the call over, -m 1) or on SIGTERM.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_SIPP") == "" {
		os.Exit(m.Run())
	}
	port := ""
	for i, a := range os.Args {
		if a == "-p" && i+1 < len(os.Args) {
			port = os.Args[i+1]
		}
	}
	conn, err := net.ListenPacket("udp", "127.0.0.1:"+port)
	if err != nil {
		os.Exit(3)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM)
	go func() { <-sig; os.Exit(0) }()
	buf := make([]byte, 64)
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			os.Exit(4)
		}
		if string(buf[:n]) == "bye" {
			os.Exit(0)
		}
		_ = os.WriteFile("started", nil, 0o644)
	}
}

func freeUDPPort(t *testing.T) int {
	t.Helper()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	return c.LocalAddr().(*net.UDPAddr).Port
}

func newPlayer(t *testing.T) (*Player, string) {
	t.Helper()
	t.Setenv("FAKE_SIPP", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	port := freeUDPPort(t)
	p := &Player{Dir: t.TempDir(), SIPp: exe, Args: []string{"-p", strconv.Itoa(port)}, SIPPort: port}
	t.Cleanup(p.Stop)
	legs := t.TempDir()
	for _, kind := range []string{"early_answer", "refused_503"} {
		data, err := fixture.Leg(kind)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(legs, kind+".pcap"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return p, legs
}

func send(t *testing.T, port int, msg string) {
	t.Helper()
	c, err := net.Dial("udp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Write([]byte(msg)); err != nil {
		t.Fatal(err)
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestLoadPlaysOneCallPerLoad(t *testing.T) {
	p, legs := newPlayer(t)
	ctx := context.Background()

	rec, err := p.Load(ctx, Source{Pcap: filepath.Join(legs, "early_answer.pcap")})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Final == nil || rec.Final.Status != 200 || rec.AudioPackets == 0 {
		t.Fatalf("record of early_answer: %+v", rec)
	}
	first := p.cur
	if !procListening(p.SIPPort) {
		t.Fatal("Load returned before SIPp listened")
	}
	for _, f := range []string{"scenario.xml", "record.json", "far_end.pcap"} {
		if _, err := os.Stat(filepath.Join(first.dir, f)); err != nil {
			t.Fatal(err)
		}
	}

	// Not yet called: a second leg replaces it.
	rec, err = p.Load(ctx, Source{Pcap: filepath.Join(legs, "refused_503.pcap")})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Final == nil || rec.Final.Status != 503 {
		t.Fatalf("record of refused_503: %+v", rec)
	}
	if first.alive() {
		t.Fatal("the replaced leg's SIPp still runs")
	}
	if _, err := os.Stat(first.dir); !os.IsNotExist(err) {
		t.Fatal("the replaced leg's directory is left behind")
	}

	// The INVITE is in: a load is refused while the call plays.
	send(t, p.SIPPort, "INVITE")
	waitFor(t, "the started marker", func() bool { _, err := os.Stat(p.cur.started); return err == nil })
	_, err = p.Load(ctx, Source{Pcap: filepath.Join(legs, "early_answer.pcap")})
	if code(err) != CodeBusy {
		t.Fatalf("load during a call: %v, want busy", err)
	}

	// The call is over (SIPp exits after its one call): the next leg loads.
	send(t, p.SIPPort, "bye")
	cur := p.cur
	waitFor(t, "SIPp to exit after the call", func() bool { return !cur.alive() })
	if _, err := p.Load(ctx, Source{Pcap: filepath.Join(legs, "early_answer.pcap")}); err != nil {
		t.Fatal(err)
	}
}

func TestLoadByURL(t *testing.T) {
	p, legs := newPlayer(t)
	srv := httptest.NewServer(http.FileServer(http.Dir(legs)))
	defer srv.Close()

	rec, err := p.Load(context.Background(), Source{URL: srv.URL + "/refused_503.pcap"})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Final == nil || rec.Final.Status != 503 {
		t.Fatalf("record: %+v", rec)
	}
	if _, err := os.Stat(filepath.Join(p.cur.dir, "leg.pcap")); err != nil {
		t.Fatal(err)
	}

	_, err = p.Load(context.Background(), Source{URL: srv.URL + "/missing.pcap"})
	if code(err) != CodeBadSource {
		t.Fatalf("missing URL: %v, want bad_source", err)
	}
}

func TestLoadRefusals(t *testing.T) {
	p, legs := newPlayer(t)
	ctx := context.Background()
	junk := filepath.Join(t.TempDir(), "junk.pcap")
	if err := os.WriteFile(junk, []byte("not a pcap"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		src  Source
		want string
	}{
		{"neither", Source{}, CodeBadSource},
		{"both", Source{Pcap: filepath.Join(legs, "early_answer.pcap"), URL: "http://x/y"}, CodeBadSource},
		{"no such file", Source{Pcap: filepath.Join(legs, "nope.pcap")}, CodeBadSource},
		{"not http", Source{URL: "file:///etc/passwd"}, CodeBadSource},
		{"not a leg", Source{Pcap: junk}, CodeBadRecord},
	}
	for _, c := range cases {
		if _, err := p.Load(ctx, c.src); code(err) != c.want {
			t.Errorf("%s: %v, want %s", c.name, err, c.want)
		}
	}

	p.SIPp = filepath.Join(t.TempDir(), "no-sipp")
	if _, err := p.Load(ctx, Source{Pcap: filepath.Join(legs, "early_answer.pcap")}); code(err) != CodeNotStarted {
		t.Errorf("no SIPp: %v, want not_started", err)
	}
}
