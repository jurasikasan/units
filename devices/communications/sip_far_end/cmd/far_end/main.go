// far_end: a SIP far end replayed from a recorded call leg.
//
//	far_end generate -record leg.pcap -out dir   scenario.xml, far_end.pcap, record.json
//	far_end serve                                generate from RECORD, then run SIPp as the far end
//	far_end probe -record leg.pcap -to host:port  call the far end as the record's caller did, compare
//	far_end fixture -kind early_answer -out x.pcap  a synthetic recorded leg, for checks and the showcase
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/fixture"
	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/probe"
	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/record"
	"github.com/jurasikasan/units/devices/communications/sip_far_end/internal/scenario"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "generate":
		err = generateCmd(os.Args[2:])
	case "serve":
		err = serve()
	case "probe":
		err = probeCmd(os.Args[2:])
	case "fixture":
		err = fixtureCmd(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "far_end:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: far_end generate|serve|probe|fixture [flags]")
	os.Exit(2)
}

func readRecord(path string) (*record.Record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return record.Read(f)
}

// generate writes scenario.xml, far_end.pcap (when the far end sent audio)
// and record.json (what was read) into dir.
func generate(recordPath, dir string) (*record.Record, error) {
	rec, err := readRecord(recordPath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", recordPath, err)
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
	if err := os.WriteFile(filepath.Join(dir, "scenario.xml"), []byte(scenario.Render(rec, audio)), 0o644); err != nil {
		return nil, err
	}
	js, _ := json.MarshalIndent(rec, "", "  ")
	return rec, os.WriteFile(filepath.Join(dir, "record.json"), append(js, '\n'), 0o644)
}

func generateCmd(args []string) error {
	fs := flag.NewFlagSet("generate", flag.ExitOnError)
	in := fs.String("record", "", "the recorded leg, a pcap")
	out := fs.String("out", ".", "directory for scenario.xml, far_end.pcap, record.json")
	_ = fs.Parse(args)
	if *in == "" {
		return errors.New("generate: -record is required")
	}
	rec, err := generate(*in, *out)
	if err != nil {
		return err
	}
	js, _ := json.Marshal(rec)
	fmt.Println(string(js))
	return nil
}

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// serve generates from RECORD and runs SIPp as the far end of every call
// that comes in, until SIPp ends or the container is stopped. SIPp's screen
// is dropped; its errors go to stderr.
func serve() error {
	recordPath := os.Getenv("RECORD")
	if recordPath == "" {
		return errors.New("RECORD (the recorded leg's pcap) is not set")
	}
	dir := env("WORK_DIR", "/tmp/far_end")
	rec, err := generate(recordPath, dir)
	if err != nil {
		return err
	}
	js, _ := json.Marshal(rec)
	fmt.Println("far_end: replaying", string(js))
	args := []string{"-sf", filepath.Join(dir, "scenario.xml"),
		"-p", env("SIP_PORT", "5060"),
		"-min_rtp_port", env("RTP_PORT_MIN", "6000"), "-max_rtp_port", env("RTP_PORT_MAX", "6199"),
		"-nostdin"}
	if ip := os.Getenv("SIP_ADVERTISE_ADDR"); ip != "" {
		args = append(args, "-i", ip, "-mi", ip)
	}
	if max := os.Getenv("MAX_CALLS"); max != "" {
		if _, err := strconv.Atoi(max); err != nil {
			return fmt.Errorf("MAX_CALLS %q: %w", max, err)
		}
		args = append(args, "-m", max)
	}
	cmd := exec.Command("sipp", args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, io.Discard, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		for s := range sig {
			_ = cmd.Process.Signal(s)
		}
	}()
	return cmd.Wait()
}

func probeCmd(args []string) error {
	fs := flag.NewFlagSet("probe", flag.ExitOnError)
	in := fs.String("record", "", "the recorded leg the far end replays")
	to := fs.String("to", "127.0.0.1:5060", "the far end's SIP address")
	tol := fs.Duration("tolerance", 200*time.Millisecond, "how far a time may be from the record's")
	minAudio := fs.Float64("min-audio", 0.9, "share of the record's audio packets that must arrive")
	_ = fs.Parse(args)
	if *in == "" {
		return errors.New("probe: -record is required")
	}
	rec, err := readRecord(*in)
	if err != nil {
		return err
	}
	obs, err := probe.Call(*to, rec)
	if err != nil {
		return err
	}
	cmp := probe.Compare(rec, obs, *tol, *minAudio)
	js, _ := json.MarshalIndent(cmp, "", "  ")
	fmt.Println(string(js))
	if !cmp.OK {
		return errors.New("the far end did not do what the record did")
	}
	return nil
}

func fixtureCmd(args []string) error {
	fs := flag.NewFlagSet("fixture", flag.ExitOnError)
	kind := fs.String("kind", "", "early_answer | refused_503 | cancelled")
	out := fs.String("out", "", "the pcap to write")
	_ = fs.Parse(args)
	if *out == "" {
		return errors.New("fixture: -out is required")
	}
	data, err := fixture.Leg(*kind)
	if err != nil {
		return err
	}
	return os.WriteFile(*out, data, 0o644)
}
