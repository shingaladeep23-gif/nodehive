// Package imagesync downloads golden images with the R-35 resume contract:
// `<filename>.partial` + HTTP Range resume -> fsync -> sha256 vs config ->
// atomic rename -> chattr +i. Stale .partial > 24 h GC'd. Never deletes an
// image any overlay's backing chain still references.
package imagesync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nodehive/agent/internal/config"
)

type Syncer struct {
	Dir        string
	HTTPClient *http.Client
	// Chattr seam for `chattr +i` (no-op default on non-Linux dev boxes).
	Chattr func(path string) error
	// BackingChain seam (`qemu-img info --backing-chain` on an overlay).
	BackingChain func(ctx context.Context, overlayPath string) ([]string, error)
	// ListOverlays returns overlay disk paths to scan for SafeDelete.
	ListOverlays func() ([]string, error)
	Now          func() time.Time

	mu       sync.Mutex
	verified map[string]string // filename -> sha256 verified present
}

func (s *Syncer) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Syncer) client() *http.Client {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	return http.DefaultClient
}

// Sync brings every spec'd image to verified-present. Per-image failures are
// joined; other images proceed.
func (s *Syncer) Sync(ctx context.Context, specs []config.ImageSpec) error {
	s.gcStalePartials()
	var errs []error
	for _, spec := range specs {
		if err := s.syncOne(ctx, spec); err != nil {
			errs = append(errs, fmt.Errorf("imagesync %s: %w", spec.Filename, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Syncer) syncOne(ctx context.Context, spec config.ImageSpec) error {
	final := filepath.Join(s.Dir, spec.Filename)
	want := strings.ToLower(spec.SHA256)

	s.mu.Lock()
	cached := s.verified != nil && s.verified[spec.Filename] == want
	s.mu.Unlock()
	if cached {
		if _, err := os.Stat(final); err == nil {
			return nil
		}
	}
	if _, err := os.Stat(final); err == nil {
		sum, err := fileSHA256(final)
		if err != nil {
			return err
		}
		if sum == want {
			s.markVerified(spec.Filename, want)
			return nil
		}
		// Present but wrong hash: a superseded config entry. Never overwrite
		// silently — surface it; founder/imagesync rollout flow resolves.
		return fmt.Errorf("present file hash %s != configured %s", sum, want)
	}

	partial := final + ".partial"
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	var offset int64
	if fi, err := os.Stat(partial); err == nil {
		offset = fi.Size()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec.URL, nil)
	if err != nil {
		return err
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := s.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck
	switch resp.StatusCode {
	case http.StatusPartialContent:
		// resume accepted
	case http.StatusOK:
		offset = 0 // server ignored Range: restart
	default:
		return fmt.Errorf("download: status %d", resp.StatusCode)
	}
	// 0644: the golden image is the read-only backing file; unprivileged
	// libvirt-qemu (H2) must read it directly because chattr +i prevents
	// libvirt from chowning it.
	f, err := os.OpenFile(partial, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		f.Close() //nolint:errcheck
		return err
	}
	if offset == 0 {
		if err := f.Truncate(0); err != nil {
			f.Close() //nolint:errcheck
			return err
		}
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close() //nolint:errcheck
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close() //nolint:errcheck
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	sum, err := fileSHA256(partial)
	if err != nil {
		return err
	}
	if sum != want {
		_ = os.Remove(partial) // corrupted: rejected pre-rename
		return fmt.Errorf("sha256 mismatch: got %s want %s (partial removed)", sum, want)
	}
	if err := os.Rename(partial, final); err != nil {
		return err
	}
	// Ensure world-readable before making immutable (umask may have stripped bits).
	if err := os.Chmod(final, 0o644); err != nil {
		return fmt.Errorf("chmod 0644: %w", err)
	}
	if s.Chattr != nil {
		if err := s.Chattr(final); err != nil {
			return fmt.Errorf("chattr +i: %w", err)
		}
	}
	s.markVerified(spec.Filename, want)
	return nil
}

func (s *Syncer) markVerified(filename, sha string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.verified == nil {
		s.verified = map[string]string{}
	}
	s.verified[filename] = sha
}

// OK feeds the heartbeat images_ok[]: filenames verified present by the last
// Sync (cached — never re-hashes a 30 GB file per 15 s heartbeat).
func (s *Syncer) OK() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.verified))
	for name := range s.verified {
		if _, err := os.Stat(filepath.Join(s.Dir, name)); err == nil {
			out = append(out, name)
		}
	}
	return out
}

// IsOK reports one filename (pipeline precondition seam).
func (s *Syncer) IsOK(filename string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.verified == nil || s.verified[filename] == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(s.Dir, filename))
	return err == nil
}

// Path maps a filename to its on-disk location.
func (s *Syncer) Path(filename string) string { return filepath.Join(s.Dir, filename) }

// SafeDelete refuses to delete an image referenced by any overlay backing
// chain (`qemu-img info --backing-chain`).
func (s *Syncer) SafeDelete(ctx context.Context, filename string) error {
	target := filepath.Join(s.Dir, filename)
	if s.ListOverlays != nil && s.BackingChain != nil {
		overlays, err := s.ListOverlays()
		if err != nil {
			return fmt.Errorf("imagesync: list overlays: %w", err)
		}
		for _, ov := range overlays {
			chain, err := s.BackingChain(ctx, ov)
			if err != nil {
				return fmt.Errorf("imagesync: backing chain %s: %w", ov, err)
			}
			for _, ref := range chain {
				if filepath.Clean(ref) == filepath.Clean(target) || filepath.Base(ref) == filename {
					return fmt.Errorf("imagesync: %s is referenced by overlay %s — refusing delete", filename, ov)
				}
			}
		}
	}
	s.mu.Lock()
	delete(s.verified, filename)
	s.mu.Unlock()
	return os.Remove(target)
}

func (s *Syncer) gcStalePartials() {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return
	}
	cutoff := s.now().Add(-24 * time.Hour)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".partial") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		if fi.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(s.Dir, e.Name()))
		}
	}
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
