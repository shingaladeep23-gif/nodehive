# NodeHive

A two-sided consumer GPU marketplace: ordinary people rent out their GPU
(desktops *and* gaming laptops, Linux *and* Windows) and renters get
SSH-accessible whole-GPU Ubuntu VMs at consumer-hardware prices. See
`design/PRD_V2.md` §1 (current locked product vision, RATIFIED 2026-07-06)
and `design/UNIFIED_DESIGN.md` (binding V1 Linux technical spine — wire
contract, FSM, isolation model — which PRD v2 does not change).

**Platform status (2026-08-26):** the Linux host path is built and proven.
The Windows host path (M4A track) is IN PROGRESS — agent core is
live-proven on real hardware, but the exec layer that serves a VM
(WireGuard tunnel + SSH-ready probe) is not yet complete; see
`hive/agents/kelly-mt8zgjou/state-of-nodehive.md` §3b for specifics.

Precedence of truth: `design/UNIFIED_DESIGN.md` → `design/PM_DECISIONS.md` →
`design/IMPLEMENTATION_PLAN.md` → `design/PROJECT_STATE.md` (Linux V1
technical spine) → `design/PRD_V2.md` (current product vision — supersedes
PROJECT_STATE.md on supply platform/marketplace scope, see PROJECT_STATE.md's
2026-08-26 amendment note). The wire protocol is frozen in
`contracts/wire-v1.md`; changes pay the same-PR contracts+mockhived+TE-0+docs
tax.

## Layout

```
contracts/      frozen wire contract (S1.0)
controlplane/   nodehive-api monolith (API, scheduler, sweepers) + test harness
migrations/     numbered, additive-only SQL (Postgres 16)
mockhived/      the ONE protocol fixture (R-31) with failure-verb control files
qa/e2e/         TE-0 suite: the mockhived-to-RUNNING merge gate + journey rows
ops/            CI scripts (secret grep); runbooks land here (never public docs)
docs/registry/  forbidden-words copy scanner (T18a skeleton)
design/         frozen design corpus (read-only reference)
```

## Sprint-1 demo (zero hardware, < 5 min)

Requires Go 1.23+ and Docker.

```powershell
./demo.ps1        # Windows
make demo         # Linux/macOS/CI
```

Drives: signup → email verify → SSH key → create instance → RUNNING (fake
fingerprints via mockhived) → reboot (409 while in flight, then ok) → delete →
DESTROYED, plus the `fail-create-once` retry path, no-capacity honest failure,
fast token revoke, and the three load-bearing constraint proofs.

## Development

```sh
go build ./...                                  # build
go test ./controlplane/... ./mockhived/...      # unit tests (no DB)
DATABASE_URL=... go test ./qa/e2e -v            # TE-0 (scratch Postgres 16)
```

Run the API locally: `NH_DSN=postgres://... go run ./controlplane/cmd/nodehive-api`
(env: `NH_ADDR`, `NH_GATEWAY_HOST`, `NH_BASE_URL`, `NH_MAIL_FILE`).
Run a fake host: `go run ./mockhived/cmd/mockhived --enroll-token nh_enroll_...`
