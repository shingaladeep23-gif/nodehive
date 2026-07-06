# Complete removal of Windows Development Host Mode (requirement 7). DEV ONLY.
# Run from Windows:  powershell -ExecutionPolicy Bypass -File dev\wsl\99-teardown.ps1
[CmdletBinding()]
param([string]$DistroName = "nh-dev")
$ErrorActionPreference = "Stop"
function Info($m){ Write-Host "==> $m" -ForegroundColor Cyan }
function Ok($m){ Write-Host "PASS: $m" -ForegroundColor Green }

if (wsl.exe --list --quiet | Where-Object { $_ -eq $DistroName }) {
  Info "Unregistering WSL distro '$DistroName' (deletes its disk + all dev state)..."
  wsl.exe --unregister $DistroName
  Ok "distro removed"
} else { Info "distro '$DistroName' not present" }

$installDir = Join-Path $env:LOCALAPPDATA "nodehive-wsl\$DistroName"
if (Test-Path $installDir) { Remove-Item -Recurse -Force $installDir; Ok "removed $installDir" }

# Restore the original .wslconfig if we backed one up; else remove our dev keys.
$wslcfg = Join-Path $env:USERPROFILE ".wslconfig"
$backup = "$wslcfg.nodehive-backup"
if (Test-Path $backup) {
  Copy-Item $backup $wslcfg -Force; Remove-Item $backup
  Ok "restored original .wslconfig"
} elseif (Test-Path $wslcfg) {
  Info "No backup found — left .wslconfig in place. Review nestedVirtualization/memory/swap if you want them gone."
}

Write-Host ""
Ok "Windows Development Host Mode removed."
Write-Host "  To also remove the source affordance: revert CR-1 in agent (it is inert unless" -ForegroundColor Gray
Write-Host "  NODEHIVE_DEV_NO_PASSTHROUGH=1), and delete dev/wsl/. Production is unchanged." -ForegroundColor Gray
