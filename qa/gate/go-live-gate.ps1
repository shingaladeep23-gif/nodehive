# Non-GPU Go-Live Gate runner (WS-6, R-31) — Windows. Thin wrapper over the Go
# gate test (qa/e2e/golive_gate_test.go). Proves: host enrolls -> VM launches
# (admin-pinned, R-13) -> SSH contract -> billing accurate -> survives a host
# power-cycle. Requires $env:DATABASE_URL = a scratch Postgres DSN.
$ErrorActionPreference = "Stop"
if (-not $env:DATABASE_URL) { Write-Error "set DATABASE_URL to a scratch Postgres DSN"; exit 1 }
Set-Location (Join-Path $PSScriptRoot "..\..")
go test ./qa/e2e -run TestGoLiveGate -v -timeout 10m
exit $LASTEXITCODE
