//go:build windows

package hvshim

import (
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"strings"

	"nodehive/agent/internal/run"
	"nodehive/agent/internal/virtshim"
	"nodehive/agent/internal/wincmd"
)

// Exec is the exec layer this package's doc comment promises: it turns the
// pure []wincmd.Cmd builders above into real Hyper-V calls through run.Runner
// and implements pipeline.Virt/reconciler.Virt — the Windows analogue of
// virtshim.Shim. SwitchName is the internal vSwitch winnet.SetupSwitch
// already created.
type Exec struct {
	Run        run.Runner
	SwitchName string
}

func (e *Exec) runOne(ctx context.Context, c wincmd.Cmd) (string, error) {
	name, args := c.Argv()
	out, _, err := e.Run(ctx, name, args...)
	return out, err
}

func (e *Exec) runAll(ctx context.Context, cmds []wincmd.Cmd) error {
	for _, c := range cmds {
		if _, err := e.runOne(ctx, c); err != nil {
			return err
		}
	}
	return nil
}

// DomState mirrors virtshim.Shim.DomState: a Get-VM "unable to find"/"does
// not exist" error becomes the shared virtshim.ErrDomainMissing sentinel —
// hvshim.MapState's documented contract, reused rather than a new Windows
// sentinel so pipeline.go's errors.Is checks work unchanged on either OS.
func (e *Exec) DomState(ctx context.Context, name string) (string, error) {
	out, err := e.runOne(ctx, QueryState(name))
	if err != nil {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "unable to find") || strings.Contains(msg, "does not exist") || strings.Contains(msg, "cannot find") {
			return "", virtshim.ErrDomainMissing
		}
		return "", err
	}
	state, ok := MapState(out)
	if !ok {
		return "", nil // transitional; caller re-polls, same as an empty virsh domstate line
	}
	return state, nil
}

// ListDomains returns nh-* VM names; runningOnly filters to Hyper-V's
// "Running" state (the heartbeat running_vms[] source, matching virtshim.Shim.ListDomains).
func (e *Exec) ListDomains(ctx context.Context, runningOnly bool) ([]string, error) {
	stmt := "Get-VM | Select-Object -ExpandProperty Name"
	if runningOnly {
		stmt = "Get-VM | Where-Object { $_.State -eq 'Running' } | Select-Object -ExpandProperty Name"
	}
	out, err := e.runOne(ctx, wincmd.Raw(stmt))
	if err != nil {
		return nil, err
	}
	var doms []string
	for _, line := range strings.Split(out, "\n") {
		if n := strings.TrimSpace(line); strings.HasPrefix(n, "nh-") {
			doms = append(doms, n)
		}
	}
	return doms, nil
}

// DomIfAddr satisfies probe.DomIfAddrFunc (WGWIN-1 §3.1) — the Hyper-V
// analogue of `virsh domifaddr`, the R-23 cross-check that stops
// WaitSSHReady trusting a guest-reported address that doesn't match what
// the host itself reserved. Do not drop this check even though Hyper-V's
// query shape differs from libvirt's (Kelly's brief §3.1): an unreserved
// address is a spoof signal here exactly as much as it is on Linux.
func (e *Exec) DomIfAddr(ctx context.Context, domain string) (string, error) {
	stmt := "(Get-VMNetworkAdapter -VMName " + wincmd.Quote(domain) +
		").IPAddresses | Where-Object { $_ -notmatch ':' }" // IPv4 only, matching vmIP's shape
	out, err := e.runOne(ctx, wincmd.Raw(stmt))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		if ip := strings.TrimSpace(line); ip != "" {
			return ip, nil // first IPv4 address; a guest has exactly one NIC
		}
	}
	return "", nil // no address yet — WaitSSHReady's caller treats this as "keep polling"
}

// domainXML is the minimal subset of templates.RenderDomainXML's output this
// adapter needs. pipeline.Create (OS-agnostic) always renders full libvirt
// XML and hands DefineValidate its path; on Windows there is no libvirt to
// validate against, so DefineValidate instead parses back the handful of
// fields hvshim.VMSpec needs and drives Hyper-V directly. This keeps
// pipeline.go itself free of any Windows-specific branch.
type domainXML struct {
	Name   string `xml:"name"`
	Memory struct {
		Unit  string `xml:"unit,attr"`
		Value int64  `xml:",chardata"`
	} `xml:"memory"`
	VCPU struct {
		Value int `xml:",chardata"`
	} `xml:"vcpu"`
	Devices struct {
		Disks []struct {
			Device string `xml:"device,attr"`
			Target struct {
				Dev string `xml:"dev,attr"`
			} `xml:"target"`
			Source struct {
				File string `xml:"file,attr"`
			} `xml:"source"`
		} `xml:"disk"`
	} `xml:"devices"`
}

