// Package mailer is the SES seam (R-01). Production gets an SES implementation
// (B4-gated); dev/CI use LogMailer so TE-0 has an inspectable artifact —
// the sanctioned Sprint-1 stand-in for verification mail (EXECUTION_CONTEXT B-3).
package mailer

import (
	"context"
	"fmt"
	"os"
	"sync"
)

type Mailer interface {
	SendVerification(ctx context.Context, email, link string) error
	// SendAlert is the founder-alert seam (R-16 R3 / R-36) used by the alerter.
	SendAlert(ctx context.Context, subject, body string) error
	// SendResumeNotice tells a renter their instance is being resumed on another
	// host after a host loss (Track S #4). Honest copy: resume is from the last
	// checkpoint, host key fingerprints will change.
	SendResumeNotice(ctx context.Context, email, instanceName string) error
}

// LogMailer appends outbound mail to a file (and stderr) — the TE-0 artifact seam.
type LogMailer struct {
	Path string
	mu   sync.Mutex
}

func (m *LogMailer) write(line string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Path != "" {
		f, err := os.OpenFile(m.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		defer f.Close()
		if _, err := f.WriteString(line); err != nil {
			return err
		}
	}
	fmt.Fprint(os.Stderr, line)
	return nil
}

func (m *LogMailer) SendVerification(_ context.Context, email, link string) error {
	return m.write(fmt.Sprintf("MAIL verification to=%s link=%s\n", email, link))
}

func (m *LogMailer) SendAlert(_ context.Context, subject, body string) error {
	return m.write(fmt.Sprintf("MAIL alert subject=%q body=%q\n", subject, body))
}

func (m *LogMailer) SendResumeNotice(_ context.Context, email, instanceName string) error {
	return m.write(fmt.Sprintf("MAIL resume-notice to=%s instance=%s\n", email, instanceName))
}

// Capture stores sent mail in memory for tests.
type Capture struct {
	mu            sync.Mutex
	Sent          []string // verification links
	Addrs         []string
	Alerts        []string // alert subjects
	AlertBodies   []string
	ResumeNotices []string // "email instance" pairs
}

func (c *Capture) SendVerification(_ context.Context, email, link string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Sent = append(c.Sent, link)
	c.Addrs = append(c.Addrs, email)
	return nil
}

func (c *Capture) SendAlert(_ context.Context, subject, body string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Alerts = append(c.Alerts, subject)
	c.AlertBodies = append(c.AlertBodies, body)
	return nil
}

func (c *Capture) SendResumeNotice(_ context.Context, email, instanceName string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ResumeNotices = append(c.ResumeNotices, email+" "+instanceName)
	return nil
}

// ResumeNoticeCount returns how many resume notices were captured (test helper).
func (c *Capture) ResumeNoticeCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.ResumeNotices)
}

// AlertCount returns how many alerts were captured (test helper).
func (c *Capture) AlertCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.Alerts)
}

func (c *Capture) LastLink() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.Sent) == 0 {
		return ""
	}
	return c.Sent[len(c.Sent)-1]
}
