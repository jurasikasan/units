// Package mail sends a notifier message as a plain-text mail: the first line
// is the subject, the whole text the body.
package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// Config is where mail goes and how it is handed over. User empty means no
// AUTH; with a User the password goes only over TLS (net/smtp refuses
// otherwise, localhost excepted).
type Config struct {
	Host     string
	Port     string
	User     string
	Password string
	From     string
	To       []string
}

type Client struct {
	cfg     Config
	timeout time.Duration
	now     func() time.Time
}

func New(cfg Config) *Client {
	return &Client{cfg: cfg, timeout: 30 * time.Second, now: time.Now}
}

// Send hands the message to the SMTP server. Port 465 is TLS from the first
// byte; on any other port STARTTLS is used when the server offers it. Errors
// name the step and the server's answer, never the password.
func (c *Client) Send(ctx context.Context, text string) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	addr := net.JoinHostPort(c.cfg.Host, c.cfg.Port)
	tlsConfig := &tls.Config{ServerName: c.cfg.Host, MinVersion: tls.VersionTLS12}

	var conn net.Conn
	var err error
	if c.cfg.Port == "465" {
		conn, err = (&tls.Dialer{Config: tlsConfig}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("connect %s: %w", addr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	sc, err := smtp.NewClient(conn, c.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp greeting: %w", err)
	}
	defer func() { _ = sc.Close() }()

	if ok, _ := sc.Extension("STARTTLS"); ok && c.cfg.Port != "465" {
		if err := sc.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("starttls: %w", err)
		}
	}
	if c.cfg.User != "" {
		if err := sc.Auth(smtp.PlainAuth("", c.cfg.User, c.cfg.Password, c.cfg.Host)); err != nil {
			return fmt.Errorf("auth as %s: %w", c.cfg.User, err)
		}
	}
	if err := sc.Mail(c.cfg.From); err != nil {
		return fmt.Errorf("mail from: %w", err)
	}
	for _, to := range c.cfg.To {
		if err := sc.Rcpt(to); err != nil {
			return fmt.Errorf("rcpt to %s: %w", to, err)
		}
	}
	w, err := sc.Data()
	if err != nil {
		return fmt.Errorf("data: %w", err)
	}
	if _, err := w.Write(c.message(text)); err != nil {
		return fmt.Errorf("write message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("message refused: %w", err)
	}
	return sc.Quit()
}

func (c *Client) message(text string) []byte {
	subject, _, _ := strings.Cut(text, "\n")

	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\n", c.cfg.From)
	fmt.Fprintf(&b, "To: %s\r\n", strings.Join(c.cfg.To, ", "))
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", strings.TrimSpace(subject)))
	fmt.Fprintf(&b, "Date: %s\r\n", c.now().Format(time.RFC1123Z))
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")

	qp := quotedprintable.NewWriter(&b)
	_, _ = qp.Write([]byte(strings.ReplaceAll(text, "\n", "\r\n")))
	_ = qp.Close()
	b.WriteString("\r\n")
	return b.Bytes()
}
