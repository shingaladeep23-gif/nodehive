# NodeHive — Repository State Audit (evidence-based)

**Reviewer:** Engineering leadership review (CTO / Principal Architect / Staff Infra / Staff Virtualization / Staff Distributed Systems / Technical Auditor / Production Readiness).
**Date:** 2026-06-24.
**Repo state:** `main` @ `5975f24` ("M2: nodehived host agent — skeleton, pipelines, R1 reconciler, installer, **TE-1 prep**"), last commit 2026-06-12. Working tree clean.
**Method:** source read of all 11.5k LOC of Go + contracts + ops + dev scripts. Classifications require code evidence. `go build`/`go test` could **not** be run in this environment (no toolchain available); protocol-layer "green" status is asserted from reading the tests + CI config, not from a live run in this session.

---

## 0. Headline verdict (brutal honesty)

**NodeHive's control plane and host-agent software are far more complete than a "skeleton" label implies — but the project has never delivered a GPU-backed VM, never delivered a non-GPU VM on real libvirt, and has no committed evidence of either. Every "RUNNING" proof to date is against a fake host or faked OS seams.**

The metadata half of the system (everything that does not touch real hardware) is genuinely built and tested: auth, scheduling, GPU *bookkeeping*, the command queue, the state machine, idempotent pipelines, journaling. The physical half (real `qemu-img`/`virsh`/`cloud-init`/VFIO/SSH) is **written but unexecuted**. The gap between the two is the entire risk of this company, and it is currently 100% unretired.

| Capability | Status |
|---|---|
| Customer request → scheduled → command queued | **COMPLETE & tested** (vs Postgres) |
| Agent wire protocol (enroll/heartbeat/poll/result/journal) | **COMPLETE & tested** (real code both ends) |
| Real VM created on real libvirt (no GPU) | **UNPROVEN** — code complete, never run; scripted in `dev/wsl` but no run record |
| Real GPU passed through to a guest (`nvidia-smi`) | **UNPROVEN** — template complete, zero hardware executions; only GPU on hand is flagged unsupported |
| Customer SSHes into a real guest | **UNPROVEN** — probe/cloud-init code complete, never validated end-to-end |
| Gateway hop (WireGuard + DNAT) customer actually connects through | **UNPROVEN** — ops scripts only, never in any e2e |

**Distance to the north star (Customer → GPU → VM → SSH): one successful real-hardware run away in theory; in practice gated on hardware that does not yet demonstrably exist.** The code is plausibly ~1–2 weeks of integration debugging from a non-GPU proof, and an unknown distance (hardware-dependent) from the GPU proof.

---

## 1. Repository Overview

### High-level architecture
A two-binary distributed system plus a thin gateway, exactly as the design corpus locks it:

- **Control plane** (`controlplane/`) — one Go monolith (`nodehive-api`) + one Postgres 16 DB. Owns customers, hosts, GPUs, instances, a `commands` work-queue, and an `events` audit/billing seam. Drives the instance state machine `REQUESTED → SCHEDULED → PROVISIONING → RUNNING → DELETING → DESTROYED (+ FAILED)`.
- **Host agent** (`agent/`) — one Go binary (`nodehived`), root, systemd `Restart=always`, **outbound-only HTTPS long-poll** (hosts accept no inbound). Shells out to `virsh`/`qemu-img`/`cloud-localds`/`nft`/`wg` (design decision D3: no libvirt API bindings). Idempotent CREATE/DELETE/REBOOT pipelines with full-cleanup-on-failure and a fsync'd journal.
- **Gateway** (`ops/gateway/`) — scripts only. A cheap VPS as a WireGuard hub with static per-host DNAT port blocks. No runtime agent. **Not integrated into any test.**
- **mockhived** (`mockhived/`) — a fake host that speaks the wire protocol and returns fabricated results. The protocol fixture of record (R-31).

### Major services / components
- API surface (`controlplane/internal/server/`): `authapi`, `keysapi`, `instancesapi`, `adminapi`, `agentapi`. Customer + admin + agent endpoints.
- Scheduler (`controlplane/internal/scheduler/`): single-goroutine placement, eligibility filter, allocation transaction, per-host port cursor.
- Store + migrations (`controlplane/internal/store/`, `migrations/` 0001–0005): pgx, transactional result application.
- Sweeper / alerter / mailer / auth (`controlplane/internal/{sweeper,alerter,mailer,auth}`).
- Agent internals (`agent/internal/`): `config, enroll, heartbeat, executor, pipeline, virtshim, netshim, wgwatch, probe, preflight, reconciler, imagesync, journal, templates, disk, gpudetect`.
- QA (`qa/e2e/`): TE-0 suite (mockhived→RUNNING), Go-Live gate, chaos rows, "real agent" journey (OS seams faked).
- Dev rig (`dev/wsl/`): a scripted **Windows Development Host Mode** that runs the real agent on real libvirt in WSL2 **without GPU**.

