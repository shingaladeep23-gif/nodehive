package selfupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func signManifest(t *testing.T, priv ed25519.PrivateKey, m Manifest) Manifest {
	t.Helper()
	m.Sig = hex.EncodeToString(ed25519.Sign(priv, SignedMessage(m)))
	return m
}

func TestVerifyManifestGoodAndTampered(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	m := signManifest(t, priv, Manifest{Version: "v2", URL: "https://x/nodehived", SHA256: hex.EncodeToString(make([]byte, 32))})
	raw, _ := json.Marshal(m)
	if _, err := VerifyManifest(raw, pub); err != nil {
		t.Fatalf("valid manifest must verify: %v", err)
	}
	// Tamper with the URL after signing → signature must fail.
	m2 := m
	m2.URL = "https://evil/nodehived"
	raw2, _ := json.Marshal(m2)
	if _, err := VerifyManifest(raw2, pub); err == nil {
		t.Fatal("tampered manifest must fail signature verification")
	}
	// Wrong key → fail.
	otherPub, _, _ := ed25519.GenerateKey(nil)
	if _, err := VerifyManifest(raw, otherPub); err == nil {
		t.Fatal("manifest signed by a different key must fail")
	}
}

// Full Check: serves a signed manifest + binary; verifies sha256, stages,
// version-checks, and shadow-swaps with a .bak.
func TestCheckShadowSwap(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	newBin := []byte("#!/bin/sh\necho nodehived v2\n")
	sum := sha256.Sum256(newBin)

	mux := http.NewServeMux()
	mux.HandleFunc("/nodehived", func(w http.ResponseWriter, _ *http.Request) { w.Write(newBin) })
	var srv *httptest.Server
	mux.HandleFunc("/manifest.json", func(w http.ResponseWriter, _ *http.Request) {
		m := signManifest(t, priv, Manifest{Version: "v2", URL: srv.URL + "/nodehived", SHA256: hex.EncodeToString(sum[:])})
		_ = json.NewEncoder(w).Encode(m)
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	binPath := filepath.Join(dir, "nodehived")
	if err := os.WriteFile(binPath, []byte("OLD v1 binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := &Updater{
		CurrentVersion: "v1", ManifestURL: srv.URL + "/manifest.json", PubKey: pub,
		BinPath: binPath, HTTP: srv.Client(),
		VerifyBinary: func(path, want string) error { return nil }, // stub exec (cross-platform)
	}
	updated, err := u.Check(context.Background())
	if err != nil || !updated {
		t.Fatalf("update should have applied: updated=%v err=%v", updated, err)
	}
	got, _ := os.ReadFile(binPath)
	if string(got) != string(newBin) {
		t.Fatal("binary was not swapped to the new one")
	}
	bak, err := os.ReadFile(binPath + ".bak")
	if err != nil || string(bak) != "OLD v1 binary" {
		t.Fatal("old binary must be preserved as .bak for rollback")
	}

	// Rollback restores the old binary.
	if err := Rollback(binPath); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	got, _ = os.ReadFile(binPath)
	if string(got) != "OLD v1 binary" {
		t.Fatal("rollback must restore the previous binary")
	}
}

// A sha256 mismatch (corrupt/substituted binary) must NOT swap.
func TestCheckShaMismatchRefuses(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	mux := http.NewServeMux()
	mux.HandleFunc("/nodehived", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("actual bytes")) })
	var srv *httptest.Server
	mux.HandleFunc("/m", func(w http.ResponseWriter, _ *http.Request) {
		wrong := sha256.Sum256([]byte("different"))
		m := signManifest(t, priv, Manifest{Version: "v2", URL: srv.URL + "/nodehived", SHA256: hex.EncodeToString(wrong[:])})
		_ = json.NewEncoder(w).Encode(m)
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	binPath := filepath.Join(dir, "nodehived")
	_ = os.WriteFile(binPath, []byte("OLD"), 0o755)
	u := &Updater{CurrentVersion: "v1", ManifestURL: srv.URL + "/m", PubKey: pub, BinPath: binPath, HTTP: srv.Client()}
	updated, err := u.Check(context.Background())
	if updated || err == nil {
		t.Fatalf("sha mismatch must refuse: updated=%v err=%v", updated, err)
	}
	if got, _ := os.ReadFile(binPath); string(got) != "OLD" {
		t.Fatal("binary must be untouched on sha mismatch")
	}
}

// Same version → no-op; feature off when unconfigured.
func TestCheckNoopCases(t *testing.T) {
	if updated, err := (&Updater{}).Check(context.Background()); updated || err != nil {
		t.Fatal("unconfigured updater must be a no-op")
	}
}
