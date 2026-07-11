// Package selfupdate is the Linux agent self-updater (Δ7 / 5.5) — the winupdate
// analogue. nodehived polls a signed release MANIFEST over outbound HTTPS
// (never the frozen /agent/* wire), verifies its ed25519 signature against a
// baked-in release public key, downloads the new binary, verifies its sha256
// AND that it executes and reports the manifest version, then shadow-swaps the
// running binary with a .bak for rollback. Off unless a manifest URL + pubkey
// are configured, so existing hosts are byte-identical.
package selfupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Manifest is the signed release descriptor served at the manifest URL.
type Manifest struct {
	Version string `json:"version"` // e.g. "v1.4.0"
	URL     string `json:"url"`     // https URL of the nodehived binary
	SHA256  string `json:"sha256"`  // hex sha256 of that binary
	Sig     string `json:"sig"`     // hex ed25519 signature of SignedMessage
}

// SignedMessage is the exact bytes the release key signs. Stable + order-fixed
// so the signer and verifier never disagree.
func SignedMessage(m Manifest) []byte {
	return []byte(m.Version + "\n" + m.URL + "\n" + m.SHA256)
}

// VerifyManifest parses raw JSON and checks the ed25519 signature. Returns the
// manifest only when the signature is valid for the given public key.
func VerifyManifest(raw []byte, pub ed25519.PublicKey) (Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, fmt.Errorf("manifest json: %w", err)
	}
	if m.Version == "" || m.URL == "" || len(m.SHA256) != 64 {
		return Manifest{}, fmt.Errorf("manifest missing version/url/sha256")
	}
	sig, err := hex.DecodeString(m.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return Manifest{}, fmt.Errorf("manifest signature malformed")
	}
	if !ed25519.Verify(pub, SignedMessage(m), sig) {
		return Manifest{}, fmt.Errorf("manifest signature INVALID — refusing update")
	}
	return m, nil
}

// Updater performs one update check. Zero HTTP/VerifyBinary use sane defaults.
type Updater struct {
	CurrentVersion string
	ManifestURL    string
	PubKey         ed25519.PublicKey
	BinPath        string // path of the running binary to replace
	HTTP           *http.Client
	// VerifyBinary confirms a freshly downloaded binary runs and reports the
	// expected version (guards a corrupt/mismatched-but-hash-matching build).
	// Default: exec `path --version` and require it to contain wantVersion.
	VerifyBinary func(path, wantVersion string) error
}

func (u *Updater) httpc() *http.Client {
	if u.HTTP != nil {
		return u.HTTP
	}
	return http.DefaultClient
}

func (u *Updater) verifyBin() func(string, string) error {
	if u.VerifyBinary != nil {
		return u.VerifyBinary
	}
	return execVersionCheck
}

// Check runs one poll. Returns updated=true after a successful shadow-swap, at
// which point the caller should exit so systemd restarts into the new binary.
// Any failure leaves the running binary untouched.
func (u *Updater) Check(ctx context.Context) (bool, error) {
	if u.ManifestURL == "" || len(u.PubKey) == 0 {
		return false, nil // feature off
	}
	raw, err := u.get(ctx, u.ManifestURL)
	if err != nil {
		return false, err
	}
	m, err := VerifyManifest(raw, u.PubKey)
	if err != nil {
		return false, err
	}
	if m.Version == u.CurrentVersion {
		return false, nil // already current
	}

	bin, err := u.get(ctx, m.URL)
	if err != nil {
		return false, err
	}
	sum := sha256.Sum256(bin)
	if hex.EncodeToString(sum[:]) != strings.ToLower(m.SHA256) {
		return false, fmt.Errorf("downloaded binary sha256 mismatch — refusing update")
	}

	// Stage next to the target so the rename is atomic (same filesystem).
	dir := filepath.Dir(u.BinPath)
	staged := filepath.Join(dir, ".nodehived.new")
	if err := os.WriteFile(staged, bin, 0o755); err != nil {
		return false, err
	}
	if err := u.verifyBin()(staged, m.Version); err != nil {
		_ = os.Remove(staged)
		return false, fmt.Errorf("staged binary failed verification: %w", err)
	}
	return true, u.swap(staged)
}

// swap backs up the current binary and atomically moves the staged one in.
func (u *Updater) swap(staged string) error {
	bak := u.BinPath + ".bak"
	if cur, err := os.ReadFile(u.BinPath); err == nil {
		if err := os.WriteFile(bak, cur, 0o755); err != nil {
			return err
		}
	}
	if err := os.Rename(staged, u.BinPath); err != nil {
		return fmt.Errorf("swap: %w", err)
	}
	return nil
}

// Rollback restores the .bak binary (called by a supervisor if the new one
// won't stay up). Best-effort; returns nil if there is nothing to roll back.
func Rollback(binPath string) error {
	bak := binPath + ".bak"
	data, err := os.ReadFile(bak)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.WriteFile(binPath, data, 0o755); err != nil {
		return err
	}
	return os.Remove(bak)
}

func (u *Updater) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := u.httpc().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: status %d", url, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 200<<20))
}

func execVersionCheck(path, wantVersion string) error {
	out, err := exec.Command(path, "--version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s --version: %w", path, err)
	}
	if !strings.Contains(string(out), wantVersion) {
		return fmt.Errorf("version mismatch: binary reports %q, manifest %q", strings.TrimSpace(string(out)), wantVersion)
	}
	return nil
}
