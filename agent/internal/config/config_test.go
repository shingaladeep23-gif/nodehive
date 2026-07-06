package config

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "agent.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadValid(t *testing.T) {
	p := write(t, `
control_plane_url: https://api.nodehive.io
enrollment_token: nh_enroll_x
wg_interface: wg0
state_dir: /var/lib/nodehive
log_level: info
images:
  - filename: g-v1.qcow2
    sha256: abc
    url: https://images.nodehive.io/g-v1.qcow2
gpus:
  - pci_address: "0000:01:00.0"
    audio_pci_address: "0000:01:00.1"
    model: RTX 4090
    vram_mb: 24576
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if ip, ok := cfg.VMIPForGPU("0000:01:00.0"); !ok || ip != "192.168.122.100" {
		t.Fatalf("VMIPForGPU: %s %v", ip, ok)
	}
	if _, ok := cfg.VMIPForGPU("0000:09:00.0"); ok {
		t.Fatal("unknown GPU must not resolve")
	}
}

// rom_file (B3): an absolute path parses onto the GPUSpec; a relative path is a
// hard load failure (libvirt needs an absolute path; the agent cwd is undefined).
func TestLoadROMFile(t *testing.T) {
	p := write(t, `
control_plane_url: https://api.nodehive.io
gpus:
  - pci_address: "0000:01:00.0"
    audio_pci_address: "0000:01:00.1"
    model: GTX 1050
    rom_file: /var/lib/nodehive/vbios/host.rom
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.GPUs[0].ROMFile; got != "/var/lib/nodehive/vbios/host.rom" {
		t.Fatalf("rom_file not parsed: %q", got)
	}
}

func TestLoadRejectsRelativeROMFile(t *testing.T) {
	p := write(t, `
control_plane_url: https://api.nodehive.io
gpus:
  - pci_address: "0000:01:00.0"
    rom_file: vbios/host.rom
`)
	if _, err := Load(p); err == nil {
		t.Fatal("relative rom_file must hard-fail config load")
	}
}

// A shape block (or any unknown key) is a HARD load failure — shapes arrive
// only in CREATE_VM (D6).
func TestLoadRejectsShapeBlock(t *testing.T) {
	p := write(t, `
control_plane_url: https://api.nodehive.io
shape:
  vcpus: 28
`)
	if _, err := Load(p); err == nil {
		t.Fatal("shape block must hard-fail config load")
	}
}

func TestLoadRequiresControlPlaneURL(t *testing.T) {
	p := write(t, `log_level: info`)
	if _, err := Load(p); err == nil {
		t.Fatal("missing control_plane_url must fail")
	}
}