### Technology stack
Go 1.23 (single module `nodehive`, deps limited to `pgx/v5` per `go.sum`); Postgres 16; KVM/QEMU + libvirt + OVMF/UEFI; cloud-init NoCloud seed ISO; `nftables` + WireGuard; Caddy + systemd for deploy; GitHub Actions CI. No Kubernetes, no containers in the data path (locked out by design).

### Deployment model
Monolith on a VPS via `ops/deploy/` (systemd unit + Caddy + deploy/rollback scripts); agent via `agent/installer/` (`install-host.sh`, `agent.yaml.tmpl`, nft/wg templates, systemd unit). Postgres assumed managed/local. CI gate = fmt/vet/unit + migrations-on-scratch-PG + TE-0 e2e + secret/forbidden-word greps (`.github/workflows/pr.yml`). **CI contains no hardware and no real-libvirt stage.**

---

## 2. Core Execution Path Audit

Trace, with the **real-execution** status (not just "does code exist"). Classification key: COMPLETE = built, exercised, evidence it works; PARTIAL = built + unit-tested with fakes but never validated against the real dependency; MOCK = the only working version is a fake; STUB = placeholder; MISSING = no implementation.

| # | Step | Files / functions | Status | Evidence |
|---|---|---|---|---|
| 1 | **Customer request** `POST /v1/instances` | `server/instancesapi.go:26 handleCreateInstance` → INSERT `state='REQUESTED'` `:101`, billing event `:111`, `sched.Nudge :120` | **COMPLETE** | Quota gate, SSH-key snapshot onto row, tx + event. Exercised by `TestSprint1EndToEnd`, `TestRealAgentJourney`. |
| 2 | **Scheduler** | `scheduler/scheduler.go:94 placeOne`, eligibility SQL `:138`, `:183 allocate` | **COMPLETE** | Real eligibility (ONLINE + heartbeat<60s + AVAILABLE GPU + disk budget), `FOR UPDATE SKIP LOCKED` GPU pick, port cursor. Tested. |
| 3 | **Host assignment** | `scheduler.go:220` GPU→`ALLOCATED`, `:223` instance→`SCHEDULED`, `:237 InsertCommand CmdCreateVM` (carries `gpu_pci_address`, `ssh_public_key`, `ssh_port`) | **COMPLETE (bookkeeping) / MOCK (real host)** | Allocation tx is real and correct. But every host ever "assigned" has been **mockhived** or a test fake — no real host has received a placement. |
| 4 | **Host agent receives command** | `server/agentapi.go:202 handleAgentCommands` long-poll, `:240 deliverPending` (ACK-on-fetch, `SCHEDULED→PROVISIONING`); `agent/internal/executor/executor.go:81 Handle` | **COMPLETE (protocol) / PARTIAL (on a real host)** | Real wire client + journal dedupe; `TestRealAgentJourney` runs the production executor over HTTP. The agent binary itself has not run against a real host OS in any committed evidence. |
| 5 | **Environment creation** (overlay, seed ISO, NVRAM, DHCP reservation, define) | `agent/internal/pipeline/pipeline.go:118 Create` steps 2–7; `virtshim.go:139 QemuImgOverlay` (`qemu-img create`), `:159 CloudLocalds` (`cloud-localds`), `:32 DefineValidate` (`virsh define --validate`) | **PARTIAL — unvalidated** | Code is real shell-outs via `run.Exec` (`nodehived/main.go:56`). Unit tests substitute fakes; the comment at `pipeline.go:3-4` admits "the exec-backed shims get their exit tests on the first libvirt box." No such box has run. |
| 6 | **GPU assignment** (VFIO passthrough) | `templates/domain.xml.tmpl:36–50` `<hostdev managed='no'>` GPU+audio multifunction; `templates/render.go:93 RenderDomainXML`; `preflight.go:38` verifies vfio-pci binding | **PARTIAL render / MISSING in practice** | XML rendering is complete and unit-tested. **Zero GPUs have ever been passed through.** The only hardware (PROJECT_STATE.md:43: GTX 1050, GeForce, Windows, IOMMU/ACS unverified) is flagged unsupported by the project's own code: `gpudetect.go:82 GeForceDDASupported = false`. IOMMU verification (B3) is still an open founder task (`implementation-audit.md:130`). |
| 7 | **Environment boot** | `pipeline.go:283` → `virtshim.go:42 Start` (`virsh start`), autostart `:37` | **PARTIAL — unvalidated** | `virsh start` is a real shell-out; never executed on real libvirt in committed evidence. |
| 8 | **SSH provisioning** (key injection + readiness) | cloud-init `templates/user-data.tmpl:7 ssh_authorized_keys`; readiness `probe/probe.go:40 WaitSSHReady` (real TCP `SSH-2.0` banner at reserved IP, R-23 `domifaddr` cross-check); `:98 Keyscan` | **PARTIAL — unvalidated** | All real code; in tests `WaitSSHReady` is stubbed to return nil (`agent_e2e_test.go:137`). Real cloud-init injection + real banner never confirmed. The `dev/wsl` script would prove exactly this — but has no run record. |
| 9 | **Credential delivery** | `instancesapi.go:188` builds `ssh ubuntu@<GatewayHost> -p <port>`; `:193` surfaces `host_key_fingerprints`; `store.go:181` sets `RUNNING` + fingerprints from agent detail | **COMPLETE (API) / PARTIAL (path)** | API returns a real, correct SSH command + fingerprints once RUNNING. But the command targets the **gateway**, whose WireGuard/DNAT hop (`ops/gateway/`) is never exercised in any e2e; dev bypasses it with a direct IP (`05-create-and-ssh.sh:50`). So "credentials delivered" ≠ "customer can connect." |

