// Package pipeline implements the three command pipelines (§3.1.4, §3.2.3,
// §3.3.3). Consumer-defined interfaces keep every step testable with fakes
// on a non-libvirt machine (CTO ruling HA-Q3); the exec-backed shims get
// their exit tests on the first libvirt box.
package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"nodehive/agent/internal/config"
	"nodehive/agent/internal/templates"
	"nodehive/agent/internal/virtshim"
	"nodehive/agent/internal/wire"
)

// Virt is the subset of virtshim the pipelines consume.
type Virt interface {
	DomState(ctx context.Context, name string) (string, error)
	DefineValidate(ctx context.Context, xmlPath string) error
	Autostart(ctx context.Context, name string) error
	Start(ctx context.Context, name string) error
	Destroy(ctx context.Context, name string) error
	UndefineNVRAM(ctx context.Context, name string) error
	Reset(ctx context.Context, name string) error
	NetUpdateDHCPHost(ctx context.Context, op, mac, ip string) error
	ReleaseStaleLease(ctx context.Context, ip, keepMAC string) error
	QemuImgOverlay(ctx context.Context, backing, dst string, sizeGB int) error
	QemuImgCreate(ctx context.Context, dst string, sizeGB int) error
	CloudLocalds(ctx context.Context, seedISO, userData, metaData string) error
}

// Net is the netshim Manager surface the pipelines consume.
type Net interface {
	AddInstance(ctx context.Context, port int, vmIP string) error
	RemoveInstance(ctx context.Context, port int) error
}

type Probe interface {
	WaitSSHReady(ctx context.Context, domain, vmIP string, deadline time.Duration) error
	Keyscan(ctx context.Context, vmIP string) []string
}

// StepRecorder is the journal seam: step lines per journal-v1.
type StepRecorder interface {
	Step(commandID, name string) error
}

type Deps struct {
	Virt  Virt
	Net   Net
	Probe Probe
	J     StepRecorder
	Cfg   config.Config
	// ImageOK reports whether the named golden image is present + sha-verified
	// (imagesync.OK membership). ImagePath maps filename -> absolute path.
	ImageOK   func(filename string) bool
	ImagePath func(filename string) string
	// DiskFree returns free GB on the state volume.
	DiskFree func() (float64, error)
	// NVRAMSource is the OVMF vars template copied per-VM (step 5).
	NVRAMSource    string
	PortBlockStart int
	PortBlockSize  int
	// SSHDeadline overrides the 180 s probe budget in tests.
	SSHDeadline time.Duration
	// DevNoPassthrough is the ONLY dev-mode lever (Windows Development Host
	// Mode, NODEHIVE_DEV_NO_PASSTHROUGH). Zero value = production: the
	// allocated GPU is rendered as a <hostdev>. When true the CREATE pipeline
	// still derives the per-instance reserved IP from the GPU slot, but renders
	// a NON-GPU domain (the path templates already supports). This lets the
	// real agent run on a Linux box with no passthrough-capable GPU (WSL2).
	// NEVER set in production builds. Tested in TestCreateDevNoPassthrough.
	DevNoPassthrough bool
}

func (d Deps) sshDeadline() time.Duration {
	if d.SSHDeadline != 0 {
		return d.SSHDeadline
	}
	return 180 * time.Second
}

func (d Deps) workspace(vmName string) string {
	return filepath.Join(d.Cfg.StateDir, "instances", vmName)
}

// StepError carries the failing step name for the error report
// ("error + step + stderr tail" — the stderr tail rides err from run.Exec).
type StepError struct {
	Step string
	Err  error
}

func (e *StepError) Error() string { return fmt.Sprintf("step %s: %v", e.Step, e.Err) }
func (e *StepError) Unwrap() error { return e.Err }

// vmIPFor derives the reserved IP. A CREATE without a GPU (TE-1
// non-passthrough fallback, test rig) reserves slot 0's address.
func vmIPFor(cfg config.Config, gpuPCI string) (string, error) {
	if gpuPCI == "" {
		return "192.168.122.100", nil
	}
	ip, ok := cfg.VMIPForGPU(gpuPCI)
	if !ok {
		return "", fmt.Errorf("gpu %s not in agent config", gpuPCI)
	}
	return ip, nil
}

