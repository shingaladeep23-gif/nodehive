# S1.9 Sprint-1 demo (Windows): scratch Postgres in Docker -> the full
# zero-hardware journey (signup -> verify -> key -> create -> RUNNING w/ fake
# fingerprints -> reboot 409/ok -> delete -> DESTROYED + fail-create-once retry).
$ErrorActionPreference = "Stop"

# Invoke-Quiet runs a native command with its stderr suppressed WITHOUT tripping the
# Stop preference. Under Windows PowerShell 5.1, `<native> 2>$null` while
# $ErrorActionPreference='Stop' wraps each stderr line in a terminating
# NativeCommandError and aborts the script — which is exactly what the first
# `docker rm` (no container yet) used to do on a clean run. Dropping to 'Continue'
# around the call keeps the redirect quiet and non-fatal; callers check $LASTEXITCODE.
function Invoke-Quiet {
    param([Parameter(Mandatory)][string]$Exe,
          [Parameter(ValueFromRemainingArguments)][string[]]$Rest)
    $old = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try { & $Exe @Rest 2>$null | Out-Null } finally { $ErrorActionPreference = $old }
}

Invoke-Quiet docker rm -f nodehive-demo-pg   # ignore "No such container" on a clean run

docker run -d --rm --name nodehive-demo-pg -p 5499:5432 `
    -e POSTGRES_PASSWORD=nodehive -e POSTGRES_DB=nodehive postgres:16 | Out-Null
if ($LASTEXITCODE -ne 0) { throw "failed to start the postgres container" }

Write-Host "waiting for postgres..."
$ready = $false
foreach ($i in 1..60) {
    Invoke-Quiet docker exec nodehive-demo-pg pg_isready -U postgres
    if ($LASTEXITCODE -eq 0) { $ready = $true; break }
    Start-Sleep -Seconds 1
}
if (-not $ready) { Invoke-Quiet docker stop nodehive-demo-pg; throw "postgres never became ready" }

$env:DATABASE_URL = "postgres://postgres:nodehive@localhost:5499/nodehive"
go test ./qa/e2e -v -timeout 10m
$rc = $LASTEXITCODE
Invoke-Quiet docker stop nodehive-demo-pg
if ($rc -ne 0) { throw "demo failed" }
Write-Host "`nSprint-1 demo PASSED: signup->verify->key->create->RUNNING->reboot(409/ok)->delete->DESTROYED + retry path, zero hardware."
