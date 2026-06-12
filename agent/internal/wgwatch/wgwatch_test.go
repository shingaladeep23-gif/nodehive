package wgwatch

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

type fakeWG struct {
	handshakeUnix int64
	bounces       int
}

func (f *fakeWG) run(ctx context.Context, name string, args ...string) (string, string, error) {
	cmd := name + " " + strings.Join(args, " ")
	switch {
	case strings.HasPrefix(cmd, "wg show"):
		return fmt.Sprintf("pubkeyabc\t%d", f.handshakeUnix), "", nil
	case strings.HasPrefix(cmd, "wg-quick down"), strings.HasPrefix(cmd, "wg-quick up"):
		f.bounces++
		return "", "", nil
	}
	return "", "", fmt.Errorf("unexpected: %s", cmd)
}

// Stall ⇒ exactly ONE bounce (down+up pair), re-armed only after recovery.
func TestStallSingleBounce(t *testing.T) {
	now := time.Unix(10_000, 0)
	f := &fakeWG{handshakeUnix: now.Unix() - 300} // age 300 s > 180
	w := New(f.run, "wg0")
	w.Now = func() time.Time { return now }

	ctx := context.Background()
	w.Tick(ctx)
	w.Tick(ctx)
	w.Tick(ctx)
	if f.bounces != 2 { // one bounce = one down + one up
		t.Fatalf("want exactly one bounce (2 wg-quick calls), got %d calls", f.bounces)
	}
	if w.AgeSeconds() != 300 {
		t.Fatalf("age export wrong: %d", w.AgeSeconds())
	}

	// Recovery re-arms; a second stall bounces once more.
	f.handshakeUnix = now.Unix() - 10
	w.Tick(ctx)
	if w.AgeSeconds() != 10 {
		t.Fatalf("age after recovery: %d", w.AgeSeconds())
	}
	f.handshakeUnix = now.Unix() - 500
	w.Tick(ctx)
	w.Tick(ctx)
	if f.bounces != 4 {
		t.Fatalf("second stall must bounce exactly once more: %d calls", f.bounces)
	}
}

// Never-handshaked reports a huge age (honest signal), not zero.
func TestNeverHandshaked(t *testing.T) {
	f := &fakeWG{handshakeUnix: 0}
	w := New(f.run, "wg0")
	w.Tick(context.Background())
	if w.AgeSeconds() < 1<<19 {
		t.Fatalf("never-handshaked age must be effectively infinite: %d", w.AgeSeconds())
	}
}
