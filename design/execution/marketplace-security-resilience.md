# Marketplace Security & Resilience Architecture

Date 2026-07-06. Owner: CTO. Status: design spec (founder-locked direction; no code yet for the new
subsystems). Supersedes nothing in the wire protocol or control-plane FSM — it is **additive**.

**Precedence note.** This doc sits under `design/UNIFIED_DESIGN.md` in the truth chain. It does not
change the instance FSM, the `/agent/*` contract, or the two-nft-table isolation model. It adds four
subsystems on top of the proven spine: guest-disk & checkpoint **encryption**, host **attestation +
reputation**, **checkpoint/resume**, and **compatibility-aware scheduling**. Where it touches
existing components it says so explicitly.

---

## 0. What the founder locked (2026-07-06)

NodeHive is a **two-sided consumer GPU marketplace**:

- **Supply (Customer B):** ordinary people with a decent GPU — **both desktops and gaming laptops**.
  A **Windows app** carves the GPU into a **fully isolated VM** and rents it out.
- **Demand (Customer A):** people/startups who rent that VM over **SSH**. Fully automated by us.

Three decisions were locked in dialogue and drive this doc:

1. **Supply = both device classes, qualified per-device.** We do not pick a hardware class; the
   `gpudetect` engine already returns READY / NEEDS_SETUP / REJECT per machine. Consequence:
   committing to laptops **forces the GeForce-DDA feasibility proof** (most gaming laptops are
   GeForce; passthrough is officially unsupported — Code-43 risk). That proof is the #1
   hardware-gated unknown and is out of scope for *code* — it needs real hardware.

2. **Resilience = periodic checkpoint → resume-from-last-snapshot** (NOT zero-loss live failover,
   which is not deliverable across heterogeneous consumer GPUs). §4.

3. **Security = genuine best-effort defense in depth, no fake promises.** "As secure as it can be;
   should not be hacked easily." This doc's §1–§3 and §6 are the answer, including the **one honest
   ceiling** we will never hide.

---

## 1. Threat model

The defining fact: **the host (B) physically owns the machine running the renter's (A) job.** Trust
is not symmetric and cannot be assumed in either direction.

**Protect the renter (A) from:**
- T1 — a malicious/curious **host** reading the renter's disk, memory, or checkpoints.
- T2 — **other tenants** on the same host (successive or concurrent).
- T3 — **network** eavesdroppers / MITM.
- T4 — **the platform itself** (we should not be able to silently read customer data).

**Protect the host (B) from:**
- T5 — a malicious **renter** escaping the VM onto the host or its LAN.
- T6 — a renter **abusing B's IP/network** (spam, scanning, attacks, illegal content).

**Protect the platform from:**
- T7 — either party forging attestation/reputation, or a stale-DB / redelivery causing double
  billing or orphaned resources (already largely handled by the FSM + R1 cap + first-result-wins).

Ranked by real-world likelihood, **T1-disk (a shady host copies the drive after the renter leaves)**
and **T6 (renter abuses host network)** are the everyday threats; **T1-memory (live introspection)**
is the sophisticated, low-frequency one that defines our honest ceiling.

---

## 2. Security architecture — six layers

Each layer names what it defeats and its status. "DONE" = already built & proven on the Linux spine.

| # | Layer | Defeats | Status |
|---|-------|---------|--------|
| L1 | WireGuard transit + SSH host-key pinning (R-28) + zero host inbound | T3 | **DONE** |
| L2 | Guest-disk LUKS; key never persisted on host SSD (§3) | **T1-disk**, T4-at-rest | **built (off by default)**: data volume + `nodehive-datavol` tool; renter-supplied passphrase |
| L3 | Client-side-encrypted checkpoints before they leave the guest (§4) | T1-checkpoint, T4 | **DONE 2026-07-09** (`nodehive-checkpoint`) |
| L4 | Whole-GPU assignment — host drivers don't touch guest VRAM via normal paths | raises bar on T1-memory | inherent to design |
| L5 | KYC hosts + agent attestation (measured config; unsigned by design, §0.3 track-doc correction) + reputation | T1 (deterrence), T7 | **DONE 2026-07-09** |
| L6 | Trusted tier — sensitive workloads route only to attested/high-rep hosts | residual T1 | **DONE 2026-07-09** |
| — | sVirt/AppArmor confinement (H2), nft H4/H5/H6, per-tenant disk wipe, egress limits | **T5, T6, T2** | **DONE** |

