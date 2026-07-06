package preflight

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nodehive/agent/internal/config"
)

func okRun(ctx context.Context, name string, args ...string) (string, string, error) {
	return "", "", nil
}

func hasErrContaining(errs []string, sub string) bool {
	for _, e := range errs {
		if strings.Contains(e, sub) {
			return true
		}
	}
	return false
}

// B3: a configured rom_file must exist, be non-empty, and be readable by the
// unprivileged qemu user, or it rides every heartbeat as a preflight error.
func TestPreflightROMFile(t *testing.T) {
	root := t.TempDir()
	const romRel = "/var/lib/nodehive/vbios/host.rom"
	romAbs := filepath.Join(root, romRel)
	if err := os.MkdirAll(filepath.Dir(romAbs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(romAbs, []byte("\x55\xaavbios"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		StateDir: root,
		GPUs:     []config.GPUSpec{{PCIAddress: "0000:01:00.0", AudioPCIAddress: "0000:01:00.1", ROMFile: romRel}},
	}
	c := &Checker{Run: okRun, Root: root}

	// Present, non-empty, readable -> no rom_file error (other checks may error;
	// only the rom_file substring is asserted).
	if errs := c.Check(context.Background(), cfg); hasErrContaining(errs, "rom_file") {
		t.Errorf("present readable rom_file must not error; got: %v", errs)
	}

	// Missing -> rom_file error.
	cfg.GPUs[0].ROMFile = "/var/lib/nodehive/vbios/missing.rom"
	if errs := c.Check(context.Background(), cfg); !hasErrContaining(errs, "rom_file") {
		t.Errorf("missing rom_file must produce a preflight error; got: %v", errs)
	}

	// Empty file -> rom_file error.
	emptyRel := "/var/lib/nodehive/vbios/empty.rom"
	if err := os.WriteFile(filepath.Join(root, emptyRel), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.GPUs[0].ROMFile = emptyRel
	if errs := c.Check(context.Background(), cfg); !hasErrContaining(errs, "rom_file") {
		t.Errorf("empty rom_file must produce a preflight error; got: %v", errs)
	}
}

func writeUnder(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// H2: AppArmor must be kernel-enabled and libvirt must not disable sVirt.
func TestPreflightAppArmor(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{StateDir: root}
	c := &Checker{Run: okRun, Root: root}

	// Enabled + default (commented) security_driver -> no H2 error.
	writeUnder(t, root, "/sys/module/apparmor/parameters/enabled", "Y\n")
	writeUnder(t, root, "/etc/libvirt/qemu.conf", "#security_driver = \"selinux\"\n")
	if errs := c.Check(context.Background(), cfg); hasErrContaining(errs, "H2") {
		t.Errorf("apparmor enabled + default driver must pass H2; got %v", errs)
	}

	// AppArmor disabled -> H2 error.
	writeUnder(t, root, "/sys/module/apparmor/parameters/enabled", "N\n")
	if errs := c.Check(context.Background(), cfg); !hasErrContaining(errs, "H2") {
		t.Errorf("apparmor disabled must fail H2; got %v", errs)
	}

	// Re-enabled but security_driver explicitly none -> H2 error.
	writeUnder(t, root, "/sys/module/apparmor/parameters/enabled", "Y\n")
	writeUnder(t, root, "/etc/libvirt/qemu.conf", "security_driver = \"none\"\n")
	if errs := c.Check(context.Background(), cfg); !hasErrContaining(errs, "H2") {
		t.Errorf("security_driver=none must fail H2; got %v", errs)
	}
}

// H9: host unattended-upgrades must be configured on.
func TestPreflightUnattendedUpgrades(t *testing.T) {
	root := t.TempDir()
	c := &Checker{Run: okRun, Root: root}
	writeUnder(t, root, "/etc/apt/apt.conf.d/20auto-upgrades", "APT::Periodic::Unattended-Upgrade \"1\";\n")
	if errs := c.Check(context.Background(), config.Config{StateDir: root}); hasErrContaining(errs, "H9") {
		t.Errorf("enabled unattended-upgrades must pass H9; got %v", errs)
	}

	root2 := t.TempDir()
	c2 := &Checker{Run: okRun, Root: root2}
	if errs := c2.Check(context.Background(), config.Config{StateDir: root2}); !hasErrContaining(errs, "H9") {
		t.Errorf("missing unattended-upgrades must fail H9; got %v", errs)
	}
}
