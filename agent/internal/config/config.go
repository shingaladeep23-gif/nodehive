// Package config loads /etc/nodehive/agent.yaml (§2.3). Installer-written,
// founder-edited only — the agent NEVER writes it. No shape block: shapes
// arrive in every CREATE_VM (D6); a shape key here is a hard load failure.
package config

import (
	"bytes"
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"runtime"

	"gopkg.in/yaml.v3"
)

type ImageSpec struct {
	Filename string `yaml:"filename"`
	SHA256   string `yaml:"sha256"`
	URL      string `yaml:"url"`
}

type GPUSpec struct {
	PCIAddress      string `yaml:"pci_address"`
	AudioPCIAddress string `yaml:"audio_pci_address"`
	Model           string `yaml:"model"`
	VRAMMB          int    `yaml:"vram_mb"`
	// ROMFile is the optional path to an extracted vBIOS handed to the guest as
	// <rom file>. Required for dGPUs whose ROM is not device-readable (laptop
	// GPUs; B3 found the FX705DD GTX 1050 returns I/O error on the ROM BAR).
	ROMFile string `yaml:"rom_file"`
}

type Config struct {
	ControlPlaneURL string      `yaml:"control_plane_url"`
	EnrollmentToken string      `yaml:"enrollment_token"`
	WGInterface     string      `yaml:"wg_interface"`
	StateDir        string      `yaml:"state_dir"`
	LogLevel        string      `yaml:"log_level"`
	Images          []ImageSpec `yaml:"images"`
	GPUs            []GPUSpec   `yaml:"gpus"`
	// Auto-update (Δ7 / 5.5): both required to enable. UpdateManifestURL is the
	// signed release manifest; UpdatePubKey is the base64 ed25519 release public
	// key. Absent = no auto-update (default).
	UpdateManifestURL string `yaml:"update_manifest_url"`
	UpdatePubKey      string `yaml:"update_pubkey"`
	// TunnelManaged (WIN-1) says whether the AGENT owns the WireGuard tunnel.
	//
	// THE ZERO VALUE IS THE SAFE VALUE, and that is the whole point. Every host
	// enrolled before WIN-1 has no such key in its agent.yaml, so it loads as
	// false and the agent will never rewrite a wg0.conf it did not create —
	// which on Linux the installer did, and hand-verified during founder
	// pairing (R-21). Rewriting it from server-supplied values could take a
	// working production host offline, and the agent would have done it to
	// itself. So: false = read the tunnel, never write it.
	//
	// true is for wgwin (Windows), where the agent genuinely is the only thing
	// that can bring the tunnel up. It is deliberately NOT set by the Linux
	// installer even on fresh installs, because there the installer still owns
	// wg0.conf.
	//
	// Deployment-ordering hazard, called out because config.Load uses
	// KnownFields(true): an agent.yaml containing tunnel_managed will HARD-FAIL
	// to load on any agent binary older than WIN-1. Never write this key to a
	// host until its binary is new enough.
	TunnelManaged bool `yaml:"tunnel_managed"`
}

func Load(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true) // unknown keys (incl. any shape block) hard-fail
	if err := dec.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("config %s: %w", path, err)
	}
	if c.ControlPlaneURL == "" {
		return Config{}, fmt.Errorf("config: control_plane_url is required")
	}
	if c.WGInterface == "" {
		c.WGInterface = "wg0"
	}
	if c.StateDir == "" {
		c.StateDir = DefaultStateDir()
	}
	for i, g := range c.GPUs {
		if g.PCIAddress == "" {
			return Config{}, fmt.Errorf("config: gpus[%d]: pci_address is required", i)
		}
		if g.ROMFile != "" && !pathpkg.IsAbs(g.ROMFile) {
			return Config{}, fmt.Errorf("config: gpus[%d]: rom_file must be an absolute path, got %q", i, g.ROMFile)
		}
	}
	for i, im := range c.Images {
		if im.Filename == "" || im.SHA256 == "" || im.URL == "" {
			return Config{}, fmt.Errorf("config: images[%d]: filename, sha256 and url are all required", i)
		}
	}
	return c, nil
}

// DefaultStateDir is the per-OS state root: /var/lib/nodehive on Linux,
// %ProgramData%\NodeHive on Windows (M4A-1; ACL'd by the installer).
func DefaultStateDir() string {
	if runtime.GOOS == "windows" {
		pd := os.Getenv("ProgramData")
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pd, "NodeHive")
	}
	return "/var/lib/nodehive"
}

// DefaultConfigPath is the per-OS agent.yaml location (the -config default).
func DefaultConfigPath() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(DefaultStateDir(), "agent.yaml")
	}
	return "/etc/nodehive/agent.yaml"
}

// GPUSlot returns the index of pci in the configured GPU list; the VM IP
// contract is 192.168.122.(100+slot) via static DHCP reservation (§2.3).
func (c Config) GPUSlot(pci string) (int, bool) {
	for i, g := range c.GPUs {
		if g.PCIAddress == pci {
			return i, true
		}
	}
	return 0, false
}

// VMIPForGPU derives the reserved guest IP for the GPU at pci (never
// lease-sniffing — R-22).
func (c Config) VMIPForGPU(pci string) (string, bool) {
	slot, ok := c.GPUSlot(pci)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("192.168.122.%d", 100+slot), true
}
