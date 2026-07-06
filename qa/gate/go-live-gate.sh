#!/usr/bin/env bash
# Non-GPU Go-Live Gate runner (WS-6, R-31). Thin wrapper over the Go gate test
# (qa/e2e/golive_gate_test.go) so the gate is one command in the onboarding
# runbook. Proves: host enrolls -> VM launches (admin-pinned, R-13) -> SSH
# contract -> billing accurate -> survives a host power-cycle. GPU rows
# (J09/reset/burn-in) are B3/TE-2-gated and excluded.
#
# Requires DATABASE_URL pointing at a scratch Postgres (the suite DROPs/recreates
# the public schema). On Windows use go-live-gate.ps1.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/../.."
: "${DATABASE_URL:?set DATABASE_URL to a scratch Postgres DSN}"
exec go test ./qa/e2e -run TestGoLiveGate -v -timeout 10m
