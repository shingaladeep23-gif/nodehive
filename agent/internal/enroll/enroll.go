// Package enroll handles /agent/register (§3.4) and identity persistence:
// identity.json + agent.token (0600). Register 401 -> ENROLLMENT TOKEN
// REJECTED, exit. 409 -> manual re-enroll message, exit.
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

func identityPath(stateDir string) string { return filepath.Join(stateDir, "identity.json") }
func tokenPath(stateDir string) string    { return filepath.Join(stateDir, "agent.token") }

// Load returns the persisted identity+token, ok=false when never enrolled.
func Load(stateDir string) (Identity, string, bool, error) {
	raw, err := os.ReadFile(identityPath(stateDir))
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
	tok, err := os.ReadFile(tokenPath(stateDir))
	if err != nil {
		return Identity{}, "", false, fmt.Errorf("agent.token: %w", err)
	}
	return id, string(tok), true, nil
}

// Register enrolls against the control plane, persisting identity + token.
// The token is written 0600 before identity.json so a crash between the two
// re-registers cleanly (identity.json is the commit point).
func Register(ctx context.Context, cfg config.Config, wgPubkey, agentVersion string) (Identity, string, error) {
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
	if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
		return Identity{}, "", err
	}
	if err := os.WriteFile(tokenPath(cfg.StateDir), []byte(resp.AgentToken), 0o600); err != nil {
		return Identity{}, "", err
	}
	raw, _ := json.MarshalIndent(id, "", "  ")
	if err := os.WriteFile(identityPath(cfg.StateDir), raw, 0o600); err != nil {
		return Identity{}, "", err
	}
	return id, resp.AgentToken, nil
}
