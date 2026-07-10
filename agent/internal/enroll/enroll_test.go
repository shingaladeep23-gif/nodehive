package enroll

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// FileStore round-trip: Save then Load returns the same identity+token; the
// file layout (identity.json + agent.token, 0600) is the pre-seam contract.
func TestFileStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := FileStore{Dir: dir}

	if _, _, ok, err := s.Load(); err != nil || ok {
		t.Fatalf("empty store must be ok=false, err=nil; got ok=%v err=%v", ok, err)
	}

	id := Identity{HostID: "h-1", HeartbeatIntervalS: 15, PortBlockStart: 20000, PortBlockSize: 1000}
	if err := s.Save(id, "nh_host_secret"); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, tok, ok, err := s.Load()
	if err != nil || !ok {
		t.Fatalf("load: ok=%v err=%v", ok, err)
	}
	if got != id || tok != "nh_host_secret" {
		t.Fatalf("round-trip mismatch: %+v %q", got, tok)
	}
	if runtime.GOOS != "windows" { // 0600 is meaningless on Windows FS
		fi, err := os.Stat(filepath.Join(dir, "agent.token"))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("agent.token must be 0600: %v %v", fi.Mode(), err)
		}
	}
}

// Token is written before identity (identity.json is the commit point): a
// store with a token but no identity must read as "never enrolled".
func TestIdentityIsCommitPoint(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agent.token"), []byte("tok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := (FileStore{Dir: dir}).Load(); err != nil || ok {
		t.Fatalf("token-only store must be ok=false, err=nil; got ok=%v err=%v", ok, err)
	}
}
