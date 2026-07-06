# Phase 1, Step 1 (Windows PowerShell): create the isolated WSL2 distro `nh-dev`
# and apply the dev .wslconfig (nested virt + memory cap). DEV/TEST ONLY.
# Run from Windows:  powershell -ExecutionPolicy Bypass -File dev\wsl\01-create-distro.ps1
#
# Removability: this creates ONE named distro (nh-dev) and backs up .wslconfig.
# 99-teardown.ps1 unregisters it and restores .wslconfig.
[CmdletBinding()]
param(
  [string]$DistroName = "nh-dev",
  [string]$RootfsPath = "",                                   # local Ubuntu 24.04 WSL rootfs tarball (optional)
  [string]$RootfsUrl  = "https://cloud-images.ubuntu.com/wsl/noble/current/ubuntu-noble-wsl-amd64-wsl.rootfs.tar.gz",
  [int]$MemoryGB = 4
)
$ErrorActionPreference = "Stop"
function Info($m){ Write-Host "==> $m" -ForegroundColor Cyan }
function Ok($m){ Write-Host "PASS: $m" -ForegroundColor Green }
function Warn($m){ Write-Host "WARN: $m" -ForegroundColor Yellow }
function Die($m){ Write-Host "FAIL: $m" -ForegroundColor Red; exit 1 }

# ---- preflight ----
Info "Checking WSL..."
try { wsl.exe --status | Out-Null } catch { Die "WSL not available. Install: 'wsl --install' then reboot." }

if (wsl.exe --list --quiet | Where-Object { $_ -eq $DistroName }) {
  Warn "Distro '$DistroName' already exists. Skipping creation (use 99-teardown.ps1 to reset)."
} else {
  $installDir = Join-Path $env:LOCALAPPDATA "nodehive-wsl\$DistroName"
  New-Item -ItemType Directory -Force -Path $installDir | Out-Null

  if (-not $RootfsPath) {
    $RootfsPath = Join-Path $env:TEMP "ubuntu-noble-wsl.rootfs.tar.gz"
    if (-not (Test-Path $RootfsPath)) {
      Info "Downloading the Ubuntu 24.04 WSL rootfs (~300 MB)..."
      try { Invoke-WebRequest -Uri $RootfsUrl -OutFile $RootfsPath }
      catch {
        Die ("rootfs download failed. Either re-run with -RootfsPath <file>, or run " +
             "'wsl --install -d Ubuntu-24.04', then 'wsl --export Ubuntu-24.04 ubuntu.tar' " +
             "and re-run with -RootfsPath ubuntu.tar.")
      }
    }
  }
  Info "Importing '$DistroName' from $RootfsPath ..."
  wsl.exe --import $DistroName $installDir $RootfsPath --version 2
  Ok "distro '$DistroName' imported"
}

# ---- enable systemd + default to root (dev: nodehived needs root) ----
Info "Configuring /etc/wsl.conf (systemd=true, root default)..."
$wslConf = "[boot]`nsystemd=true`n[user]`ndefault=root`n"
$wslConf | wsl.exe -d $DistroName -- tee /etc/wsl.conf | Out-Null

# ---- .wslconfig: nested virt + memory cap (global; backed up, keys merged) ----
$wslcfg = Join-Path $env:USERPROFILE ".wslconfig"
if (Test-Path $wslcfg) {
  $backup = "$wslcfg.nodehive-backup"
  if (-not (Test-Path $backup)) { Copy-Item $wslcfg $backup; Info "backed up .wslconfig -> $backup" }
  $content = Get-Content $wslcfg -Raw
} else { $content = "" }

function Ensure-Wsl2Key($content, $key, $value) {
  if ($content -notmatch "(?m)^\[wsl2\]") { $content = "[wsl2]`n" + $content }
  if ($content -match "(?m)^\s*$key\s*=") {
    Warn "$key already set in .wslconfig — leaving your value (wanted $value)"
    return $content
  }
  return ($content -replace "(?m)^\[wsl2\]", "[wsl2]`n$key=$value")
}
$content = Ensure-Wsl2Key $content "nestedVirtualization" "true"
$content = Ensure-Wsl2Key $content "memory" "${MemoryGB}GB"
$content = Ensure-Wsl2Key $content "swap" "8GB"
Set-Content -Path $wslcfg -Value $content -Encoding utf8
Ok ".wslconfig updated (nestedVirtualization, memory=${MemoryGB}GB, swap=8GB)"

Info "Applying settings (wsl --shutdown)..."
wsl.exe --shutdown
Start-Sleep -Seconds 3

# sanity: distro boots with systemd
$systemd = (wsl.exe -d $DistroName -- sh -c "ps -p 1 -o comm= 2>/dev/null") 2>$null
if ($systemd -match "systemd") { Ok "systemd active in $DistroName" } else { Warn "systemd not confirmed (continuing; check after first shell)" }

Write-Host ""
Ok "Distro ready."
Write-Host "  VALIDATION (Step 1): 'wsl -d $DistroName -- uname -a' works; 'ps -p 1' shows systemd." -ForegroundColor Gray
Write-Host "  NEXT (inside the distro):" -ForegroundColor Gray
Write-Host "    wsl -d $DistroName" -ForegroundColor Gray
Write-Host "    cd /mnt/$((Get-Location).Drive.Name.ToLower())/NodeHive   # or wherever the repo is" -ForegroundColor Gray
Write-Host "    bash dev/wsl/02-provision.sh" -ForegroundColor Gray
