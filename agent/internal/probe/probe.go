// Package probe implements readiness: TCP `SSH-2.0` banner at the RESERVED
// vm_ip:22 (locked — never "domain started"), with the R-23 domifaddr
// cross-check, plus ssh-keyscan fingerprints.
package probe

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"time"

	"nodehive/agent/internal/run"
)

type DomIfAddrFunc func(ctx context.Context, domain string) (string, error)

type Prober struct {
	Run       run.Runner
	DomIfAddr DomIfAddrFunc
	// Dial seam for tests; nil = net.Dialer.
	Dial func(ctx context.Context, addr string) (net.Conn, error)
	// Interval between attempts (default 5 s).
	Interval time.Duration
}

func (p *Prober) dial(ctx context.Context, addr string) (net.Conn, error) {
	if p.Dial != nil {
		return p.Dial(ctx, addr)
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr)
}

// WaitSSHReady polls vm_ip:22 for the SSH-2.0 banner until deadline. It
// hard-fails on a `virsh domifaddr` mismatch vs the reserved IP (R-23) —
// an address the host didn't reserve is a spoof signal, not a retry case.
func (p *Prober) WaitSSHReady(ctx context.Context, domain, vmIP string, deadline time.Duration) error {
	interval := p.Interval
	if interval == 0 {
		interval = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	for {
		if p.DomIfAddr != nil {
			got, err := p.DomIfAddr(ctx, domain)
			if err == nil && got != "" && got != vmIP {
				return fmt.Errorf("domifaddr mismatch: reserved %s, domain reports %s (R-23)", vmIP, got)
			}
		}
		if err := p.bannerOnce(ctx, vmIP); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("ssh-not-ready: no SSH-2.0 banner at %s:22 within %s", vmIP, deadline)
		case <-time.After(interval):
		}
	}
}

func (p *Prober) bannerOnce(ctx context.Context, vmIP string) error {
	dctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	conn, err := p.dial(dctx, net.JoinHostPort(vmIP, "22"))
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck
	_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))
	buf := make([]byte, 7)
	if _, err := readFull(conn, buf); err != nil {
		return err
	}
	if string(buf) != "SSH-2.0" {
		return fmt.Errorf("not an SSH banner: %q", buf)
	}
	return nil
}

func readFull(c net.Conn, buf []byte) (int, error) {
	n := 0
	for n < len(buf) {
		m, err := c.Read(buf[n:])
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// Keyscan returns SHA256 host-key fingerprints (non-fatal if empty — R-28's
// degraded path is a control-plane copy decision, not an agent failure).
func (p *Prober) Keyscan(ctx context.Context, vmIP string) []string {
	if p.Run == nil {
		return nil
	}
	out, _, err := p.Run(ctx, "ssh-keyscan", vmIP)
	if err != nil || strings.TrimSpace(out) == "" {
		return nil
	}
	return FingerprintsFromKeyscan(out)
}

// FingerprintsFromKeyscan parses `ssh-keyscan` output into OpenSSH SHA256
// fingerprints (`SHA256:<base64(sha256(key blob))>`, no padding) — computed in
// Go so there is no dependency on feeding `ssh-keygen` via stdin (the original
// bug: ssh-keygen -lf /dev/stdin was never given the keys, so R-28 fingerprints
// were always empty). Deduplicated, comment/blank lines skipped.
func FingerprintsFromKeyscan(out string) []string {
	var result []string
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line) // <host> <keytype> <base64-blob>
		if len(fields) < 3 {
			continue
		}
		blob, err := base64.StdEncoding.DecodeString(fields[2])
		if err != nil {
			continue
		}
		sum := sha256.Sum256(blob)
		fp := "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
		if !seen[fp] {
			seen[fp] = true
			result = append(result, fp)
		}
	}
	return result
}
