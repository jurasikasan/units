package mail

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSMTP is just enough of a server: EHLO with AUTH PLAIN, AUTH, MAIL,
// RCPT, DATA, QUIT. refuseAuth answers AUTH with 535.
type fakeSMTP struct {
	refuseAuth bool

	mu    sync.Mutex
	auth  string
	from  string
	rcpts []string
	data  string
}

func (f *fakeSMTP) start(t *testing.T) (host, port string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(conn)
		}
	}()
	host, port, _ = net.SplitHostPort(ln.Addr().String())
	return host, port
}

func (f *fakeSMTP) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	say := func(s string) { _, _ = io.WriteString(conn, s+"\r\n") }
	say("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		f.mu.Lock()
		switch verb {
		case "EHLO":
			say("250-fake")
			say("250 AUTH PLAIN")
		case "AUTH":
			parts := strings.Fields(line)
			if len(parts) == 3 {
				raw, _ := base64.StdEncoding.DecodeString(parts[2])
				f.auth = string(raw)
			}
			if f.refuseAuth {
				say("535 5.7.8 authentication credentials invalid")
			} else {
				say("235 ok")
			}
		case "MAIL":
			f.from = line
			say("250 ok")
		case "RCPT":
			f.rcpts = append(f.rcpts, line)
			say("250 ok")
		case "DATA":
			say("354 go on")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					f.mu.Unlock()
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			f.data = b.String()
			say("250 queued")
		case "QUIT":
			say("221 bye")
			f.mu.Unlock()
			return
		default:
			say("250 ok")
		}
		f.mu.Unlock()
	}
}

func TestSendDeliversTheTextWithItsFirstLineAsTheSubject(t *testing.T) {
	srv := &fakeSMTP{}
	host, port := srv.start(t)
	c := New(Config{Host: host, Port: port, User: "alerts", Password: "s3cret",
		From: "notifier@example.org", To: []string{"ops@example.org", "me@example.org"}})

	text := "home 🔴 router / health\nanswers 503"
	require.NoError(t, c.Send(context.Background(), text))

	srv.mu.Lock()
	defer srv.mu.Unlock()
	assert.Equal(t, "\x00alerts\x00s3cret", srv.auth)
	assert.Contains(t, srv.from, "<notifier@example.org>")
	assert.Len(t, srv.rcpts, 2)

	msg, err := mail.ReadMessage(strings.NewReader(srv.data))
	require.NoError(t, err)
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	require.NoError(t, err)
	assert.Equal(t, "home 🔴 router / health", subject)
	assert.Equal(t, "ops@example.org, me@example.org", msg.Header.Get("To"))
	assert.Contains(t, msg.Header.Get("Content-Type"), "text/plain")

	body, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	require.NoError(t, err)
	assert.Equal(t, "home 🔴 router / health\r\nanswers 503\r\n", string(body))
}

func TestSendWithoutUserDoesNotAuthenticate(t *testing.T) {
	srv := &fakeSMTP{}
	host, port := srv.start(t)
	c := New(Config{Host: host, Port: port, From: "n@example.org", To: []string{"o@example.org"}})

	require.NoError(t, c.Send(context.Background(), "one line"))
	srv.mu.Lock()
	defer srv.mu.Unlock()
	assert.Empty(t, srv.auth)
	assert.NotEmpty(t, srv.data)
}

func TestRefusedAuthIsAnErrorWithoutThePassword(t *testing.T) {
	srv := &fakeSMTP{refuseAuth: true}
	host, port := srv.start(t)
	c := New(Config{Host: host, Port: port, User: "alerts", Password: "s3cret",
		From: "n@example.org", To: []string{"o@example.org"}})

	err := c.Send(context.Background(), "x")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "535")
	assert.NotContains(t, err.Error(), "s3cret")
}

func TestUnreachableServerIsAnErrorWithoutThePassword(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	_ = ln.Close()

	c := New(Config{Host: host, Port: port, User: "alerts", Password: "s3cret",
		From: "n@example.org", To: []string{"o@example.org"}})
	c.timeout = 2 * time.Second
	err = c.Send(context.Background(), "x")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "s3cret")
}
