# NodeHive

A decentralized GPU cloud: SSH-accessible whole-GPU Ubuntu VMs on curated
prosumer Linux hosts. See `design/UNIFIED_DESIGN.md` (binding build reference).

Precedence of truth: `design/UNIFIED_DESIGN.md` → `design/PM_DECISIONS.md` →
`design/IMPLEMENTATION_PLAN.md` → `design/PROJECT_STATE.md`. The wire protocol
is frozen in `contracts/wire-v1.md`; changes pay the same-PR
contracts+mockhived+TE-0+docs tax.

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