### 2.1 The honest ceiling (never paper over)
While a job **actively runs**, its plaintext lives in the host's RAM/VRAM. **Consumer GPUs have no
memory encryption / confidential computing** (no SEV-SNP/TDX/CC-mode GPU on gaming hardware). A
determined host with physical access and real effort could, in principle, introspect live memory.
Our layers make this **hard, expensive, and traceable (KYC)** — not impossible. The Trusted tier
(§6) is the honest answer for workloads that cannot accept that residual.

---

## 3. Key management — why the host can't read the disk

This is the crux of L2/L3, so it is specified precisely.

**Design correction (2026-07-06, found during implementation — supersedes the earlier "key delivered
over the WG channel at boot" idea).** Implementing key delivery surfaced a *fundamental* result, not
a bug: **on a host you do not trust, you cannot bootstrap a secret into the guest that the host can't
also read, without a hardware root of trust** (which consumer GPUs/laptops lack). Every provision-time
channel is host-visible: anything in the cloud-init seed is on a disk the host owns (and would break
the frozen **H8** control, which permits exactly three seed variables), and anything the host agent
relays passes through the host. Therefore the earlier "control plane hands the guest its key at boot"
design is **not achievable securely** and is withdrawn.

**Adopted model — the renter is the root of trust for their own data.**
- The guest's data volume (vdb) is **LUKS2-encrypted (argon2id)** with a passphrase the **renter
  supplies over their existing SSH session** — end-to-end encrypted to the guest, invisible to the
  host and to the platform. Nothing secret is injected at provision time, so **H8 is untouched** and
  there is **no key material anywhere the host can read**.
- Tooling: `nodehive-datavol {init|open|close|status}` baked into the golden image
  (`agent/image/nodehive-datavol`). Passphrase is read hidden from the TTY or piped on stdin — never
  argv/env. The host attaches only a **blank, opaque** qcow2 (created by `qemu-img create`, no key
  handling on the host side).
- **At-rest guarantee (strong):** power off + image the SSD → **ciphertext only**, and *no one*
  (host or platform) holds the key. Defeats the most likely real attack (T1-disk). This is *stronger*
  than the withdrawn escrow-at-boot design — it is genuinely zero-knowledge by default.
- **Runtime caveat (honest, unchanged):** while running, the key + plaintext are in guest RAM (which
  is host RAM) → strong against offline/at-rest, partial against live introspection (see §2.1).

**Escrow tier (opt-in, later — §8-Q1).** For seamless *unattended* resume the renter may opt to let
the platform **escrow** a key, accepting that the platform can then decrypt at rest. Even this cannot
use a provision-time host-readable bootstrap; it needs the renter to register key material from
*inside* an already-unlocked session, or a future hardware root of trust (L5 attestation). Default
stays zero-knowledge.

**Implemented in this iteration (control-plane + agent, tested):** optional attached data volume,
default **off**. `wire.CreatePayload.DataDiskGB` (0 = off), set by the scheduler from
`NH_DATA_DISK_GB`; the CREATE pipeline adds a `data-volume` step (`Virt.QemuImgCreate`) and renders a
vdb disk (`DomainParams.DataDiskPath`). When off, the domain is **byte-identical** to the pre-feature
one (render + pipeline tests assert both states). Cleaned up with the workspace by the delete body.

---

## 4. Checkpoint / resume

**Goal:** if a host drops, the renter resumes from their last snapshot on an equivalent host, losing
at most one interval. **Not** zero-loss live migration.

### 4.1 Primary path — application-level checkpointing (build first)
- The renter's job writes checkpoints to a **designated mounted volume** (batch training already
  does this; we document the convention).
- A guest-side agent **encrypts that volume client-side and ships it off-box** to durable object
  storage (R2) on a **tunable cadence** (every N minutes / on delta). Snapshots are versioned; we
  retain the last K.
- **On host loss** (heartbeat + WG handshake stale → host OFFLINE, existing signal): the scheduler
  selects a **compatibility-matched host** (§5), provisions a fresh VM, **restores the last encrypted
  snapshot** into the volume, and re-hands SSH. The renter reconnects; loss ≤ one interval.

