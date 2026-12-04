// Package player keeps one far end resident: it is told which recorded leg
// to play to the next INVITE, generates that leg's scenario and runs SIPp for
// exactly one call with it.
//
// One call at a time. A leg loaded while the previous one is still awaited
// replaces it; a load while a call plays is refused (busy). SIPp takes one
// call per load (-m 1): a second INVITE during that call gets no answer, and
// once the call is over nothing answers until the next load.
package player

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/record"
	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/scenario"
)

// Refusal codes: the first word of a refused load's error text.
const (
	CodeBusy       = "busy"        // a call is playing; load again once it ended
	CodeBadSource  = "bad_source"  // neither or both of pcap and url, or they cannot be read
	CodeBadRecord  = "bad_record"  // the pcap was read but is not a call leg this unit reads
	CodeNotStarted = "not_started" // SIPp did not come up with the leg
)

// Error is a refused load.
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Code + ": " + e.Msg }

func refuse(code, format string, a ...any) error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, a...)}
}

// MaxFetch is the most a leg fetched by url may weigh.
const MaxFetch = 1 << 30

// Source is where a leg comes from: a pcap on a path the far end can read
// (a mounted volume), or an http(s) URL it GETs (artifact_store's read is one).
type Source struct {
	Pcap string
	URL  string
}

// Player runs SIPp for one call per loaded leg.
type Player struct {
	Dir     string   // run directories go here, one per load
	SIPp    string   // the program; "sipp" when empty
	Args    []string // SIPp's flags besides -sf and -m: -p, RTP ports, -i, -mi
	SIPPort int      // the UDP port SIPp is to listen on, waited for after start
	Client  *http.Client
	// Listening says whether something listens on the UDP port; the
	// kernel's /proc/net/udp when nil.
	Listening func(port int) bool
	Log       io.Writer // SIPp's stderr; os.Stderr when nil

	mu  sync.Mutex
	n   int
	cur *run
}

type run struct {
	dir     string
	cmd     *exec.Cmd
	done    chan struct{}
	stderr  *tail
	started string
}

func (r *run) alive() bool {
	select {
	case <-r.done:
		return false
	default:
		return true
	}
}

// Load makes src the leg the next INVITE is played, and returns what was read
// from it. It returns once SIPp listens.
func (p *Player) Load(ctx context.Context, src Source) (*record.Record, error) {
	if (src.Pcap == "") == (src.URL == "") {
		return nil, refuse(CodeBadSource, "give exactly one of pcap and url")
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.cur != nil && p.cur.alive() {
		if _, err := os.Stat(p.cur.started); err == nil {
			return nil, refuse(CodeBusy, "a call is playing; load again once it ended")
		}
		p.stopLocked()
	}
	if p.cur != nil {
		_ = os.RemoveAll(p.cur.dir)
		p.cur = nil
	}

	p.n++
	dir := filepath.Join(p.Dir, "call-"+strconv.Itoa(p.n))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(dir)
		}
	}()

	leg := src.Pcap
	if src.URL != "" {
		leg = filepath.Join(dir, "leg.pcap")
		if err := p.fetch(ctx, src.URL, leg); err != nil {
			return nil, err
		}
	} else if _, err := os.Stat(leg); err != nil {
		return nil, refuse(CodeBadSource, "%v", err)
	}

	started := filepath.Join(dir, "started")
	rec, err := Generate(leg, dir, started)
	if err != nil {
		var re *readError
		if errors.As(err, &re) {
			return nil, refuse(CodeBadRecord, "%v", re.err)
		}
		return nil, err
	}

	r, err := p.start(dir, started)
	if err != nil {
		return nil, err
	}
	p.cur, keep = r, true
	return rec, nil
}

// Stop ends the SIPp of the current leg, if one runs.
func (p *Player) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopLocked()
}

func (p *Player) stopLocked() {
	if p.cur == nil || !p.cur.alive() {
		return
	}
	_ = p.cur.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-p.cur.done:
	case <-time.After(3 * time.Second):
		_ = p.cur.cmd.Process.Kill()
		<-p.cur.done
	}
}