**Net:** steps 1–4 are real and proven against a database and a fake host. Steps 5–9 — every step that touches physical reality — are code-complete and **unproven**. The state machine will happily report `RUNNING` based entirely on whatever the agent (or mockhived) claims (`store.go:181`); a green `RUNNING` today certifies the protocol, not a working computer.

---

## 3. Simulation Detection

Assume nothing is real until code proves it. The real production code paths are **not** simulated — they are genuine shell-outs. The simulation is concentrated in the test/proof layer, and it is currently the *only* layer that has ever produced a "RUNNING" instance.

1. **`mockhived` — a complete fake host.** `mockhived/mockhived.go:304 execute` fabricates success: on CREATE it returns `vm_ip = 192.168.122.{100+slot}` `:371`, a synthesized MAC, and `host_key_fingerprints = [fakeFingerprint(vm_name)]` (`:477`, a SHA256 of a constant string). It never starts a VM. **This is what the entire TE-0 CI gate and the `make demo` "RUNNING proof" run against** (`.github/workflows/pr.yml:42`, `README.md:33`).

2. **The "real agent" e2e fakes every OS seam.** `qa/e2e/agent_e2e_test.go:25` labels its doubles "the ONLY faked layer," but that layer is the entire physical product: `aeVirt.Start` just sets a map to `"running"` (`:71`); `aeVirt.QemuImgOverlay` writes the literal bytes `"qcow2"` to a file (`:110`); `CloudLocalds` writes `"iso"` (`:113`); `aeProbe.WaitSSHReady` returns `nil` unconditionally (`:137`). So even the most "real" test proves wire + journal + state machine, and **mocks libvirt, qemu, GPU, and SSH entirely.**

3. **Dev no-passthrough lever.** `nodehived/main.go:105 NODEHIVE_DEV_NO_PASSTHROUGH` → `pipeline.go:253` renders a **non-GPU** domain. Legitimate dev affordance, clearly fenced ("NEVER set in production") — but it means the one runnable real-libvirt path (`dev/wsl`) deliberately excludes the GPU, which is the whole product.

4. **Hardcoded fallback IP.** `pipeline.go:108` and `nodehived/main.go:163` default the VM IP to `192.168.122.100` when no GPU slot is mapped — fine for the rig, but a tell that the single-slot dev path is the only one ever walked.

5. **GPU viability is self-flagged as unproven.** `gpudetect.go:82 GeForceDDASupported = false` plus `:130 no_dda_capable_gpu` (Reject) mean the project's own logic classifies the only available GPU as non-serveable. (Aside: `gpudetect` is a **Windows/Hyper-V DDA** module — a divergence from the LOCKED "Linux hosts only" constraint in `PROJECT_STATE.md:17`. Scope drift worth a separate decision; not on the critical path.)

