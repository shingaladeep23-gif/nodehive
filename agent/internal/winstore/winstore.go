//go:build windows

// Package winstore is the Windows enroll.Store (M4A-1): identity.json stays
// plaintext (non-secret), the agent token is a DPAPI machine-scope blob
// (agent.token.dpapi) — readable only on this machine, by design survives the
// service account (LocalSystem) and reinstalls, and never touches the disk in
// the clear. Directory ACLs (%ProgramData%\NodeHive, admin-only) are the
// installer's job (M4A-4); DPAPI is the defense when they fail.
package winstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"

	"nodehive/agent/internal/enroll"
)

type Store struct{ Dir string }

func (s Store) identityPath() string { return filepath.Join(s.Dir, "identity.json") }
func (s Store) tokenPath() string    { return filepath.Join(s.Dir, "agent.token.dpapi") }

func (s Store) Load() (enroll.Identity, string, bool, error) {
	raw, err := os.ReadFile(s.identityPath())
	if os.IsNotExist(err) {
		return enroll.Identity{}, "", false, nil
	}
	if err != nil {
		return enroll.Identity{}, "", false, err
	}
	var id enroll.Identity
	if err := json.Unmarshal(raw, &id); err != nil {
		return enroll.Identity{}, "", false, fmt.Errorf("identity.json: %w", err)
	}
	blob, err := os.ReadFile(s.tokenPath())
	if err != nil {
		return enroll.Identity{}, "", false, fmt.Errorf("agent.token.dpapi: %w", err)
	}
	tok, err := unprotect(blob)
	if err != nil {
		return enroll.Identity{}, "", false, fmt.Errorf("agent.token.dpapi: %w", err)
	}
	return id, string(tok), true, nil
}

// Save writes the token blob before identity.json — identity presence is the
// commit point (same crash-safe ordering as the Linux FileStore).
func (s Store) Save(id enroll.Identity, token string) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	blob, err := protect([]byte(token))
	if err != nil {
		return err
	}
	if err := os.WriteFile(s.tokenPath(), blob, 0o600); err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(id, "", "  ")
	return os.WriteFile(s.identityPath(), raw, 0o600)
}

// entropy salts the blob so a copied blob is only useful to code that knows
// this constant AND runs on this machine (defense in depth, not a secret).
var entropy = []byte("nodehive-agent-token-v1")

func protect(secret []byte) ([]byte, error) {
	in := blob(secret)
	ent := blob(entropy)
	var out windows.DataBlob
	if err := windows.CryptProtectData(in, nil, ent, 0, nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN|windows.CRYPTPROTECT_LOCAL_MACHINE, &out); err != nil {
		return nil, fmt.Errorf("dpapi protect: %w", err)
	}
	defer freeBlob(&out)
	return copyBlob(&out), nil
}

func unprotect(data []byte) ([]byte, error) {
	in := blob(data)
	ent := blob(entropy)
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(in, nil, ent, 0, nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, fmt.Errorf("dpapi unprotect: %w", err)
	}
	defer freeBlob(&out)
	return copyBlob(&out), nil
}

func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func copyBlob(b *windows.DataBlob) []byte {
	out := make([]byte, b.Size)
	if b.Data != nil {
		copy(out, unsafe.Slice(b.Data, b.Size))
	}
	return out
}

func freeBlob(b *windows.DataBlob) {
	if b.Data != nil {
		_, _ = windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(b.Data))))
	}
}
