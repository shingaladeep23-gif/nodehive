package mailer

import (
	"context"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// SMTPMailer is the production sender (B4) behind the Mailer interface. It targets
// the Amazon SES SMTP relay (email-smtp.<region>.amazonaws.com:587, STARTTLS, SMTP
// credentials) via stdlib net/smtp — no AWS SDK, consistent with the design's
// "SMTP relay" intent (R-01) and the minimal-dependency tree.
type SMTPMailer struct {
	Addr     string // host:port, e.g. email-smtp.eu-central-1.amazonaws.com:587
	Username string // SES SMTP username
	Password string // SES SMTP password
	From     string // verified sender, e.g. "NodeHive <no-reply@nodehive.io>"
	AlertTo  string // founder alert recipient

	// send is the test seam; defaults to smtp.SendMail (which does EHLO ->
	// STARTTLS -> AUTH on 587). now is for a deterministic Date header.
	send func(addr string, a smtp.Auth, from string, to []string, msg []byte) error
	now  func() time.Time
}

func (m *SMTPMailer) sendFn() func(string, smtp.Auth, string, []string, []byte) error {
	if m.send != nil {
		return m.send
	}
	return smtp.SendMail
}

func (m *SMTPMailer) clock() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

// host returns the bare host (TLS ServerName + AUTH identity) from Addr.
func (m *SMTPMailer) host() string {
	if h, _, err := net.SplitHostPort(m.Addr); err == nil {
		return h
	}
	return m.Addr
}

// fromAddr extracts the bare envelope sender from a possibly display-named From.
func (m *SMTPMailer) fromAddr() string {
	if i := strings.LastIndex(m.From, "<"); i >= 0 {
		if j := strings.Index(m.From[i:], ">"); j >= 0 {
			return m.From[i+1 : i+j]
		}
	}
	return m.From
}

func (m *SMTPMailer) deliver(to, subject, body string) error {
	msg := buildMessage(m.From, to, subject, body, m.clock())
	auth := smtp.PlainAuth("", m.Username, m.Password, m.host())
	return m.sendFn()(m.Addr, auth, m.fromAddr(), []string{to}, msg)
}

func (m *SMTPMailer) SendVerification(_ context.Context, email, link string) error {
	body := fmt.Sprintf("Welcome to NodeHive.\n\nVerify your email address:\n%s\n\n"+
		"This link expires in 24 hours.\n\nQuestions? hello@nodehive.io\n", link)
	return m.deliver(email, "Verify your NodeHive email", body)
}

func (m *SMTPMailer) SendAlert(_ context.Context, subject, body string) error {
	return m.deliver(m.AlertTo, subject, body+"\n")
}

func (m *SMTPMailer) SendResumeNotice(_ context.Context, email, instanceName string) error {
	body := fmt.Sprintf("Your instance %q lost its host machine.\n\n"+
		"We are re-placing it on a compatible host. If you configured checkpoints\n"+
		"(nodehive-checkpoint), you can restore your data from the last checkpoint\n"+
		"after unlocking your data volume; work since that checkpoint is not\n"+
		"recoverable. The new VM has new SSH host key fingerprints - verify them in\n"+
		"the dashboard before connecting.\n\nQuestions? hello@nodehive.io\n", instanceName)
	return m.deliver(email, "Your NodeHive instance is being resumed", body)
}

// buildMessage composes a minimal RFC 5322 message with CRLF line endings.
// Subject is sanitized to prevent header injection (alert subjects embed host IDs).
func buildMessage(from, to, subject, body string, now time.Time) []byte {
	var b strings.Builder
	b.WriteString("From: " + sanitizeHeader(from) + "\r\n")
	b.WriteString("To: " + sanitizeHeader(to) + "\r\n")
	b.WriteString("Subject: " + sanitizeHeader(subject) + "\r\n")
	b.WriteString("Date: " + now.Format(time.RFC1123Z) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("\r\n")
	b.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))
	return []byte(b.String())
}

func sanitizeHeader(s string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(s)
}