**What is NOT simulated (and is real):** the control-plane SQL/transactions, the wire protocol on both ends, the journal, the scheduler allocation, and the agent's pipeline *logic* and shell-out *commands*. These are production-grade. They have simply never been pointed at a real machine.

---

## 4. Current Bottleneck

**The single highest-impact blocker: no physical host has ever executed the real pipeline — so the entire Customer→GPU→VM→SSH path downstream of the wire is unvalidated, and the one piece of hardware on hand cannot prove the GPU link.**

This is one blocker with two layers:

- **Layer A (software path on real libvirt):** the real `qemu-img`/`cloud-localds`/`virsh define+start`/`nft`/cloud-init/SSH-banner sequence has never run successfully. It is fully scripted (`dev/wsl/05-create-and-ssh.sh`) and runnable on the existing laptop **today** — but there is no committed evidence it has been run, and first real runs of never-executed shell-outs always surface bugs (permissions, OVMF paths, dnsmasq leases, AppArmor, nft kernel support — the script itself anticipates several).
- **Layer B (GPU passthrough):** even with Layer A green, whole-GPU VFIO passthrough is unproven and the only GPU available (GeForce GTX 1050, unverified IOMMU/ACS, Windows box) is flagged unsupported by the project's own code. This needs different hardware (a pro/datacenter NVIDIA card, or a verified consumer-passthrough host on bare-metal Linux) and the B3 IOMMU/ACS check that is still outstanding.

**Why this is THE blocker:** every other system (UI, billing seams, host onboarding, sweepers, alerting) is either built or explicitly deferred, and *all of them are worthless if a customer cannot get a working GPU box.* The project has optimized the provable (protocol) and deferred the unprovable-without-hardware (physics). That was a reasonable Sprint-1/2 sequencing choice, but the bill is now due: **100% of the company's core technical risk lives in the one path that has never run.**

**If solved (Layer A first, then B), what unlocks immediately:** a green Layer A converts the agent from "code-complete, unvalidated" to "validated on real libvirt," retiring the single largest block of execution risk and turning the GPU test into a clean single-variable experiment. A green Layer B *is* the north star — it proves NodeHive can do the one thing it exists to do, unblocks host onboarding (TE-1b → Go-Live Gate), and makes every deferred feature (billing, dashboard polish, more hosts) worth building.

---

## 5. Recommended Next Task

**Execute the already-built WSL2 Development Host Mode run end-to-end (TE-1a) on the existing laptop, and fix whatever it surfaces, until `dev/wsl/05-create-and-ssh.sh` prints `PHASE 1 PROOF COMPLETE` with a real SSH login into a real libvirt guest.**

One task. It is the highest-leverage action available right now because:

- **It is runnable today, at near-zero cost,** on hardware already in hand (no procurement lead time). The scripts exist (`dev/wsl/01`–`05`); nothing new needs designing.
- **It retires the largest unvalidated surface in the system** in a single stroke: real `qemu-img` overlay, real cloud-init seed, real `virsh define+start`, real `nft` DNAT, real SSH-banner readiness, real key injection — the eight never-executed steps of `pipeline.Create`.
- **It is the strict prerequisite to the GPU proof.** Debugging GPU passthrough on top of an unvalidated software path means you can't tell a VFIO failure from a cloud-init failure. TE-1a makes TE-1b a clean, single-variable test (the design already sequences it this way: `FOUNDER-GUIDE.md:5`).
- **It directly advances the north star.** It converts the metadata-only "RUNNING" into a real-VM-with-SSH "RUNNING" — the first time the agent does something physically true.

**Explicitly honest scope note (do not let this masquerade as the finish line):** TE-1a deliberately does **not** test GPU passthrough or `nvidia-smi`. It is the necessary step *before* the north-star step, not the north-star step itself. The very next task after it is **TE-1b: whole-GPU passthrough + in-guest `nvidia-smi` on a bare-metal Linux host with verified IOMMU groups** — and the binding dependency to start resolving *in parallel* (not as today's task) is **sourcing a passthrough-capable GPU/host**, because the current GTX-1050 laptop is unlikely to clear it (`gpudetect.go:82`, `PROJECT_STATE.md:43`, B3 pending).

Anything else right now — more API surface, dashboard, billing, additional hosts, the Windows-host track — fails the constitution's test ("does this directly improve the path from customer request to usable GPU-backed environment?") while the core path has never physically run. Deprioritize all of it until TE-1a is green.
