package body

import (
	"context"
	"encoding/binary"
	"net/http"
	"strings"
	"testing"
	"time"
)

// UNIT-277: a mouth paired as somebody says so on every packet to that
// target, in an RTP header extension (CNAME, RFC 7941), and to no other.
func TestTheMouthIsNamedToATarget(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	speaking := &fakeSpeaking{rdb: rdb}
	sp := speaking.server()
	defer sp.Close()
	a := startBody(t, rdb, Config{Name: "a", SpeakingURL: sp.URL + "/", Voice: "piper_lessac"})
	ear, line := newSink(t, 1), newSink(t, 1)
	put := func(id string, body map[string]any) int {
		code, _ := do(t, http.MethodPut, a.srv.URL+"/bodies/a/mouth/targets/"+id, body)
		return code
	}
	for _, bad := range []string{"mira", "urn:", "urn:body:мира:", "urn:body:a b:", "urn:" + strings.Repeat("x", 252)} {
		if code := put("b", map[string]any{"to": ear.addr(), "as": bad}); code != http.StatusBadRequest {
			t.Fatalf("as %q: %d", bad, code)
		}
	}
	const as = "urn:body:mira:"
	put("b", map[string]any{"to": ear.addr()})
	put("line", map[string]any{"to": line.addr()})
	if code := put("b", map[string]any{"to": ear.addr(), "as": as}); code != http.StatusOK {
		t.Fatalf("named: %d", code)
	}
	put("b", map[string]any{"to": ear.addr(), "as": as}) // the same again: not recorded
	var paired []string
	for _, e := range entries(t, rdb, "body_a_events") {
		if e["ce_type"] == organPaired {
			paired = append(paired, e["data"].(string))
		}
	}
	if len(paired) != 3 || strings.Contains(paired[0]+paired[1], `"as"`) || !strings.Contains(paired[2], `"as":"`+as+`"`) {
		t.Fatalf("recorded: %v", paired)
	}

	sent := rtp(0x11111111, 500, 10000, "sound")
	sendUDP(t, a.body.organs.mouth.addr, sent)
	plain, told := line.next(2*time.Second), ear.next(2*time.Second)
	if plain == nil || told == nil {
		t.Fatal("a target got nothing")
	}
	plain, told = plain[1:], told[1:]
	if plain[0]&0x10 != 0 || string(plain[12:]) != "sound" {
		t.Fatalf("to the line, paired as nobody, no extension: %x", plain)
	}
	if told[0]&0x10 == 0 || binary.BigEndian.Uint32(told[8:12]) != voiceSSRC(DerivedID("a").String()) {
		t.Fatalf("to the ear, an extension under the mouth's SSRC: %x", told)
	}
	words := int(binary.BigEndian.Uint16(told[14:16]))
	if binary.BigEndian.Uint16(told[12:14]) != 0x1000 || told[16] != cnameID || string(told[18:18+int(told[17])]) != as {
		t.Fatalf("the extension: %x", told[12:])
	}
	if string(told[16+4*words:]) != "sound" {
		t.Fatalf("the sound after it as it was: %x", told)
	}
}

// Its own voice is its own by either name hearing may call it: its SSRC, or
// what it was paired as.
func TestOwnVoice(t *testing.T) {
	t.Parallel()
	rdb := testRedis(t)
	sp := (&fakeSpeaking{rdb: rdb}).server()
	defer sp.Close()
	a := startBody(t, rdb, Config{Name: "a", SpeakingURL: sp.URL + "/", Voice: "piper_lessac"})
	if _, err := a.body.Pair(context.Background(), "b", "127.0.0.1:9", "", "urn:body:a:"); err != nil {
		t.Fatal(err)
	}
	for source, own := range map[string]bool{a.body.mouthSource(): true, "urn:body:a:": true, "urn:body:b:": false, "0000a11c": false, "": false} {
		if a.body.ownVoice(source) != own {
			t.Fatalf("%q own: %v", source, !own)
		}
	}
}
