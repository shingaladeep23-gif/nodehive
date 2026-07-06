package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"nodehive/agent/internal/config"
	"nodehive/agent/internal/virtshim"
	"nodehive/agent/internal/wire"
)

const uuid = "0190b5a2-1111-7222-8333-0123456789ab"

// ---- fakes -----------------------------------------------------------------

type fakeVirt struct {
	failStep     string // overlay|seed|dhcp|define|autostart|start|data-volume
	domains      map[string]string
	reservations map[string]string // mac -> ip
	dataDiskGB   int               // last QemuImgCreate size (0 = never called)
}

func newFakeVirt() *fakeVirt {
	return &fakeVirt{domains: map[string]string{}, reservations: map[string]string{}}
}

func (v *fakeVirt) DomState(ctx context.Context, name string) (string, error) {
	st, ok := v.domains[name]
	if !ok {
		return "", virtshim.ErrDomainMissing
	}
	return st, nil
}
func (v *fakeVirt) DefineValidate(ctx context.Context, xmlPath string) error {
	if v.failStep == "define" {
		return errors.New("injected define failure")
	}
	if _, err := os.Stat(xmlPath); err != nil {
		return err
	}
	v.domains["nh-"+uuid] = "shut off"
	return nil
}
func (v *fakeVirt) Autostart(ctx context.Context, name string) error {
	if v.failStep == "autostart" {
		return errors.New("injected autostart failure")
	}
	return nil
}
func (v *fakeVirt) Start(ctx context.Context, name string) error {
	if v.failStep == "start" {
		return errors.New("injected start failure")
	}
	v.domains[name] = "running"
	return nil
}
func (v *fakeVirt) Destroy(ctx context.Context, name string) error {
	if _, ok := v.domains[name]; !ok {
		return fmt.Errorf("Domain not found: %s", name)
	}
	v.domains[name] = "shut off"
	return nil
}
func (v *fakeVirt) UndefineNVRAM(ctx context.Context, name string) error {
	if _, ok := v.domains[name]; !ok {
		return fmt.Errorf("Domain not found: %s", name)
	}
	delete(v.domains, name)
	return nil
}
func (v *fakeVirt) Reset(ctx context.Context, name string) error {
	if v.failStep == "reset" {
		return errors.New("injected reset failure")
	}
	return nil
}
func (v *fakeVirt) NetUpdateDHCPHost(ctx context.Context, op, mac, ip string) error {
	if op == "add" {
		if v.failStep == "dhcp" {
			return errors.New("injected dhcp failure")
		}
		v.reservations[mac] = ip
		return nil
	}
	if _, ok := v.reservations[mac]; !ok {
		return errors.New("no matching reservation")
	}
	delete(v.reservations, mac)
	return nil
}
func (v *fakeVirt) ReleaseStaleLease(ctx context.Context, ip, keepMAC string) error { return nil }
func (v *fakeVirt) QemuImgOverlay(ctx context.Context, backing, dst string, sizeGB int) error {
	if v.failStep == "overlay" {
		return errors.New("injected overlay failure")
	}
	return os.WriteFile(dst, []byte("qcow2"), 0o600)
}
func (v *fakeVirt) QemuImgCreate(ctx context.Context, dst string, sizeGB int) error {
	if v.failStep == "data-volume" {
		return errors.New("injected data-volume failure")
	}
	v.dataDiskGB = sizeGB
	return os.WriteFile(dst, []byte("qcow2-data"), 0o600)
}
func (v *fakeVirt) CloudLocalds(ctx context.Context, seedISO, userData, metaData string) error {
	if v.failStep == "seed" {
		return errors.New("injected seed failure")
	}
	return os.WriteFile(seedISO, []byte("iso"), 0o600)
}

type fakeNet struct {
	failAdd bool
	rules   map[int]string
}

func (n *fakeNet) AddInstance(ctx context.Context, port int, ip string) error {
	if n.failAdd {
		return errors.New("injected dnat failure")
	}
	n.rules[port] = ip
	return nil
}
func (n *fakeNet) RemoveInstance(ctx context.Context, port int) error {
	delete(n.rules, port)
	return nil
}

type fakeProbe struct {
	sshOK bool
	fps   []string
}

func (p *fakeProbe) WaitSSHReady(ctx context.Context, domain, ip string, d time.Duration) error {
	if !p.sshOK {
		return errors.New("injected ssh-not-ready")
	}
	return nil
}
func (p *fakeProbe) Keyscan(ctx context.Context, ip string) []string { return p.fps }

type fakeJournal struct{ steps []string }

func (j *fakeJournal) Step(commandID, name string) error {
	j.steps = append(j.steps, name)
	return nil
}

// ---- harness ----------------------------------------------------------------

type rig struct {
	deps  Deps
	virt  *fakeVirt
	net   *fakeNet
	probe *fakeProbe
	j     *fakeJournal
}