### 4.2 Later path — transparent process/GPU checkpointing (UN-DEFERRED 2026-07-11)
CRIU + NVIDIA `cuda-checkpoint` for jobs that don't self-save. Original 2026-06 assessment
("fragile, deferred") is stale: cuda-checkpoint + CRIU is now **upstream (CRIU 4.0+, driver
550+)** with container-runtime integration, and its hard constraint — identical GPU + driver on
both ends — is exactly what our `CompatClass` (instance_type@image_version) resume key already
enforces. Buildable as a shuttle mode after launch. Honest limits carried: x64-only, no
UVM/IPC/NCCL yet, restore requires the same GPU type/order. See ceilings-to-yes.md C9.

### 4.3 Honest limits (state to customers)
- **Batch-only.** Interactive SSH sessions cannot be teleported → best-effort *restart*, not resume.
- **Bandwidth/cost.** Snapshots are GB-scale over home uplinks; cadence trades safety vs. cost; we
  charge for snapshot storage + egress.
- **"Similar system available"** depends on live fleet compatibility (§5) — not guaranteed instant.
- **Impossible by construction:** you cannot snapshot *at the moment* of an ungraceful host loss —
  only a snapshot taken **beforehand** survives. The cadence *is* the exposure window.

---

## 5. Compatibility-aware scheduling

**DONE 2026-07-06.** The resume-compatibility key is `CompatClass = instance_type_id@image_version`:
the instance type fixes the **GPU model** (+ vCPU/RAM/disk), and the fleet **image fixes driver +
CUDA**. Both are already on the instance row — **no schema change needed** (the earlier "report GPU
driver/CUDA/VRAM as new enroll fields" is unnecessary for the app-level path; `gpus.model` +
`gpus.vram_mb` already exist, and driver/CUDA ride the image).

Implemented in the scheduler as an additive, resume-only constraint:
- `Scheduler.PlaceResume(instanceID, imageVersion)` places a re-REQUESTed instance **only on a host
  whose `images_ok` still contains the origin image** (`h.images_ok @> to_jsonb($ver)`), and stamps
  the **origin** image rather than CURRENT — so a checkpoint lands on a driver/CUDA-compatible host
  and is not blocked when CURRENT has since advanced.
- `placeOne` refactored to take `placeOpts{pinHostID, requireImageVersion}`. **Normal create is
  byte-identical** (`requireImageVersion == ""` ⇒ the images_ok clause is a no-op and CURRENT is
  used). Verified: full e2e placement path unchanged; three DB tests (`resume_test.go`) cover
  match / reject-incompatible / normal-unaffected + `CompatClass`.

