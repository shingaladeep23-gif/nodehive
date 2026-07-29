// Package hvshim builds the Hyper-V VM-lifecycle commands (M4A-2) — the Windows
// analogue of the Linux virtshim (virsh/qemu-img). It is the *pure* half: every
// function returns a deterministic []wincmd.Cmd (or a state mapping) with no I/O,
// so the command content is unit-tested on any OS, exactly like virtshim's
// builders. The //go:build windows exec layer that runs these through
// run.Runner and implements pipeline.Virt/reconciler.Virt is the remaining
// M4A-2 live work; it adds no new string logic.
//
// Fidelity notes carried from Microsoft's DDA deployment guide and the proven
// Linux CREATE pipeline — the exact cmdlet arguments (SecureBoot template, MMIO
// window) are the M4A-0 tuning knobs this scaffold exists to make concrete and
// reviewable before there is qualified hardware to run them on.
package hvshim

import (
	"fmt"
	"strings"

	"nodehive/agent/internal/wincmd"
)

// VMSpec is the desired Hyper-V Gen2 guest — the Windows analogue of the libvirt
// domain the Linux agent renders (templates.DomainParams). GPU-agnostic on
// purpose: DDA is layered on afterwards by AssignGPU, so a VM can be built and
// SSH-proven before the GPU is introduced (M4A-2: "non-GPU guest first, then
// DDA"; the same order as Linux TE-1 → TE-1b).
type VMSpec struct {
	Name          string // "nh-<uuid>": the VM name == the libvirt domain name the control plane already knows
	VCPUs         int
	RAMBytes      int64
	VHDPath       string // per-VM differencing child disk
	ParentVHDPath string // golden image, the read-only differencing parent (D4: golden is never written)
	SeedISOPath   string // cloud-init NoCloud seed, attached as a (non-bootable) DVD
	SwitchName    string // the internal vSwitch winnet owns
}

// CreateVM returns the ordered sequence that DEFINES (does not start) the Gen2
// VM: a differencing disk off the golden parent (the qemu-img overlay analogue —
// golden stays read-only), the VM on the internal switch, fixed CPU/RAM (whole-
// VM, no ballooning; Set-VMMemory -DynamicMemoryEnabled $false is the analogue of
// libvirt <memoryBacking><locked/>), the cloud-init seed as a DVD, and the
// Linux-friendly Secure Boot template. The seed is a NoCloud data ISO (not El
// Torito bootable), so Gen2 firmware falls through to the VHD — no boot-order
// juggling needed.
func CreateVM(s VMSpec) []wincmd.Cmd {
	cmds := []wincmd.Cmd{wincmd.PS("New-VHD", "-Path", s.VHDPath, "-ParentPath", s.ParentVHDPath, "-Differencing")}
	return append(cmds, DefineVM(s)...)
}

// DefineVM is CreateVM minus the differencing-disk step: the VHD at
// s.VHDPath is assumed to already exist. This is what the exec layer's
// DefineValidate calls — the pipeline's own "overlay" step (pipeline.Virt.
// QemuImgOverlay) already created the differencing disk one step earlier, so
// DefineValidate must not repeat New-VHD against a path that's already there.
func DefineVM(s VMSpec) []wincmd.Cmd {
	return []wincmd.Cmd{
		wincmd.PS("New-VM", "-Name", s.Name, "-Generation", "2",
			"-MemoryStartupBytes", fmt.Sprint(s.RAMBytes),
			"-VHDPath", s.VHDPath, "-SwitchName", s.SwitchName),
		wincmd.PS("Set-VMProcessor", "-VMName", s.Name, "-Count", fmt.Sprint(s.VCPUs)),
		wincmd.PS("Set-VMMemory", "-VMName", s.Name, "-DynamicMemoryEnabled", "$false"),
		wincmd.PS("Add-VMDvdDrive", "-VMName", s.Name, "-Path", s.SeedISOPath),
		// Ubuntu's shim is signed by the Microsoft UEFI CA, not the default Windows
		// template — the classic "Linux guest won't boot under Secure Boot" trap.
		// M4A-0 may flip this to `-EnableSecureBoot Off` per distro.
		wincmd.PS("Set-VMFirmware", "-VMName", s.Name,
			"-EnableSecureBoot", "On", "-SecureBootTemplate", "MicrosoftUEFICertificateAuthority"),
	}
}

// AssignGPU returns the DDA sequence that hands the whole physical GPU at
// locationPath to the VM: size the VM's MMIO window + force the TurnOff stop
// action (DDA forbids Save), dismount the device from the host, then attach it.
// locationPath is the PnP LocationPath gpudetect already collects (e.g.
// "PCIROOT(0)#PCI(0100)#PCI(0000)"); its parens and '#' are exactly why wincmd
// quotes it. highMMIOMB sizes the high MMIO window — GPUs need far more than the
// ~512 MB default (rule of thumb: a bit above VRAM), an M4A-0 tuning knob.
func AssignGPU(vmName, locationPath string, highMMIOMB int) []wincmd.Cmd {
	return []wincmd.Cmd{
		wincmd.PS("Set-VM", "-Name", vmName, "-AutomaticStopAction", "TurnOff"),
		wincmd.PS("Set-VM", "-Name", vmName, "-GuestControlledCacheTypes", "$true",
			"-LowMemoryMappedIoSpace", "3Gb", "-HighMemoryMappedIoSpace", fmt.Sprintf("%dMb", highMMIOMB)),
		wincmd.PS("Dismount-VMHostAssignableDevice", "-LocationPath", locationPath, "-Force"),
		wincmd.PS("Add-VMAssignableDevice", "-LocationPath", locationPath, "-VMName", vmName),
	}
}

