package imagesync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"nodehive/agent/internal/config"
)

func sha(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Range-aware test server recording whether a Range request arrived.
func server(t *testing.T, content []byte, sawRange *bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rng := r.Header.Get("Range"); rng != "" {
			*sawRange = true
			var off int
			if _, err := strconvAtoiRange(rng, &off); err != nil {
				http.Error(w, "bad range", 416)
				return
			}
			w.WriteHeader(http.StatusPartialContent)
			w.Write(content[off:]) //nolint:errcheck
			return
		}
		w.Write(content) //nolint:errcheck
	}))
}

func strconvAtoiRange(rng string, off *int) (int, error) {
	s := strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-")
	v, err := strconv.Atoi(s)
	*off = v
	return v, err
}

func TestHappyDownloadVerifyRename(t *testing.T) {
	content := []byte("golden image bytes")
	var sawRange bool
	srv := server(t, content, &sawRange)
	defer srv.Close()
	s := &Syncer{Dir: t.TempDir()}
	spec := config.ImageSpec{Filename: "g-v1.qcow2", SHA256: sha(content), URL: srv.URL}
	if err := s.Sync(context.Background(), []config.ImageSpec{spec}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(s.Dir, "g-v1.qcow2"))
	if err != nil || string(got) != string(content) {
		t.Fatalf("final file wrong: %v %q", err, got)
	}
	if ok := s.OK(); len(ok) != 1 || ok[0] != "g-v1.qcow2" {
		t.Fatalf("OK(): %v", ok)
	}
	if !s.IsOK("g-v1.qcow2") {
		t.Fatal("IsOK false after sync")
	}
}

// TestImageWorldReadable guards the unprivileged-QEMU fix: the golden image is
// the read-only backing file and must be 0644 (libvirt-qemu reads it directly
// because chattr +i prevents libvirt from chowning it). POSIX-only.
func TestImageWorldReadable(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("POSIX permissions only")
	}
	content := []byte("golden image bytes")
	var sawRange bool
	srv := server(t, content, &sawRange)
	defer srv.Close()
	s := &Syncer{Dir: t.TempDir()}
	spec := config.ImageSpec{Filename: "g-v1.qcow2", SHA256: sha(content), URL: srv.URL}
	if err := s.Sync(context.Background(), []config.ImageSpec{spec}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(s.Dir, "g-v1.qcow2"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o644 {
		t.Fatalf("golden image must be 0644 (readable by unprivileged qemu), got %o", fi.Mode().Perm())
	}
}

func TestResumeFromPartial(t *testing.T) {
	content := []byte("0123456789abcdefghij")
	var sawRange bool
	srv := server(t, content, &sawRange)
	defer srv.Close()
	dir := t.TempDir()
	// Pre-write the first half as .partial.
	if err := os.WriteFile(filepath.Join(dir, "g-v1.qcow2.partial"), content[:10], 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Syncer{Dir: dir}
	spec := config.ImageSpec{Filename: "g-v1.qcow2", SHA256: sha(content), URL: srv.URL}
	if err := s.Sync(context.Background(), []config.ImageSpec{spec}); err != nil {
		t.Fatal(err)
	}
	if !sawRange {
		t.Fatal("resume must send a Range header (R-35)")
	}
	got, _ := os.ReadFile(filepath.Join(dir, "g-v1.qcow2"))
	if string(got) != string(content) {
		t.Fatalf("resumed file corrupt: %q", got)
	}
}

func TestCorruptRejectedPreRename(t *testing.T) {
	content := []byte("real content")
	var sawRange bool
	srv := server(t, content, &sawRange)
	defer srv.Close()
	s := &Syncer{Dir: t.TempDir()}
	spec := config.ImageSpec{Filename: "g-v1.qcow2", SHA256: sha([]byte("different")), URL: srv.URL}
	if err := s.Sync(context.Background(), []config.ImageSpec{spec}); err == nil {
		t.Fatal("hash mismatch must fail")
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "g-v1.qcow2")); !os.IsNotExist(err) {
		t.Fatal("corrupt file must never reach the final name")
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "g-v1.qcow2.partial")); !os.IsNotExist(err) {
		t.Fatal("corrupt .partial must be removed")
	}
}

func TestStalePartialGC(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "old.qcow2.partial")
	if err := os.WriteFile(stale, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	s := &Syncer{Dir: dir}
	_ = s.Sync(context.Background(), nil)
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal(">24h .partial must be GC'd (R-35)")
	}
}

func TestSafeDeleteRefusesReferenced(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "g-v1.qcow2")
	if err := os.WriteFile(img, []byte("golden"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Syncer{
		Dir:          dir,
		ListOverlays: func() ([]string, error) { return []string{"/vm/disk.qcow2"}, nil },
		BackingChain: func(ctx context.Context, ov string) ([]string, error) {
			return []string{"/vm/disk.qcow2", img}, nil
		},
	}
	if err := s.SafeDelete(context.Background(), "g-v1.qcow2"); err == nil {
		t.Fatal("delete of a referenced image must be refused")
	}
	s.BackingChain = func(ctx context.Context, ov string) ([]string, error) {
		return []string{"/vm/disk.qcow2", "/images/other.qcow2"}, nil
	}
	if err := s.SafeDelete(context.Background(), "g-v1.qcow2"); err != nil {
		t.Fatalf("unreferenced delete must pass: %v", err)
	}
}