// Create runs the 11-step CREATE_VM pipeline. ANY step failure ⇒ the step is
// journaled, the FULL delete body runs (zero residue), and the StepError is
// returned. No partial VM ever survives.
func Create(ctx context.Context, d Deps, commandID string, p wire.CreatePayload) (wire.CreateDetail, error) {
	domain := "nh-" + p.VMName
	vmIP, err := vmIPFor(d.Cfg, p.GPUPCIAddress)
	if err != nil {
		return wire.CreateDetail{}, &StepError{Step: "preconditions", Err: err}
	}
	mac, err := templates.MACFor(p.VMName)
	if err != nil {
		return wire.CreateDetail{}, &StepError{Step: "preconditions", Err: err}
	}

	step := func(name string, fn func() error) error {
		if err := d.J.Step(commandID, name); err != nil {
			return &StepError{Step: name, Err: fmt.Errorf("journal: %w", err)}
		}
		if err := fn(); err != nil {
			se := &StepError{Step: name, Err: err}
			// Failure contract (T29b): full DELETE body; cleanup errors are
			// logged into the returned error but never mask the cause.
			if cerr := deleteBody(ctx, d, p.VMName, p.SSHPort, mac, vmIP); cerr != nil {
				se.Err = fmt.Errorf("%w (cleanup also failed: %v)", err, cerr)
			}
			return se
		}
		return nil
	}

	// Step 1: preconditions.
	var idempotentOK bool
	if err := step("preconditions", func() error {
		// Idempotency: domain already exists -> probe; pass = journaled ok
		// (executor re-reports); fail = the delete body just ran via step()
		// failure? No — handle inline: probe-pass short-circuits, probe-fail
		// tears down and rebuilds (never patch a half-built VM).
		st, derr := d.Virt.DomState(ctx, domain)
		if derr == nil && st != "" {
			if perr := d.Probe.WaitSSHReady(ctx, domain, vmIP, 15*time.Second); perr == nil {
				idempotentOK = true
				return nil
			}
			if cerr := deleteBody(ctx, d, p.VMName, p.SSHPort, mac, vmIP); cerr != nil {
				return fmt.Errorf("redelivered CREATE: rebuild teardown failed: %w", cerr)
			}
		} else if derr != nil && !errors.Is(derr, virtshim.ErrDomainMissing) {
			return derr
		}
		if p.GPUPCIAddress != "" {
			if _, ok := d.Cfg.GPUSlot(p.GPUPCIAddress); !ok {
				return fmt.Errorf("gpu %s not in agent config", p.GPUPCIAddress)
			}
		}
		if !d.ImageOK(p.ImageVersion) {
			return fmt.Errorf("image %s not present/verified", p.ImageVersion)
		}
		free, ferr := d.DiskFree()
		if ferr != nil {
			return ferr
		}
		if need := float64(p.DiskGB)/4 + 20; free < need {
			return fmt.Errorf("disk headroom: %.1f GB free < required %.1f GB", free, need)
		}
		if p.SSHPort < d.PortBlockStart || p.SSHPort >= d.PortBlockStart+d.PortBlockSize {
			return fmt.Errorf("ssh_port %d outside block [%d,%d)", p.SSHPort, d.PortBlockStart, d.PortBlockStart+d.PortBlockSize)
		}
		return templates.ValidateSSHKey(p.SSHPublicKey)
	}); err != nil {
		return wire.CreateDetail{}, err
	}
	if idempotentOK {
		return wire.CreateDetail{VMIP: vmIP, MAC: mac, HostKeyFingerprints: d.Probe.Keyscan(ctx, vmIP)}, nil
	}

	ws := d.workspace(p.VMName)
	diskPath := filepath.Join(ws, "disk.qcow2")
	dataDiskPath := filepath.Join(ws, "data.qcow2") // only created when DataDiskGB > 0
	seedPath := filepath.Join(ws, "seed.iso")
	nvramPath := filepath.Join(ws, "nvram.fd")
	xmlPath := filepath.Join(ws, "domain.xml")

	// Step 2: workspace. 0711 (traversable, not listable) so the UNPRIVILEGED
	// libvirt-qemu process (H2) can reach the per-VM disk/seed/nvram; libvirt's
	// dynamic ownership chowns the files themselves. 0700 broke `virsh start`
	// with "Permission denied" on real (non-root-qemu) hosts.
	if err := step("workspace", func() error {
		if err := os.MkdirAll(ws, 0o711); err != nil {
			return err
		}
		return os.Chmod(ws, 0o711) // guarantee 0711 regardless of the agent's umask
	}); err != nil {
		return wire.CreateDetail{}, err
	}
	// Step 3: overlay (D4 — golden never written).
	if err := step("overlay", func() error {
		return d.Virt.QemuImgOverlay(ctx, d.ImagePath(p.ImageVersion), diskPath, p.DiskGB)
	}); err != nil {
		return wire.CreateDetail{}, err
	}
	// Step 3b: data-volume (optional). A blank standalone qcow2 attached at vdb
	// that the renter LUKS-encrypts from inside the guest with their own
	// passphrase (delivered over SSH, never through the host). The host stores
	// only ciphertext. Absent when DataDiskGB == 0 (domain renders as before).
	// Cleaned up with the workspace by the delete body — no separate teardown.
	if p.DataDiskGB > 0 {
		if err := step("data-volume", func() error {
			return d.Virt.QemuImgCreate(ctx, dataDiskPath, p.DataDiskGB)
		}); err != nil {
			return wire.CreateDetail{}, err
		}
	}
	// Step 4: seed (3 variables only; H8 re-checked inside RenderSeed).
	if err := step("seed", func() error {
		userData, metaData, rerr := templates.RenderSeed(p.VMName, p.SSHPublicKey)
		if rerr != nil {
			return rerr
		}
		udPath := filepath.Join(ws, "user-data")
		mdPath := filepath.Join(ws, "meta-data")
		if werr := os.WriteFile(udPath, userData, 0o600); werr != nil {
			return werr
		}
		if werr := os.WriteFile(mdPath, metaData, 0o600); werr != nil {
			return werr
		}
		return d.Virt.CloudLocalds(ctx, seedPath, udPath, mdPath)
	}); err != nil {
		return wire.CreateDetail{}, err
	}
	// Step 5: nvram (per-VM OVMF vars copy).
	if err := step("nvram", func() error { return copyFile(d.NVRAMSource, nvramPath) }); err != nil {
		return wire.CreateDetail{}, err
	}
	// Step 6: dhcp-reservation (deterministic MAC -> reserved IP; never lease-sniffing, R-22).
	if err := step("dhcp-reservation", func() error {
		if err := d.Virt.NetUpdateDHCPHost(ctx, "add", mac, vmIP); err != nil {
			return err
		}
		// Free a prior instance's lingering lease on this reserved IP (same GPU
		// slot reused within the DHCP lease window) so the new VM gets vmIP and
		// not a dynamic IP (which would trip the R-23 domifaddr check).
		return d.Virt.ReleaseStaleLease(ctx, vmIP, mac)
	}); err != nil {
		return wire.CreateDetail{}, err
	}
	// Step 7: define + autostart (R-34) + start.
	if err := step("define-start", func() error {
		// DEV-ONLY: render a non-GPU domain when DevNoPassthrough is set; the IP
		// above is already derived from the GPU slot, so instances stay
		// distinct. Production (zero value) renders the allocated hostdev.
		gpuForRender := p.GPUPCIAddress
		if d.DevNoPassthrough {
			gpuForRender = ""
		}
		var audio, romFile string
		if gpuForRender != "" {
			for _, g := range d.Cfg.GPUs {
				if g.PCIAddress == gpuForRender {
					audio = g.AudioPCIAddress
					romFile = g.ROMFile
				}
			}
		}
		dataForRender := ""
		if p.DataDiskGB > 0 {
			dataForRender = dataDiskPath
		}
		xml, rerr := templates.RenderDomainXML(templates.DomainParams{
			InstanceID: p.VMName, VCPUs: p.VCPUs, RAMMB: p.RAMMB,
			DiskPath: diskPath, DataDiskPath: dataForRender, SeedPath: seedPath, NVRAMPath: nvramPath, MAC: mac,
			GPUPCIAddress: gpuForRender, AudioPCIAddress: audio, GPUROMFile: romFile,
		})
		if rerr != nil {
			return rerr
		}
		if werr := os.WriteFile(xmlPath, xml, 0o600); werr != nil {
			return werr
		}
		if derr := d.Virt.DefineValidate(ctx, xmlPath); derr != nil {
			return derr
		}
		if aerr := d.Virt.Autostart(ctx, domain); aerr != nil {
			return aerr
		}
		return d.Virt.Start(ctx, domain)
	}); err != nil {
		return wire.CreateDetail{}, err
	}
	// Step 8: dnat (atomic add; PORT_CONFLICT guard inside the manager).
	if err := step("dnat", func() error { return d.Net.AddInstance(ctx, p.SSHPort, vmIP) }); err != nil {
		return wire.CreateDetail{}, err
	}
	// Step 9: ssh-ready (banner at the RESERVED IP; R-23 mismatch rejects).
	if err := step("ssh-ready", func() error {
		return d.Probe.WaitSSHReady(ctx, domain, vmIP, d.sshDeadline())
	}); err != nil {
		return wire.CreateDetail{}, err
	}
	// Step 10: keyscan (non-fatal if empty).
	if err := d.J.Step(commandID, "keyscan"); err != nil {
		return wire.CreateDetail{}, &StepError{Step: "keyscan", Err: err}
	}
	fps := d.Probe.Keyscan(ctx, vmIP)
	// Step 11 (report) is the executor's: journal ok + resultq POST.
	return wire.CreateDetail{VMIP: vmIP, MAC: mac, HostKeyFingerprints: fps}, nil
}