// UnassignGPU reverses AssignGPU: detach from the VM, return the GPU to the host.
// Best-effort on teardown (mirrors the tolerant Linux delete body) — the exec
// layer ignores "not assigned"/"already mounted".
func UnassignGPU(vmName, locationPath string) []wincmd.Cmd {
	return []wincmd.Cmd{
		wincmd.PS("Remove-VMAssignableDevice", "-LocationPath", locationPath, "-VMName", vmName),
		wincmd.PS("Mount-VMHostAssignableDevice", "-LocationPath", locationPath),
	}
}

// StartVM powers the VM on (virsh start).
func StartVM(name string) wincmd.Cmd { return wincmd.PS("Start-VM", "-Name", name) }

// StopVM is the power-pull (virsh destroy analogue): -TurnOff, not a graceful shutdown.
func StopVM(name string) wincmd.Cmd { return wincmd.PS("Stop-VM", "-Name", name, "-TurnOff", "-Force") }

// RebootVM is the hard reset (virsh reset analogue, §3.3 running-branch).
func RebootVM(name string) wincmd.Cmd { return wincmd.PS("Restart-VM", "-Name", name, "-Force") }

// RemoveVM deletes the VM definition only (virsh undefine analogue); the per-VM
// VHDs die with the pipeline's workspace rm, exactly as on Linux.
func RemoveVM(name string) wincmd.Cmd { return wincmd.PS("Remove-VM", "-Name", name, "-Force") }

// QueryState returns the command whose stdout MapState parses.
func QueryState(name string) wincmd.Cmd {
	return wincmd.Raw("(Get-VM -Name " + wincmd.Quote(name) + ").State")
}

// MapState maps a Hyper-V VM state (the stdout of QueryState) to the literal
// reconciler vocabulary the whole control plane already speaks: "running" /
// "shut off" — the same strings virsh emits and reconciler.go matches. A missing
// VM is NOT handled here: the exec layer turns a Get-VM "unable to find" error
// into virtshim.ErrDomainMissing, exactly like virtshim.DomState. ok=false marks
// a transitional/unknown state the caller should re-poll rather than act on.
func MapState(hyperV string) (state string, ok bool) {
	switch strings.TrimSpace(hyperV) {
	case "Running":
		return "running", true
	case "Off":
		return "shut off", true
	case "Saved", "Paused":
		return "shut off", true // powered-down for reconcile/reboot purposes
	default:
		return "", false // Starting/Stopping/Saving/… — transitional or unknown
	}
}

// SeedISOScript returns the single PowerShell statement that builds a
// cloud-init NoCloud seed ISO (volume label "cidata", containing exactly
// user-data + meta-data at its root — nothing else, so cloud-init's datasource
// scan doesn't pick up stray files) from userDataPath/metaDataPath, written to
// isoPath. Windows ships no cloud-localds; this drives the in-box IMAPI2FS COM
// API instead. Verified end-to-end on a live Windows box (built, mounted,
// label + file contents read back correctly) — the one piece of this package
// that needed runtime proof rather than just unit coverage, since IMAPI2FS's
// ImageStream is a raw COM IStream with no .NET Read overload PowerShell can
// call directly; the embedded NHIso.Create C# helper (added once via
// Add-Type) is the marshalling shim that makes the byte copy possible at all.
func SeedISOScript(isoPath, userDataPath, metaDataPath string) string {
	const helper = `if (-not ('NHIso' -as [type])) { Add-Type -TypeDefinition @'
using System;
using System.IO;
using System.Runtime.InteropServices;
using System.Runtime.InteropServices.ComTypes;
public class NHIso {
  public static void Create(string path, object streamObj, int blockSize, int totalBlocks) {
    var stream = (IStream)streamObj;
    var fs = new FileStream(path, FileMode.Create, FileAccess.Write);
    var buf = new byte[blockSize];
    IntPtr pcbRead = Marshal.AllocHGlobal(sizeof(int));
    try {
      for (int i = 0; i < totalBlocks; i++) {
        stream.Read(buf, blockSize, pcbRead);
        fs.Write(buf, 0, blockSize);
      }
    } finally {
      Marshal.FreeHGlobal(pcbRead);
    }
    fs.Flush();
    fs.Close();
  }
}
'@ }`
	return helper + "; " +
		"$stage = (Join-Path $env:TEMP ([System.Guid]::NewGuid())); " +
		"New-Item -ItemType Directory -Path $stage | Out-Null; " +
		"Copy-Item " + wincmd.Quote(userDataPath) + " (Join-Path $stage 'user-data'); " +
		"Copy-Item " + wincmd.Quote(metaDataPath) + " (Join-Path $stage 'meta-data'); " +
		"$fsi = New-Object -ComObject IMAPI2FS.MsftFileSystemImage; " +
		"$fsi.VolumeName = 'cidata'; " +
		"$fsi.FileSystemsToCreate = 3; " +
		"$fsi.Root.AddTree($stage, $false); " +
		"$result = $fsi.CreateResultImage(); " +
		"[NHIso]::Create(" + wincmd.Quote(isoPath) + ", $result.ImageStream, 2048, $result.TotalBlocks); " +
		"Remove-Item $stage -Recurse -Force"
}
