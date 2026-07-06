# write-ubuntu-usb.ps1 - RUN AS ADMINISTRATOR. Writes the Ubuntu ISO to the SanDisk
# USB stick (DESTRUCTIVE: erases the whole stick). Safe by construction: it targets
# ONLY a removable USB disk of ~50-130 GB that is NOT the system/boot disk and whose
# name matches SanDisk; it aborts if the match is ambiguous. The Ubuntu ISO is
# isohybrid, so a raw write produces a UEFI-bootable stick.
#
# Run:  right-click -> "Run with PowerShell" (accept the UAC prompt), OR from an
#       elevated PowerShell:  powershell -ExecutionPolicy Bypass -File write-ubuntu-usb.ps1
param(
  [string]$Iso    = "D:\ubuntu-24.04.4-desktop-amd64.iso",
  [string]$Sha256 = "3a4c9877b483ab46d7c3fbe165a0db275e1ae3cfe56a5657e5a47c2f99a99d1e",
  [switch]$Force   # bypass the SanDisk-name guard (only if the name differs)
)
$ErrorActionPreference = 'Stop'
function Die($m){ Write-Host "FAIL: $m" -ForegroundColor Red; exit 1 }
function Ok($m){ Write-Host "OK: $m" -ForegroundColor Green }

if (-not ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
  Die "must run as Administrator (right-click -> Run with PowerShell, accept UAC)"
}
if (-not (Test-Path $Iso)) { Die "ISO not found: $Iso" }

Write-Host "Verifying ISO SHA256..."
$h = (Get-FileHash -Algorithm SHA256 -Path $Iso).Hash.ToLower()
if ($h -ne $Sha256.ToLower()) { Die "checksum MISMATCH`n  got  $h`n  want $Sha256" }
Ok "checksum matches the official Ubuntu SHA256"

# --- safe target identification -------------------------------------------------
$cand = Get-Disk | Where-Object { $_.BusType -eq 'USB' -and -not $_.IsBoot -and -not $_.IsSystem -and $_.Size -gt 50GB -and $_.Size -lt 130GB }
if (@($cand).Count -ne 1) { Die ("expected exactly ONE removable USB disk 50-130GB; found " + @($cand).Count + ". Unplug other USB drives and retry.") }
$disk = @($cand)[0]
$line = "Disk {0}: {1}  {2} GB  (USB, not system/boot)" -f $disk.Number,$disk.FriendlyName,[math]::Round($disk.Size/1GB)
Write-Host "Target -> $line"
if ($disk.FriendlyName -notmatch 'sandisk' -and -not $Force) { Die "target name is not SanDisk ($($disk.FriendlyName)); re-run with -Force if you are sure" }
if ($disk.IsSystem -or $disk.IsBoot) { Die "refusing: target is a system/boot disk" }

Write-Host ""
Write-Host "*** DESTRUCTIVE: this ERASES all data on $line ***" -ForegroundColor Yellow

# --- clear + offline so no volume lock blocks the raw write ---------------------
Get-Disk -Number $disk.Number | Clear-Disk -RemoveData -RemoveOEM -Confirm:$false -ErrorAction SilentlyContinue
Set-Disk -Number $disk.Number -IsReadOnly $false -ErrorAction SilentlyContinue
Set-Disk -Number $disk.Number -IsOffline   $true  -ErrorAction SilentlyContinue
Start-Sleep -Seconds 2

# --- raw write (dd-style) of the isohybrid ISO ---------------------------------
$path = "\\.\PhysicalDrive$($disk.Number)"
Write-Host "Writing $([System.IO.Path]::GetFileName($Iso)) -> $path ..."
$in = [System.IO.File]::OpenRead($Iso)
$out = [System.IO.File]::Open($path,[System.IO.FileMode]::Open,[System.IO.FileAccess]::Write,[System.IO.FileShare]::ReadWrite)
try {
  $buf = New-Object byte[] (4MB)
  $total = $in.Length; $done = 0; $sw = [Diagnostics.Stopwatch]::StartNew()
  while (($n = $in.Read($buf,0,$buf.Length)) -gt 0) {
    $out.Write($buf,0,$n); $done += $n
    if ($sw.Elapsed.TotalSeconds -ge 3) { Write-Host ("  {0}%  {1:N0}/{2:N0} MB" -f [math]::Round(100*$done/$total),($done/1MB),($total/1MB)); $sw.Restart() }
  }
  $out.Flush()
} finally { $out.Close(); $in.Close() }
Ok ("wrote {0:N0} MB" -f ($done/1MB))

# --- bring back online + verify the partition layout appeared ------------------
Set-Disk -Number $disk.Number -IsOffline $false -ErrorAction SilentlyContinue
Start-Sleep -Seconds 3
$parts = Get-Disk -Number $disk.Number | Get-Partition -ErrorAction SilentlyContinue
Write-Host "Partitions now present on the USB:"
$parts | Select-Object PartitionNumber,Type,@{n='MB';e={[math]::Round($_.Size/1MB)}} | Format-Table -AutoSize
if (@($parts).Count -ge 1) {
  Ok "USB written and a partition layout is present - it should boot in UEFI mode"
} else {
  Write-Host "WARN: no partitions detected after write; re-run, or use Rufus as a fallback" -ForegroundColor Yellow
}
Write-Host "DONE. Eject the USB safely, then reboot and boot it (UEFI: SanDisk)." -ForegroundColor Green
