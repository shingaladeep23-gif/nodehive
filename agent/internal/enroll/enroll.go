// Package enroll handles /agent/register (§3.4) and identity persistence.
// Persistence sits behind the Store seam (M4A §2's only touch to reused code):
// Linux keeps identity.json + agent.token as 0600 files (FileStore, byte-
// identical to the pre-seam behavior); Windows wraps the token in DPAPI
// machine scope (winstore). Register 401 -> ENROLLMENT TOKEN REJECTED, exit.
// 409 -> manual re-enroll message, exit.
package enroll

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"nodehive/agent/internal/config"
	"nodehive/agent/internal/wire"
)

type Identity struct {
	HostID             string `json:"host_id"`
	HeartbeatIntervalS int    `json:"heartbeat_interval_s"`
	PortBlockStart     int    `json:"port_block_start"`
	PortBlockSize      int    `json:"port_block_size"`
}

// Store persists the enrolled identity + agent token. Save MUST write the
// token before the identity: identity presence is the commit point, so a crash
// between the two re-registers cleanly instead of losing the token.
type Store interface {
	Load() (Identity, string, bool, error)
	Save(id Identity, token string) error
}

// FileStore is the Linux/default store: identity.json + agent.token, 0600.
type FileStore struct{ Dir string }

func (s FileStore) identityPath() string { return filepath.Join(s.Dir, "identity.json") }
func (s FileStore) tokenPath() string    { return filepath.Join(s.Dir, "agent.token") }

func (s FileStore) Load() (Identity, string, bool, error) {
	raw, err := os.ReadFile(s.identityPath())
	if os.IsNotExist(err) {
		return Identity{}, "", false, nil
	}
	if err != nil {
		return Identity{}, "", false, err
	}
	var id Identity
	if err := json.Unmarshal(raw, &id); err != nil {
		return Identity{}, "", false, fmt.Errorf("identity.json: %w", err)
	}
	tok, err := os.ReadFile(s.tokenPath())
	if err != nil {
		return Identity{}, "", false, fmt.Errorf("agent.token: %w", err)
	}
	return id, string(tok), true, nil
}

func (s FileStore) Save(id Identity, token string) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(s.tokenPath(), []byte(token), 0o600); err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(id, "", "  ")
	return os.WriteFile(s.identityPath(), raw, 0o600)
}

// Load returns the persisted identity+token, ok=false when never enrolled
// (FileStore back-compat wrapper; the Linux main uses this).
func Load(stateDir string) (Identity, string, bool, error) {
	return FileStore{Dir: stateDir}.Load()
}

// Register enrolls against the control plane, persisting via FileStore
// (Linux back-compat wrapper).
func Register(ctx context.Context, cfg config.Config, wgPubkey, agentVersion string) (Identity, string, error) {
	return RegisterWith(ctx, cfg, FileStore{Dir: cfg.StateDir}, wgPubkey, agentVersion)
}

// RegisterWith enrolls against the control plane and persists through the
// given Store (token first, identity as the commit point — see Store).
func RegisterWith(ctx context.Context, cfg config.Config, st Store, wgPubkey, agentVersion string) (Identity, string, error) {
	c := &wire.Client{BaseURL: cfg.ControlPlaneURL, Token: cfg.EnrollmentToken}
	req := wire.RegisterRequest{
		EnrollmentToken: cfg.EnrollmentToken,
		WGPubkey:        wgPubkey,
		AgentVersion:    agentVersion,
	}
	for _, g := range cfg.GPUs {
		req.GPUs = append(req.GPUs, wire.GPUInfo{PCIAddress: g.PCIAddress, Model: g.Model, VRAMMB: g.VRAMMB})
	}
	resp, err := c.Register(ctx, req)
	if err != nil {
		return Identity{}, "", err
	}
	id := Identity{
		HostID:             resp.HostID,
		HeartbeatIntervalS: resp.HeartbeatIntervalS,
		PortBlockStart:     resp.PortBlockStart,
		PortBlockSize:      resp.PortBlockSize,
	}
	if err := st.Save(id, resp.AgentToken); err != nil {
		return Identity{}, "", err
	}
	return id, resp.AgentToken, nil
}