This is the scheduler capability the resume orchestration (§4.1 / Track S #4) will call; #4 wires the
re-REQUEST + snapshot restore around it.

---

## 6. Honest customer-facing promises

**To renters (A):**
> "Encrypted end-to-end and at rest, with keys your host can't read. The platform itself can't see
> your data. Hosts are identity-verified and continuously monitored; tampering gets them removed.
> For workloads where even a determined host reading live memory is unacceptable, use the **Trusted
> tier** (verified, attested hosts). If your host drops, you resume from your last checkpoint."

**To hosts (B):**
> "Renters run in a locked VM that can't reach your files, your LAN, or send spam from your IP. You
> choose when your machine is available."

No "100%", no "military-grade", no confidentiality theater — consistent with the locked honesty
posture (printed disclosure, no automatic-credit language).

---

## 7. Updated roadmap / build sequence

Two independent tracks, as before. **Nothing here unblocks the GPU-passthrough proof — that is
hardware-gated and remains the critical unknown.**

**Track G (hardware-gated, unchanged):** acquire passthrough-capable hardware → prove VFIO/DDA
passthrough + `nvidia-smi` in guest → **settle GeForce-DDA (laptop yield)** → golden image artifact.

**Track S (software, buildable now — no GPU needed), in dependency order:**
1. **Guest-disk encryption (L2 + §3).** **DONE + default-ON 2026-07-10** (Δ2/2.5): 100 GB data
   volume by default, per-instance size stamped + budget-accounted, dashboard copy live. The
   renter-key zero-knowledge model is proven end-to-end by `qa/substrate/datapath-drill.sh`
   (real LUKS2 + age: ciphertext-only at rest, restore on a new host, data intact — the 2.6
   proof). Escrow key store for unattended resume: DESIGNED (`escrow-tier.md`), build deferred.
   The earlier "guest-boot key fetch" is withdrawn (see §3 correction).
2. **Encrypted checkpoint shuttle (L3 + §4.1). DONE 2026-07-09** — `nodehive-checkpoint` in the
   golden image (tar → age to renter-held recipients → rclone remote or local spool, 30-min timer,
   keep-last-K app-managed because **R2 has no S3 object versioning** — correction recorded in
   design/execution/track-s-checkpoint-resume.md §0). Save/prune/restore proven in a container;
   live R2 shipping still waits on creds (founder-ops / B4).
3. **Compatibility-aware scheduling (§5). DONE 2026-07-06** — `PlaceResume` + `CompatClass`; no
   schema change; normal path byte-identical; DB-tested.
4. **Resume orchestration (§4.1 control-plane side). DONE 2026-07-09** — flagged sweeper step
   (`NH_RESUME_AFTER_S`): host-loss → in-flight command failed → GPU freed → RUNNING→REQUESTED
   with resume columns (origin image + checkpoint prefix) → PlaceResume-constrained placement →
   `restore_checkpoint` in the CREATE payload → `instance.resuming` event + renter mail. R-13 pins
   are cleared on resume (a pin to the dead host would block it forever). Proven in TE-0 e2e with
   two mockhived hosts; normal path byte-identical when off (tested). Second correction (§0 of the
   track doc): the agent cannot restore into a renter-LUKS volume — zero-knowledge restore is
   renter-driven in-guest; agent-side materialization is reserved for the escrow tier.
5. **Host attestation + reputation (L5). DONE 2026-07-09** — measured-config report per
   heartbeat (agent sha256 + both nft tables; honestly UNSIGNED — correction §0.3 of the track
   doc: no host-held key proves more than the authenticated channel without a hardware RoT),
   CP verdict vs the `approved_agents` allowlist, alerter edge applies the Q3 teeth (quarantine
   + payout hold + reputation −20; founder-SQL cleared via ops/sql/quarantine.sql).
6. **Trusted tier routing (L6). DONE 2026-07-09** — `trusted` create option; scheduler places
   only on `attested_ok AND reputation >= 80` non-quarantined hosts; premium row founder-gated (B1).

**Track W (Windows host backend, M4A — now CORE):** proceeds per `m4a-windows-host-platform.md`
(hvshim/winnet/wgwin/winpreflight + self-serve enroll). Track S subsystems must be designed
**backend-agnostic** so they work identically on Linux and Windows hosts.

**Recommended immediate start (non-hardware-gated):** Track S #1 (guest-disk encryption), because it
is the highest-security-value piece, needs no GPU, and is provable in the existing dev substrate.

---

## 8. Open questions for founder — ANSWERED 2026-07-06 (PM_DECISIONS R-41/R-42): Q1 tiered
escrow · Q2 30-min default cadence, tunable, storage billed · Q3 quarantine + payout hold ·
Q4 attested consumer hosts only. Original questions retained below for rationale.

- **Q1 — key-wrapping tradeoff:** platform-zero-knowledge (renter material required to decrypt →
  strongest T4 story, but **unattended auto-resume can't decrypt without the renter**) vs.
  platform-escrow (we can auto-resume, but we *could* decrypt at rest). Likely answer: **tiered** —
  escrow by default for seamless resume, zero-knowledge as a Trusted-tier option. Confirm.
- **Q2 — checkpoint cadence policy:** default interval + who pays for snapshot storage/egress
  (renter, absorbed, or tiered). Affects §4 exposure window.
- **Q3 — reputation teeth:** what does a failed attestation trigger — immediate de-list, or
  quarantine + payout hold? Interacts with host trust and payouts.
- **Q4 — Trusted tier definition for launch:** attested consumer hosts only, or gate on specific
  hardware? (Confidential-compute consumer GPUs are not here yet.)

---

## 9. What already exists (do not rebuild)

Control plane + agent + gateway + VM lifecycle to **authenticated SSH** (proven), network isolation
(two nft tables, H4/H5/H6), host-key pinning (R-28), per-tenant disk wipe, sVirt/AppArmor (H2),
alerter/events, sweeper, Go-Live gate, Windows `gpudetect` + `nodehive-hostapp`. This spec builds
*on* that; it does not replace any of it.