// Delete runs the tolerant DELETE body (§3.2.3): every step tolerates
// absence; the port dies before the VM. Idempotent by construction.
func Delete(ctx context.Context, d Deps, commandID string, p wire.DeletePayload) error {
	if d.J != nil && commandID != "" {
		if err := d.J.Step(commandID, "delete-body"); err != nil {
			return &StepError{Step: "delete-body", Err: err}
		}
	}
	mac, _ := templates.MACFor(p.VMName) // bad UUID -> empty mac; unreserve skipped
	vmIP := ""
	// Best-effort IP recovery for unreserve: derive from any configured GPU is
	// impossible post-hoc; tolerate by deleting reservation by MAC only.
	return deleteBody(ctx, d, p.VMName, p.SSHPort, mac, vmIP)
}

// deleteBody is shared by DELETE_VM and the CREATE failure contract.
func deleteBody(ctx context.Context, d Deps, vmName string, sshPort int, mac, vmIP string) error {
	domain := "nh-" + vmName
	var errs []error
	// 1. dnat-remove (atomic rebuild without the port).
	if sshPort > 0 {
		if err := d.Net.RemoveInstance(ctx, sshPort); err != nil {
			errs = append(errs, fmt.Errorf("dnat-remove: %w", err))
		}
	}
	// 2. destroy (tolerate not-running/missing).
	if err := d.Virt.Destroy(ctx, domain); err != nil && !isAbsence(err) {
		errs = append(errs, fmt.Errorf("destroy: %w", err))
	}
	// 3. undefine --nvram (tolerate missing).
	if err := d.Virt.UndefineNVRAM(ctx, domain); err != nil && !isAbsence(err) {
		errs = append(errs, fmt.Errorf("undefine: %w", err))
	}
	// 4. dhcp-unreserve (tolerate missing).
	if mac != "" {
		if err := d.Virt.NetUpdateDHCPHost(ctx, "delete", mac, vmIP); err != nil && !isAbsence(err) {
			errs = append(errs, fmt.Errorf("dhcp-unreserve: %w", err))
		}
	}
	// 5. rm -rf workspace (plain rm — disclosed).
	if err := os.RemoveAll(d.workspace(vmName)); err != nil {
		errs = append(errs, fmt.Errorf("workspace: %w", err))
	}
	return errors.Join(errs...)
}

