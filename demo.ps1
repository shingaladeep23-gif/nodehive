# S1.9 Sprint-1 demo (Windows): scratch Postgres in Docker -> the full
# zero-hardware journey (signup -> verify -> key -> create -> RUNNING w/ fake
# fingerprints -> reboot 409/ok -> delete -> DESTROYED + fail-create-once retry).
$ErrorActionPreference = "Stop"

docker rm -f nodehive-demo-pg 2>$null | Out-Null
docker run -d --rm --name nodehive-demo-pg -p 5499:5432 `
    -e POSTGRES_PASSWORD=nodehive -e POSTGRES_DB=nodehive postgres:16 | Out-Null

Write-Host "waiting for postgres..."
$ready = $false
foreach ($i in 1..60) {
    docker exec nodehive-demo-pg pg_isready -U postgres 2>$null | Out-Null
    if ($LASTEXITCODE -eq 0) { $ready = $true; break }
    Start-Sleep -Seconds 1
}
if (-not $ready) { docker stop nodehive-demo-pg | Out-Null; throw "postgres never became ready" }

$env:DATABASE_URL = "postgres://postgres:nodehive@localhost:5499/nodehive"
go test ./qa/e2e -v -timeout 10m
$rc = $LASTEXITCODE
docker stop nodehive-demo-pg | Out-Null
if ($rc -ne 0) { throw "demo failed" }
Write-Host "`nSprint-1 demo PASSED: signup->verify->key->create->RUNNING->reboot(409/ok)->delete->DESTROYED + retry path, zero hardware."