func (p *Player) start(dir, started string) (*run, error) {
	prog := p.SIPp
	if prog == "" {
		prog = "sipp"
	}
	args := append([]string{"-sf", filepath.Join(dir, "scenario.xml"), "-m", "1"}, p.Args...)
	cmd := exec.Command(prog, args...)
	r := &run{dir: dir, cmd: cmd, done: make(chan struct{}), stderr: &tail{}, started: started}
	var log io.Writer = os.Stderr
	if p.Log != nil {
		log = p.Log
	}
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, io.Discard, io.MultiWriter(log, r.stderr)
	if err := cmd.Start(); err != nil {
		return nil, refuse(CodeNotStarted, "%v", err)
	}
	go func() { _ = cmd.Wait(); close(r.done) }()

	listening := p.Listening
	if listening == nil {
		listening = procListening
	}
	deadline := time.Now().Add(5 * time.Second)
	for !listening(p.SIPPort) {
		select {
		case <-r.done:
			return nil, refuse(CodeNotStarted, "SIPp exited: %s", strings.TrimSpace(r.stderr.String()))
		case <-time.After(20 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			<-r.done
			return nil, refuse(CodeNotStarted, "SIPp did not listen on %d within 5 s: %s", p.SIPPort, strings.TrimSpace(r.stderr.String()))
		}
	}
	return r, nil
}

func (p *Player) fetch(ctx context.Context, raw, dst string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return refuse(CodeBadSource, "url %q is not an http(s) URL", raw)
	}
	client := p.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return refuse(CodeBadSource, "%v", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return refuse(CodeBadSource, "%v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return refuse(CodeBadSource, "GET %s: %s", u.Redacted(), resp.Status)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, MaxFetch+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return refuse(CodeBadSource, "GET %s: %v", u.Redacted(), err)
	}
	if n > MaxFetch {
		return refuse(CodeBadSource, "GET %s: more than %d bytes", u.Redacted(), int64(MaxFetch))
	}
	return nil
}

type readError struct{ err error }

func (e *readError) Error() string { return e.err.Error() }

// Generate writes scenario.xml, far_end.pcap (when the far end sent audio)
// and record.json (what was read) into dir. A non-empty started is the file
// the scenario creates once the INVITE is in.
func Generate(recordPath, dir, started string) (*record.Record, error) {
	f, err := os.Open(recordPath)
	if err != nil {
		return nil, err
	}
	rec, err := record.Read(f)
	_ = f.Close()
	if err != nil {
		return nil, &readError{fmt.Errorf("%s: %w", recordPath, err)}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	audio := ""
	if len(rec.Audio) > 0 {
		audio = "far_end.pcap"
		f, err := os.Create(filepath.Join(dir, audio))
		if err != nil {
			return nil, err
		}
		if err := scenario.WriteAudio(f, rec); err != nil {
			_ = f.Close()
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
	}
	xml := scenario.RenderMarking(rec, audio, started)
	if err := os.WriteFile(filepath.Join(dir, "scenario.xml"), []byte(xml), 0o644); err != nil {
		return nil, err
	}
	js, _ := json.MarshalIndent(rec, "", "  ")
	return rec, os.WriteFile(filepath.Join(dir, "record.json"), append(js, '\n'), 0o644)
}

// procListening says whether a UDP socket is bound to port, from the
// kernel's tables.
func procListening(port int) bool {
	want := fmt.Sprintf(":%04X", port)
	for _, table := range []string{"/proc/net/udp", "/proc/net/udp6"} {
		f, err := os.Open(table)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) > 1 && strings.HasSuffix(fields[1], want) {
				_ = f.Close()
				return true
			}
		}
		_ = f.Close()
	}
	return false
}

// tail keeps the last few KB written to it.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if len(t.buf) > 4096 {
		t.buf = t.buf[len(t.buf)-4096:]
	}
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
