# D11 — NodeHive operations runbook index

Entry point for the founder and AI agents. Runbooks are grounded in the live system (real
endpoints, events, scripts); when in doubt, the code + the append-only `events` table win.

## Host lifecycle

| Phase | Runbook | Covers |
|-------|---------|--------|
| **Onboarding** | [host-onboarding.md](host-onboarding.md) (D13/D20) | curation → create host → installer → DRAINING → gateway peer → go-live gate → ONLINE |
| | [../gateway/README.md](../gateway/README.md) (D16) | gateway provisioning, `add-host.sh`, 30-min rebuild-from-repo |
| | [launch-security-checklist.md](launch-security-checklist.md) (D19) | pre-launch security gate (one-time) |
| **Operation** | [image-release.md](image-release.md) (D15) | golden-image build → canary → promote → rollback |
| | [tokens-and-secrets.md](tokens-and-secrets.md) (D18) | enrollment/agent tokens, revoke, re-enroll, password reset |
| | [../sql/credit.sql](../sql/credit.sql) (R-25) | customer credit for outage windows |
| **Recovery** | [host-recovery.md](host-recovery.md) | crash/outage/reboot — what self-heals, manual steps |
| | [incident-response.md](incident-response.md) (D12) | severity ladder + first-15-min by class |
| | [restore.md](restore.md) (D17) | control-plane DB restore (order is load-bearing) |
| **Offboarding** | [host-offboarding.md](host-offboarding.md) (D14) | drain → retire → sever gateway → confirm halt → audit |

## Supporting ops

- **Backup**: `../backup/backup.sh` + systemd timer — hourly encrypted pg_dump → R2 (RPO 1 h).
- **Deploy**: `../deploy/{deploy.sh,rollback.sh}` — atomic symlink-flip release + <60 s rollback.
- **Gateway tooling**: `../gateway/{provision-gateway.sh,add-host.sh,remove-host.sh}`.

## Standing operating rules

- **Repo-first** for the gateway: commit the wg0.conf / nft edit, then apply on-box.
- **Never auto-evict VMs** on a host that looks unreachable (heartbeat-fresh ≠ tunnel-up); the R1
  mass-orphan cap is the backstop against bulk deletion on a stale view.
- **Port blocks are reserved forever** (R-30) — retired hosts free their connectivity, not their block.
- **One CURRENT image fleet-wide**; promote only after a canary.
- The `events` table is the system of record for billing, credit, and incident timelines.

## Status / scope

GPU-specific procedures (in-guest isolation, GPU reset, 24 h burn-in, golden-image GPU release gate)
are **B3/TE-2-gated** and noted as such where they appear. Everything else here is live for the
non-GPU launch path.
