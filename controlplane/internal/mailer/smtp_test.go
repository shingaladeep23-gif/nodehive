package mailer

import (
	"context"
	"errors"
	"net/smtp"
	"strings"
	"testing"
	"time"
)

type captured struct {
	addr string
	from string
	to   []string
	msg  string
}

func capturingMailer() (*SMTPMailer, *captured) {
	c := &captured{}
	m := &SMTPMailer{
		Addr:     "email-smtp.eu-central-1.amazonaws.com:587",
		Username: "AKIAUSER", Password: "secret",
		From: "NodeHive <no-reply@nodehive.io>", AlertTo: "hello@nodehive.io",
		now: func() time.Time { return time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC) },
		send: func(addr string, _ smtp.Auth, from string, to []string, msg []byte) error {
			c.addr, c.from, c.to, c.msg = addr, from, to, string(msg)
			return nil
		},
	}
	return m, c
}

func TestSMTPVerificationMessage(t *testing.T) {
	m, c := capturingMailer()
	link := "https://api.nodehive.io/v1/auth/verify-email?token=abc123"
	if err := m.SendVerification(context.Background(), "user@example.com", link); err != nil {
		t.Fatal(err)
	}
	if c.addr != m.Addr {
		t.Fatalf("addr: %s", c.addr)
	}
	if c.from != "no-reply@nodehive.io" {
		t.Fatalf("envelope from must be the bare address: %s", c.from)
	}
	if len(c.to) != 1 || c.to[0] != "user@example.com" {
		t.Fatalf("to: %v", c.to)
	}
	for _, want := range []string{
		"From: NodeHive <no-reply@nodehive.io>\r\n",
		"To: user@example.com\r\n",
		"Subject: Verify your NodeHive email\r\n",
		"MIME-Version: 1.0\r\n",
		"Content-Type: text/plain; charset=UTF-8\r\n",
		"Date: ",
		link,
	} {
		if !strings.Contains(c.msg, want) {
			t.Errorf("message missing %q\n---\n%s", want, c.msg)
		}
	}
	// Headers/body separated by a blank CRLF line; CRLF endings throughout.
	if !strings.Contains(c.msg, "\r\n\r\n") {
		t.Error("missing header/body separator")
	}
	if strings.Contains(strings.ReplaceAll(c.msg, "\r\n", ""), "\n") {
		t.Error("bare LF found; message must use CRLF")
	}
}

func TestSMTPAlertTargetsAlertTo(t *testing.T) {
	m, c := capturingMailer()
	if err := m.SendAlert(context.Background(), "[nodehive] host.tunnel_down h1", "wg stale"); err != nil {
		t.Fatal(err)
	}
	if len(c.to) != 1 || c.to[0] != "hello@nodehive.io" {
		t.Fatalf("alert recipient: %v", c.to)
	}
	if !strings.Contains(c.msg, "Subject: [nodehive] host.tunnel_down h1\r\n") {
		t.Errorf("alert subject missing:\n%s", c.msg)
	}
	if !strings.Contains(c.msg, "wg stale") {
		t.Error("alert body missing")
	}
}

func TestSMTPHeaderInjectionBlocked(t *testing.T) {
	m, c := capturingMailer()
	// A subject carrying CRLF must not inject extra headers.
	if err := m.SendAlert(context.Background(), "evil\r\nBcc: attacker@x.test", "body"); err != nil {
		t.Fatal(err)
	}
	// The CRLF is stripped, so "Bcc:" survives only as inert subject text, never
	// as its own header line.
	if strings.Contains(c.msg, "\r\nBcc:") {
		t.Fatalf("header injection: Bcc became a header line:\n%s", c.msg)
	}
}

func TestSMTPSendErrorPropagates(t *testing.T) {
	m, _ := capturingMailer()
	boom := errors.New("smtp down")
	m.send = func(string, smtp.Auth, string, []string, []byte) error { return boom }
	if err := m.SendVerification(context.Background(), "u@e.test", "l"); !errors.Is(err, boom) {
		t.Fatalf("verification error must propagate: %v", err)
	}
	if err := m.SendAlert(context.Background(), "s", "b"); !errors.Is(err, boom) {
		t.Fatalf("alert error must propagate: %v", err)
	}
}

func TestSMTPHostStripsPort(t *testing.T) {
	m := &SMTPMailer{Addr: "email-smtp.eu-central-1.amazonaws.com:587"}
	if got := m.host(); got != "email-smtp.eu-central-1.amazonaws.com" {
		t.Fatalf("host(): %s", got)
	}
}

// The SMTPMailer satisfies the Mailer interface (compile-time guard).
var _ Mailer = (*SMTPMailer)(nil)
