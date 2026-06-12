# Sprint 2 — M2: the real host-agent path (BINDING)

Date: 2026-06-12. Owner: CTO/EM. Precedence: UNIFIED_DESIGN.md → PM_DECISIONS.md →
IMPLEMENTATION_PLAN.md → this plan. Architecture FROZEN. Windows-host initiative REJECTED;
V1 is Linux-host only (recorded — do not revisit).

## Entry state (commit 7b3f94f)

Sprint 1 green (control plane + mockhived + TE-0). Production-readiness S2 findings FIXED
and committed: A-1 pin persistence (migration 0004), D-1 pg error codes, D-2 transactional
billing-seam events, D-3 delete_requested races, R-5 sweeper step isolation. Branch renamed
`main`. Remote push blocked only on B4 (GitHub org) — repo is push-ready.

## Sprint objective

`nodehived` real and tested (T27–T34 code scope), TE-1 prep complete, so that the moment a
Linux box exists (laptop live-USB or host #1) the only remaining work is on-box exit tests.
Dev machine is Windows: every module is built against shim interfaces (virtshim/netshim/
wgshim) with fakes; the *exec* implementations are thin and get their exit tests on the
first libvirt box (CTO ruling Q3 below).

## CTO rulings (close the open questions; recorded here, binding)

| Q | Ruling |
|---|---|
| HA-Q1 preflight list | CONFIRMED as proposed: configured GPUs vfio-bound, IOMMU active, virt-host-validate, default network active + `<port isolated='yes'/>`, `inet nodehive_base` loaded, state_dir writable, image config sane. Nothing more. |
| HA-Q2 images TESTING row | Documented psql runbook step (founder). No admin endpoint in V1. |
| HA-Q3 libvirt CI gating | NOT merge-gating. CI runs unit + fake-shim pipeline tests; the libvirt exit tests (T27/T29a/T29b/T30/T31 rows) run as a scripted on-box suite (`agent/testrig`) before T35. DoD wording for those four tasks reads "on-box suite green". |
| HA-Q4 journal format doc | `/contracts/journal-v1.md`, frozen, same-PR tax as wire-v1. |
| HA-Q5 `vm-unreachable` | CONFIRMED: reconciler emits it when an expected-RUNNING VM fails the reconcile SSH re-probe. |
| HA-Q6 numbering | CONFIRMED: T29a/T29b/T31a/T31b/T28b. |
| Audit O-6 TE-1 gateway | TE-1 rides the PRODUCTION gateway `gw.nodehive.io` (matches M3 demo + T36 exit text). Repo-first config makes the laptop peer auditable; the peer is removed after TE-1. Staging CX22 keeps no WG role. |
| Backend Q (agent_sha256) | Stays unpopulated until T24 publishes artifact hashes; installer records it host-side; control-plane wire unchanged (no new field — admin API reads what register/installer recorded later). Re-confirm at T24. |

## Workstreams (parallel lanes; one owner per directory)

```
WS-1 agent-core   /agent core: config, journal, wire client (enroll/heartbeat/poll/resultq),
                  executor, preflight, wgwatch, main supervisor          [critical path]
WS-2 pipelines    /agent: templates (T27) + create/delete/reboot (T29/T30) vs fake shims
WS-3 reconcile    /agent: netshim builder + R1 reconciler (T31a/T31b — OWN review)
WS-4 imagesync    /agent: T32 (self-contained package)
WS-5 host-artifacts /agent: installer, base.nft, wg0.conf, agent.yaml tmpl, systemd,
                  build-golden.sh (T33/T34 script bodies; on-box exit tests deferred)
WS-6 te1-prep     /contracts/journal-v1.md + agent-vs-real-monolith integration test
WS-7 infra        T22–T26: scripts authorable now; PROVISIONING BLOCKED on B4 (founder)
```

## Dependency graph

```
S2 fixes (done) ─┐
wire-v1 (frozen) ─┴► WS-1 core ──► WS-2 pipelines ──► WS-3 reconcile ──► WS-6 te1-prep
                        │                                                    ▲
                        ├──► WS-4 imagesync ─────────────────────────────────┤
                        └──► WS-5 host-artifacts (gates T35 install, not WS-6)
B4 founder accounts ──► WS-7 infra (T22 gateway, T23 VPS/R2) ──► T35 TE-1 bring-up
B3 laptop live-USB IOMMU check (founder afternoon) ──► TE-1 GPU rows only
```

Critical path to first SSH-able instance (T36): WS-1 → WS-2 → WS-5(installer) →
T22/T23(B4) → T35 → T36. Founder unblockers this week: B4 accounts, B3 live-USB, B2 outreach.

## Exit criteria (sprint demo)

1. `go test ./agent/...` green on Windows CI (fake shims): journal crash safety, H8 regex,
   netshim golden, port-conflict guard, template 3-vars, R1 stale-fixture zero-deletions,
   per-step CREATE failure ⇒ full delete body, delete idempotency, reboot no-cleanup,
   imagesync resume/corrupt-refuse.
2. Agent e2e: real `nodehived` modules (fake shims) against the real in-process monolith —
   enroll lands DRAINING, heartbeats upsert health columns, CREATE_VM → RUNNING with
   fingerprints, DELETE_VM → DESTROYED. Runs in TE-0 CI alongside mockhived (mockhived
   remains the protocol fixture of record, R-31).
3. `/contracts/journal-v1.md` published; journal files validate against it.
4. Installer + base.nft + unit files reviewed against §2.4/§5.5 line-by-line.
5. Repo push-ready on `main`; first `git push` is a founder B4 action.
