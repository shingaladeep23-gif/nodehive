# m4a0-gpu-spike.ps1 - NodeHive M4A-0 GPU feasibility spike kit (consent-gated).
#
# Converts the M4A-0 spike from a manual research project into one scripted,
# reversible run on a candidate Windows host. It CHANGES HOST STATE (dismounts
# the GPU from Windows / creates a Hyper-V VM) only after explicit consent,
# and everything it does is undoable (-Rollback).
#
# Paths (design/execution/ceilings-to-yes.md C2b/C2c):
#   A) DDA whole-GPU: Set-VM MMIO -> Dismount-VMHostAssignableDevice -Force ->
#      Add-VMAssignableDevice -> boot Ubuntu guest. Note: our guests are
#      UBUNTU - the Linux NVIDIA driver (465+) has no VM block, so no guest
#      registry unlock is needed (RmGpuVmMode is a Windows-guest concern).
#   B) GPU-P single 100% partition: Add-VMGpuPartitionAdapter with min=max=
#      optimal=100% - effectively whole-GPU for SSH/CUDA, no dismount, no
#      second-GPU requirement (the laptop-friendly cell). Ubuntu guest needs
#      the dxgkrnl DKMS module (https://github.com/staralt/dxgkrnl-dkms).
#
# Usage (elevated PowerShell, Windows Pro/Enterprise/Server + Hyper-V):
#   .\m4a0-gpu-spike.ps1 -Check                 # read-only readiness report
#   .\m4a0-gpu-spike.ps1 -Path DDA  -VMName nh-spike -UbuntuISO C:\iso\ubuntu.iso
#   .\m4a0-gpu-spike.ps1 -Path GPUP -VMName nh-spike -UbuntuISO C:\iso\ubuntu.iso
#   .\m4a0-gpu-spike.ps1 -Rollback -VMName nh-spike   # undo everything
#
# Verdict = nvidia-smi inside the guest. The script prints a report block to
# paste into design/execution/ceilings-to-yes.md.
[CmdletBinding()]
param(
    [switch]$Check,
    [ValidateSet('DDA','GPUP')][string]$Path,
    [string]$VMName = 'nh-spike',
    [string]$UbuntuISO,
    [switch]$Rollback,
    [switch]$IUnderstandAndConsent   # non-interactive consent for automation
)
$ErrorActionPreference = 'Stop'

function Say([string]$m) { Write-Host "== $m" }
function Fail([string]$m) { Write-Host "SPIKE BLOCKED: $m" -ForegroundColor Red; exit 1 }

# ---- readiness (read-only) ----------------------------------------------------
function Get-Readiness {
    $os = (Get-CimInstance Win32_OperatingSystem).Caption
    $hv = $false
    try { $hv = (Get-WindowsOptionalFeature -Online -FeatureName Microsoft-Hyper-V).State -eq 'Enabled' } catch {}
    $assignable = @()
    $iommu = 'unknown'
    if (Get-Command Get-VMHostAssignableDevice -ErrorAction SilentlyContinue) {
        try { $assignable = @(Get-VMHostAssignableDevice); $iommu = 'active' }
        catch { $iommu = 'inactive-or-denied' }
    }
    $gpus = Get-PnpDevice -Class Display -Status OK
    [pscustomobject]@{ OS=$os; HyperV=$hv; IOMMU=$iommu; GPUs=$gpus; Assignable=$assignable }
}

$r = Get-Readiness
Say "OS: $($r.OS) | Hyper-V: $($r.HyperV) | IOMMU: $($r.IOMMU)"
$r.GPUs | ForEach-Object { Say "GPU: $($_.FriendlyName)" }

if ($Check -or (-not $Path -and -not $Rollback)) {
    if ($r.OS -match 'Home')  { Say "VERDICT: Home edition - no Hyper-V. Lanes: Pro upgrade, or host on Linux (driver 465+ has no VM block)." }
    if (-not $r.HyperV)       { Say "Hyper-V off. Enable (one reboot): DISM /Online /Enable-Feature /FeatureName:Microsoft-Hyper-V /All" }
    if ($r.IOMMU -ne 'active'){ Say "IOMMU not confirmed active - enable VT-d/AMD-Vi in UEFI for the DDA path (GPU-P does not need the dismount)." }
    Say "Read-only check complete. Re-run with -Path DDA or -Path GPUP to execute."
    exit 0
}

# ---- consent gate ---------------------------------------------------------------
if (-not $IUnderstandAndConsent) {
    Write-Host @"

  CONSENT REQUIRED - this run will (reversibly) change this machine:
   - create a Hyper-V VM '$VMName' with 8 GB RAM / 4 vCPU / 64 GB disk
$(if ($Path -eq 'DDA') { "   - DISMOUNT your NVIDIA GPU from Windows (your display may move to the iGPU)