// vmSpecFromDomainXML rebuilds the VMSpec hvshim needs from the rendered
// domain.xml — pipeline.Virt.DefineValidate's only input is the xmlPath, and
// templates.RenderDomainXML already put every field CreateVM/DefineVM need
// into that file (<name>, <memory unit='MiB'>, <vcpu>, the vda disk, the
// cdrom seed), so this is a compatibility shim, not fresh derivation: the
// pipeline stays OS-agnostic; only this function knows Hyper-V wants a struct
// instead of a file path. VHDPath is NOT (re)created here — the pipeline's
// earlier "overlay" step (QemuImgOverlay) already made it.
//
// NOTE: the optional data disk (vdb, DataDiskPath) and GPU DDA passthrough
// are not attached by this adapter — GPU assignment is a separate AssignGPU
// step with no pipeline.Virt hook yet, and multi-disk Windows guests are
// unexercised without M4A-0 hardware. Both are explicit, commented gaps, not
// silent omissions.
func vmSpecFromDomainXML(xmlPath, switchName string) (VMSpec, error) {
	data, err := os.ReadFile(xmlPath)
	if err != nil {
		return VMSpec{}, err
	}
	var dx domainXML
	if err := xml.Unmarshal(data, &dx); err != nil {
		return VMSpec{}, fmt.Errorf("parse domain.xml for hyper-v: %w", err)
	}
	if dx.Memory.Unit != "" && dx.Memory.Unit != "MiB" {
		return VMSpec{}, fmt.Errorf("domain.xml memory unit %q unsupported (want MiB)", dx.Memory.Unit)
	}
	spec := VMSpec{
		Name:       "nh-" + strings.TrimPrefix(dx.Name, "nh-"),
		SwitchName: switchName,
		VCPUs:      dx.VCPU.Value,
		RAMBytes:   dx.Memory.Value * 1024 * 1024,
	}
	for _, d := range dx.Devices.Disks {
		switch {
		case d.Device == "disk" && d.Target.Dev == "vda":
			spec.VHDPath = d.Source.File
		case d.Device == "cdrom":
			spec.SeedISOPath = d.Source.File
		}
	}
	if spec.VHDPath == "" || spec.SeedISOPath == "" {
		return VMSpec{}, fmt.Errorf("domain.xml missing vda disk or seed cdrom source")
	}
	if spec.VCPUs == 0 || spec.RAMBytes == 0 {
		return VMSpec{}, fmt.Errorf("domain.xml missing vcpu/memory")
	}
	return spec, nil
}

// DefineValidate adapts pipeline.Virt's libvirt-XML contract onto Hyper-V:
// the VHD already exists (QemuImgOverlay ran first), so this only needs
// DefineVM's New-VM/Set-VMProcessor/Set-VMMemory/Add-VMDvdDrive/
// Set-VMFirmware sequence. name/vcpus/ram are recovered from the rendered
// XML per vmSpecFromDomainXML's contract.
func (e *Exec) DefineValidate(ctx context.Context, xmlPath string) error {
	spec, err := vmSpecFromDomainXML(xmlPath, e.SwitchName)
	if err != nil {
		return err
	}
	return e.runAll(ctx, DefineVM(spec))
}

func (e *Exec) Autostart(ctx context.Context, name string) error {
	_, err := e.runOne(ctx, wincmd.PS("Set-VM", "-Name", name, "-AutomaticStartAction", "Start"))
	return err
}

func (e *Exec) Start(ctx context.Context, name string) error {
	_, err := e.runOne(ctx, StartVM(name))
	return err
}

func (e *Exec) Destroy(ctx context.Context, name string) error {
	_, err := e.runOne(ctx, StopVM(name))
	return err
}

func (e *Exec) UndefineNVRAM(ctx context.Context, name string) error {
	_, err := e.runOne(ctx, RemoveVM(name))
	return err
}

func (e *Exec) Reset(ctx context.Context, name string) error {
	_, err := e.runOne(ctx, RebootVM(name))
	return err
}

// NetUpdateDHCPHost/ReleaseStaleLease are libvirt's static-DHCP-reservation
// step (pipeline.Create's "dhcp-reservation" step). Hyper-V has no analogue
// here: the guest's IP comes from the cloud-init seed's network-config, not a
// host DHCP reservation, so by the time this would run the reservation it
// represents is already satisfied by construction. Success no-op — the same
// treatment winNetStub.SetAll(nil) already gives the reconciler's
// no-tenants steady state.
func (e *Exec) NetUpdateDHCPHost(ctx context.Context, op, mac, ip string) error { return nil }
func (e *Exec) ReleaseStaleLease(ctx context.Context, ip, keepMAC string) error { return nil }

// QemuImgOverlay is the differencing-disk step (pipeline.Create's "overlay"
// step, run BEFORE DefineValidate — see DefineVM's doc comment). sizeGB is
// accepted for interface parity but unused: a Hyper-V differencing VHD always
// inherits its parent's virtual size, unlike qemu-img's explicit -b + size.
func (e *Exec) QemuImgOverlay(ctx context.Context, backing, dst string, sizeGB int) error {
	_, err := e.runOne(ctx, wincmd.PS("New-VHD", "-Path", dst, "-ParentPath", backing, "-Differencing"))
	return err
}

// QemuImgCreate makes the renter's blank data volume: a dynamically-expanding
// standalone VHDX, the Hyper-V analogue of a blank qcow2 the guest
// LUKS-encrypts from the inside (host stores only ciphertext either way).
func (e *Exec) QemuImgCreate(ctx context.Context, dst string, sizeGB int) error {
	_, err := e.runOne(ctx, wincmd.PS("New-VHD", "-Path", dst, "-SizeBytes", fmt.Sprintf("%dGB", sizeGB), "-Dynamic"))
	return err
}

// CloudLocalds builds the NoCloud seed ISO cloud-init expects (label "cidata",
// exactly user-data + meta-data at its root) via SeedISOScript — see that
// function's doc comment for why this needs a COM-interop helper instead of a
// single cmdlet.
func (e *Exec) CloudLocalds(ctx context.Context, seedISO, userData, metaData string) error {
	_, err := e.runOne(ctx, wincmd.Raw(SeedISOScript(seedISO, userData, metaData)))
	return err
}
