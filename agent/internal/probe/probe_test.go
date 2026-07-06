package probe

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

// TestFingerprintsFromKeyscan guards the R-28 fix: parse ssh-keyscan output into
// OpenSSH SHA256 fingerprints, skipping comments/blanks and deduplicating. The
// original bug passed the keys as a positional arg to `ssh-keygen -lf /dev/stdin`
// (never fed via stdin), so fingerprints were always empty. Openssh-equivalence
// of the algorithm is additionally cross-checked against `ssh-keygen` on-box.
func TestFingerprintsFromKeyscan(t *testing.T) {
	edBlob := []byte("fake-ed25519-key-blob-deterministic")
	rsaBlob := []byte("fake-rsa-key-blob-deterministic")
	ed := base64.StdEncoding.EncodeToString(edBlob)
	rsa := base64.StdEncoding.EncodeToString(rsaBlob)

	out := strings.Join([]string{
		"# 192.168.122.100:22 SSH-2.0-OpenSSH_9.6p1",
		"192.168.122.100 ssh-ed25519 " + ed,
		"192.168.122.100 ssh-rsa " + rsa,
		"192.168.122.100 ssh-ed25519 " + ed, // duplicate -> collapsed
		"",                                  // blank
	}, "\n")

	fps := FingerprintsFromKeyscan(out)
	if len(fps) != 2 {
		t.Fatalf("want 2 unique fingerprints (dup collapsed, comment skipped), got %d: %v", len(fps), fps)
	}
	for _, fp := range fps {
		if !strings.HasPrefix(fp, "SHA256:") {
			t.Errorf("not a SHA256 fingerprint: %q", fp)
		}
		if strings.Contains(fp, "=") {
			t.Errorf("OpenSSH uses unpadded base64: %q", fp)
		}
	}
	// Exact OpenSSH algorithm: SHA256 of the raw key blob, base64 raw-std.
	sum := sha256.Sum256(edBlob)
	want := "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
	if fps[0] != want {
		t.Fatalf("ed25519 fingerprint: got %s want %s", fps[0], want)
	}
}

func TestFingerprintsFromKeyscanEmpty(t *testing.T) {
	if fps := FingerprintsFromKeyscan(""); len(fps) != 0 {
		t.Fatalf("empty keyscan must yield no fingerprints, got %v", fps)
	}
	if fps := FingerprintsFromKeyscan("# only a comment\n\n"); len(fps) != 0 {
		t.Fatalf("comment/blank-only must yield no fingerprints, got %v", fps)
	}
	if fps := FingerprintsFromKeyscan("host ssh-ed25519 !!!not-base64!!!"); len(fps) != 0 {
		t.Fatalf("undecodable blob must be skipped, got %v", fps)
	}
}