func newRig(t *testing.T) *rig {
	t.Helper()
	state := t.TempDir()
	nvram := filepath.Join(state, "OVMF_VARS_4M.fd")
	if err := os.WriteFile(nvram, []byte("vars"), 0o600); err != nil {
		t.Fatal(err)
	}
	imgDir := filepath.Join(state, "images")
	if err := os.MkdirAll(imgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	img := filepath.Join(imgDir, "golden-v1.qcow2")
	if err := os.WriteFile(img, []byte("golden"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &rig{
		virt:  newFakeVirt(),
		net:   &fakeNet{rules: map[int]string{}},
		probe: &fakeProbe{sshOK: true, fps: []string{"SHA256:abc"}},
		j:     &fakeJournal{},
	}
	r.deps = Deps{
		Virt: r.virt, Net: r.net, Probe: r.probe, J: r.j,
		Cfg: config.Config{
			StateDir: state,
			GPUs:     []config.GPUSpec{{PCIAddress: "0000:01:00.0", AudioPCIAddress: "0000:01:00.1"}},
		},
		ImageOK:        func(f string) bool { return f == "golden-v1.qcow2" },
		ImagePath:      func(f string) string { return filepath.Join(imgDir, f) },
		DiskFree:       func() (float64, error) { return 500, nil },
		NVRAMSource:    nvram,
		PortBlockStart: 20000,
		PortBlockSize:  1000,
		SSHDeadline:    50 * time.Millisecond,
	}
	return r
}

func payload() wire.CreatePayload {
	return wire.CreatePayload{
		VMName: uuid, ImageVersion: "golden-v1.qcow2",
		SSHPublicKey:  "ssh-ed25519 AAAAC3NzaC1lZDI1 test",
		GPUPCIAddress: "0000:01:00.0", SSHPort: 20003,
		VCPUs: 28, RAMMB: 49152, DiskGB: 500,
	}
}

func (r *rig) assertZeroResidue(t *testing.T) {
	t.Helper()
	if len(r.virt.domains) != 0 {
		t.Errorf("residue: domains %v", r.virt.domains)
	}
	if len(r.virt.reservations) != 0 {
		t.Errorf("residue: dhcp reservations %v", r.virt.reservations)
	}
	if len(r.net.rules) != 0 {
		t.Errorf("residue: dnat rules %v", r.net.rules)
	}
	ws := filepath.Join(r.deps.Cfg.StateDir, "instances", uuid)
	if _, err := os.Stat(ws); !os.IsNotExist(err) {
		t.Errorf("residue: workspace %s still exists", ws)
	}
}

// ---- tests -------------------------------------------------------------------

func TestCreateHappyPath(t *testing.T) {
	r := newRig(t)
	detail, err := Create(context.Background(), r.deps, "cmd1", payload())
	if err != nil {
		t.Fatal(err)
	}
	if detail.VMIP != "192.168.122.100" {
		t.Fatalf("vm_ip: %s", detail.VMIP)
	}
	if detail.MAC != "52:54:00:67:89:ab" {
		t.Fatalf("mac: %s", detail.MAC)
	}
	if len(detail.HostKeyFingerprints) != 1 {
		t.Fatalf("fingerprints: %v", detail.HostKeyFingerprints)
	}
	if r.virt.domains["nh-"+uuid] != "running" {
		t.Fatal("domain not running")
	}
	if r.net.rules[20003] != "192.168.122.100" {
		t.Fatal("dnat rule missing")
	}
	want := []string{"preconditions", "workspace", "overlay", "seed", "nvram",
		"dhcp-reservation", "define-start", "dnat", "ssh-ready", "keyscan"}
	if len(r.j.steps) != len(want) {
		t.Fatalf("journal steps: %v", r.j.steps)
	}
	for i := range want {
		if r.j.steps[i] != want[i] {
			t.Fatalf("step %d: got %s want %s", i, r.j.steps[i], want[i])
		}
	}
}

// Data volume: DataDiskGB>0 runs the data-volume step (creating data.qcow2) and
// renders the vdb disk into the domain. DataDiskGB==0 (TestCreateHappyPath) omits
// both — the feature is a no-op when off.
func TestCreateDataVolume(t *testing.T) {
	r := newRig(t)
	p := payload()
	p.DataDiskGB = 100
	if _, err := Create(context.Background(), r.deps, "cmd-data", p); err != nil {
		t.Fatal(err)
	}
	if r.virt.dataDiskGB != 100 {
		t.Fatalf("QemuImgCreate not called with 100 GB (got %d)", r.virt.dataDiskGB)
	}
	// data-volume step is journaled between overlay and seed.
	want := []string{"preconditions", "workspace", "overlay", "data-volume", "seed", "nvram",
		"dhcp-reservation", "define-start", "dnat", "ssh-ready", "keyscan"}
	if len(r.j.steps) != len(want) {
		t.Fatalf("journal steps: %v", r.j.steps)
	}
	for i := range want {
		if r.j.steps[i] != want[i] {
			t.Fatalf("step %d: got %s want %s", i, r.j.steps[i], want[i])
		}
	}
	ws := filepath.Join(r.deps.Cfg.StateDir, "instances", uuid)
	if _, err := os.Stat(filepath.Join(ws, "data.qcow2")); err != nil {
		t.Fatalf("data.qcow2 not created: %v", err)
	}
	xml, err := os.ReadFile(filepath.Join(ws, "domain.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(xml), "data.qcow2") || !strings.Contains(string(xml), "vdb") {
		t.Fatalf("domain.xml missing the data volume:\n%s", xml)
	}
}

// The data volume created on a failed CREATE must be cleaned up (rm -rf ws).
func TestCreateDataVolumeFailureZeroResidue(t *testing.T) {
	r := newRig(t)
	r.virt.failStep = "data-volume"
	p := payload()
	p.DataDiskGB = 100
	if _, err := Create(context.Background(), r.deps, "cmd-df", p); err == nil {
		t.Fatal("expected data-volume failure")
	}
	r.assertZeroResidue(t)
}

// T29b: injected failure at each step leaves zero residue.
func TestCreateFailEachStepZeroResidue(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(r *rig)
	}{
		{"preconditions-image", func(r *rig) { r.deps.ImageOK = func(string) bool { return false } }},
		{"preconditions-disk", func(r *rig) { r.deps.DiskFree = func() (float64, error) { return 10, nil } }},
		{"preconditions-port", func(r *rig) { r.deps.PortBlockStart = 30000 }},
		{"overlay", func(r *rig) { r.virt.failStep = "overlay" }},
		{"seed", func(r *rig) { r.virt.failStep = "seed" }},
		{"nvram", func(r *rig) { r.deps.NVRAMSource = "/nonexistent/OVMF.fd" }},
		{"dhcp-reservation", func(r *rig) { r.virt.failStep = "dhcp" }},
		{"define", func(r *rig) { r.virt.failStep = "define" }},
		{"autostart", func(r *rig) { r.virt.failStep = "autostart" }},
		{"start", func(r *rig) { r.virt.failStep = "start" }},
		{"dnat", func(r *rig) { r.net.failAdd = true }},
		{"ssh-ready", func(r *rig) { r.probe.sshOK = false }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			tc.mutate(r)
			_, err := Create(context.Background(), r.deps, "cmd-"+tc.name, payload())
			if err == nil {
				t.Fatal("expected failure")
			}
			var se *StepError
			if !errors.As(err, &se) {
				t.Fatalf("error must carry the failing step: %v", err)
			}
			r.assertZeroResidue(t)
		})
	}
}

// Bad SSH key must fail preconditions (H8 agent-side).
func TestCreateRejectsBadKey(t *testing.T) {
	r := newRig(t)
	p := payload()
	p.SSHPublicKey = "evil\ninjection"
	if _, err := Create(context.Background(), r.deps, "cmdk", p); err == nil {
		t.Fatal("H8 breach")
	}
	r.assertZeroResidue(t)
}

// Redelivered CREATE on a healthy VM: probe passes ⇒ ok WITHOUT rebuild.
func TestCreateRedeliveryProbePass(t *testing.T) {
	r := newRig(t)
	if _, err := Create(context.Background(), r.deps, "cmd1", payload()); err != nil {
		t.Fatal(err)
	}
	stepsBefore := len(r.j.steps)
	detail, err := Create(context.Background(), r.deps, "cmd1-redelivered", payload())
	if err != nil {
		t.Fatal(err)
	}
	if detail.VMIP != "192.168.122.100" {
		t.Fatal("redelivery detail wrong")
	}
	// Only the preconditions step may have been journaled — no rebuild steps.
	if got := r.j.steps[stepsBefore:]; len(got) != 1 || got[0] != "preconditions" {
		t.Fatalf("redelivered CREATE must not rebuild a healthy VM: extra steps %v", got)
	}
}

// CR-1 (Windows Development Host Mode): DevNoPassthrough renders a NON-GPU
// domain even though the CREATE payload carries an allocated gpu_pci_address,
// while still deriving the per-slot reserved IP and installing the DNAT. The
// rendered domain.xml must contain no <hostdev>. Production (flag unset) keeps
// rendering the hostdev — covered by TestCreateHappyPath.
func TestCreateDevNoPassthrough(t *testing.T) {
	r := newRig(t)
	r.deps.DevNoPassthrough = true
	detail, err := Create(context.Background(), r.deps, "cmd-dev", payload())
	if err != nil {
		t.Fatal(err)
	}
	// IP still derived from the GPU slot (slot 0 -> .100), DNAT installed.
	if detail.VMIP != "192.168.122.100" {
		t.Fatalf("dev mode must still derive the slot IP: %s", detail.VMIP)
	}
	if r.net.rules[20003] != "192.168.122.100" {
		t.Fatalf("dev mode must still install the DNAT rule: %v", r.net.rules)
	}
	// The rendered domain.xml must have NO passthrough.
	xml, err := os.ReadFile(filepath.Join(r.deps.Cfg.StateDir, "instances", uuid, "domain.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(xml), "hostdev") {
		t.Fatalf("DevNoPassthrough must render a non-GPU domain (no <hostdev>):\n%s", xml)
	}
	if !strings.Contains(string(xml), "<name>nh-"+uuid+"</name>") {
		t.Fatal("domain name wrong")
	}
}

// Guard: with the flag UNSET (production default), the same GPU payload renders
// the hostdev — the dev lever must not leak into production behavior.
func TestCreateProductionRendersHostdev(t *testing.T) {
	r := newRig(t)
	if _, err := Create(context.Background(), r.deps, "cmd-prod", payload()); err != nil {
		t.Fatal(err)
	}
	xml, err := os.ReadFile(filepath.Join(r.deps.Cfg.StateDir, "instances", uuid, "domain.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(xml), "hostdev") {
		t.Fatalf("production default must render the allocated GPU hostdev:\n%s", xml)
	}
}

// TestCreateWorkspacePerms guards the unprivileged-QEMU fix: the per-VM
// workspace must be 0711 (traversable, not listable) so libvirt-qemu can reach
// the disk. POSIX-only (Windows has no Unix perms).
func TestCreateWorkspacePerms(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("POSIX permissions only")
	}
	r := newRig(t)
	if _, err := Create(context.Background(), r.deps, "cmd-perms", payload()); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(r.deps.Cfg.StateDir, "instances", uuid)
	fi, err := os.Stat(ws)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o711 {
		t.Fatalf("workspace must be 0711 for unprivileged libvirt-qemu traversal, got %o", fi.Mode().Perm())
	}
}

// DELETE on an absent VM is ok (idempotent by construction).
func TestDeleteAbsentOK(t *testing.T) {
	r := newRig(t)
	if err := Delete(context.Background(), r.deps, "cmdd", wire.DeletePayload{VMName: uuid, SSHPort: 20003}); err != nil {
		t.Fatalf("delete of absent VM must succeed: %v", err)
	}
}

func TestDeleteFullTeardown(t *testing.T) {
	r := newRig(t)
	if _, err := Create(context.Background(), r.deps, "cmd1", payload()); err != nil {
		t.Fatal(err)
	}
	if err := Delete(context.Background(), r.deps, "cmdd", wire.DeletePayload{VMName: uuid, SSHPort: 20003}); err != nil {
		t.Fatal(err)
	}
	r.assertZeroResidue(t)
}

// Failed reboot probe leaves the domain and disk UNTOUCHED (§3.3).
func TestRebootProbeFailNoCleanup(t *testing.T) {
	r := newRig(t)
	if _, err := Create(context.Background(), r.deps, "cmd1", payload()); err != nil {
		t.Fatal(err)
	}
	r.probe.sshOK = false
	err := Reboot(context.Background(), r.deps, "cmdr", wire.RebootPayload{VMName: uuid}, "192.168.122.100")
	if err == nil {
		t.Fatal("expected ssh-not-ready")
	}
	if r.virt.domains["nh-"+uuid] == "" {
		t.Fatal("reboot failure must NOT clean up the domain")
	}
	ws := filepath.Join(r.deps.Cfg.StateDir, "instances", uuid)
	if _, err := os.Stat(ws); err != nil {
		t.Fatal("reboot failure must NOT remove the workspace")
	}
}

// Reboot on a missing domain reports vm-missing.
func TestRebootMissing(t *testing.T) {
	r := newRig(t)
	err := Reboot(context.Background(), r.deps, "cmdr", wire.RebootPayload{VMName: uuid}, "192.168.122.100")
	if err == nil || err.Error() != "vm-missing" {
		t.Fatalf("want vm-missing, got %v", err)
	}
}

// Reboot on a shut-off domain starts it (Force-reboot doubles as power-on).
func TestRebootShutOffStarts(t *testing.T) {
	r := newRig(t)
	if _, err := Create(context.Background(), r.deps, "cmd1", payload()); err != nil {
		t.Fatal(err)
	}
	r.virt.domains["nh-"+uuid] = "shut off"
	if err := Reboot(context.Background(), r.deps, "cmdr", wire.RebootPayload{VMName: uuid}, "192.168.122.100"); err != nil {
		t.Fatal(err)
	}
	if r.virt.domains["nh-"+uuid] != "running" {
		t.Fatal("shut-off domain must be started")
	}
}
