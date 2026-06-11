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
}

// LogMailer appends outbound mail to a file (and stderr) — the TE-0 artifact seam.
type LogMailer struct {
	Path string
	mu   sync.Mutex
}

func (m *LogMailer) SendVerification(_ context.Context, email, link string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	line := fmt.Sprintf("MAIL verification to=%s link=%s\n", email, link)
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

// Capture stores sent mail in memory for tests.
type Capture struct {
	mu    sync.Mutex
	Sent  []string // links
	Addrs []string
}

func (c *Capture) SendVerification(_ context.Context, email, link string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Sent = append(c.Sent, link)
	c.Addrs = append(c.Addrs, email)
	return nil
}

func (c *Capture) LastLink() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.Sent) == 0 {
		return ""
	}
	return c.Sent[len(c.Sent)-1]
}