// Reboot (§3.3): running -> virsh reset (power-pull); shut off -> start
// (Force-reboot doubles as power-on); missing -> error vm-missing. Probe
// failure = error ssh-not-ready with NO cleanup — customer disk untouched.
func Reboot(ctx context.Context, d Deps, commandID string, p wire.RebootPayload, vmIP string) error {
	domain := "nh-" + p.VMName
	if err := d.J.Step(commandID, "reboot"); err != nil {
		return &StepError{Step: "reboot", Err: err}
	}
	st, err := d.Virt.DomState(ctx, domain)
	if errors.Is(err, virtshim.ErrDomainMissing) {
		return fmt.Errorf("vm-missing")
	}
	if err != nil {
		return err
	}
	switch st {
	case "running":
		if err := d.Virt.Reset(ctx, domain); err != nil {
			return err
		}
	default: // shut off and friends
		if err := d.Virt.Start(ctx, domain); err != nil {
			return err
		}
	}
	if err := d.Probe.WaitSSHReady(ctx, domain, vmIP, d.sshDeadline()); err != nil {
		return fmt.Errorf("ssh-not-ready: %w", err) // NO cleanup, by contract
	}
	return nil
}

func isAbsence(err error) bool {
	if errors.Is(err, virtshim.ErrDomainMissing) {
		return true
	}
	if err == nil {
		return false
	}
	for _, sig := range []string{"domain is not running", "Domain not found", "failed to get domain", "no matching", "not found"} {
		if strings.Contains(err.Error(), sig) {
			return true
		}
	}
	return false
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o600)
}
