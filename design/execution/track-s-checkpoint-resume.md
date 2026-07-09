# Track S 2.1 + 2.2 — Encrypted checkpoint shuttle + resume orchestration

Date: 2026-07-09. Owner: CTO (agent-executed). Status: EXECUTED — see §6.
Precedence: sits under `marketplace-security-resilience.md` (§4 checkpoint/resume) and the
master plan (Phase 2.1/2.2). Additive only: no FSM removal, no `/agent/*` semantics change,
normal create path byte-identical when the features are off (both default OFF).

---

## 0. Two design corrections found while implementing (recorded, §3-correction precedent)

1. **R2 has no S3 object versioning.** The §4.1 phrase "R2 versioned upload … retain last K"
   cannot use bucket versioning (R2 supports only age-based lifecycle expiry; versioning is a
   long-open feature request). Corrected design: **app-managed versions** — timestamped object
   keys `<prefix>/<UTC-ISO>.age`, prune-keep-last-K done by the shuttle itself. Works on any
   S3-compatible store, no versioning feature needed.
2. **The agent cannot "restore the snapshot into the volume."** The data volume is
   renter-LUKS; a fresh VM's volume is uninitialized ciphertext until the renter runs
   `nodehive-datavol init` over SSH. In the zero-knowledge default tier, restore is therefore
   **renter-driven in-guest** (`nodehive-checkpoint restore` after unlocking the volume) — the
   same fundamental result as the §3 key-delivery correction. The CREATE payload still carries
   the checkpoint ref (`restore_checkpoint`) so the platform tells both sides *what* to resume
   from; agent-side materialization of the ciphertext is reserved for the opt-in escrow tier
   (R-41 Q1), where the platform legitimately holds key material.

## 1. 2.1 — guest-side shuttle: `nodehive-checkpoint` (golden image)

Sibling of `nodehive-datavol`, same conventions (bash, no secrets in argv/env, honest copy).

- **Pipeline:** `tar -C <checkpoint dir> -czf - . | age -R <recipients file>` → spool file
  `<UTC>.age` → optional `rclone copyto` to an S3/R2 remote. age is the canonical streaming
  encryptor (X25519 recipients, renter-held identity; multiple `-r` recipients supported).
- **Keys renter-side:** recipients file lives on the encrypted volume
  (`/data/.nodehive/recipients`); the decrypt identity is never stored unless the renter
  chooses. Platform and host see ciphertext only.
- **Modes:** `remote` (rclone remote configured by the renter — creds also live on /data, so
  they are encrypted at rest) and `local` spool only (`/var/lib/nodehive-checkpoints`, testable
  today with zero founder-ops; contents are age ciphertext so vda exposure is not a data leak).
- **Cadence:** systemd timer, default 30 min (R-41 Q2), `nodehive-checkpoint enable [minutes]`.
- **Retention:** keep-last-K (default 8) pruned in both spool and remote (correction #0.1).
- **Object prefix convention:** `checkpoints/<instance hostname nh-xxxxxxxx>/` by default,
  renter-overridable; matches the `restore_checkpoint` ref the control plane emits (§2).
- Baked into the image by `build-golden.sh` (script + service + timer), like the datavol tool.

## 2. 2.2 — control-plane resume orchestration

Feature flag: `NH_RESUME_AFTER_S` (0 = OFF, default). When off, no new sweeper step runs and
placement is unchanged.

- **Schema (0006):** `instances.resume_image_version text`, `instances.resume_checkpoint text`.
  Non-NULL marks a resume-pending/resumed instance; both NULL on every normal row.
- **FSM:** one additive edge `RUNNING → REQUESTED` (resume re-place). Exercised only by the
  flagged sweeper step.
- **Host-loss detection (new sweeper step, last in RunPass):** instance RUNNING + host
  `last_heartbeat_at` staler than `ResumeAfter` + `delete_requested=false` (keyed to heartbeat
  staleness like R2 dead-host exits, so DRAINING hosts are covered). Per instance, one tx:
  fail any in-flight command (`host_offline_resume`; frees the one-in-flight slot — direct
  UPDATE, not ApplyCommandResult, because no instance transition must fire), free the GPU
  (AVAILABLE — same semantics as the offline-flip requeue; a dead host is unschedulable
  anyway, and on host return R1 cleans the orphan domain), stamp
  `resume_image_version = image_version`, `resume_checkpoint = 'checkpoints/nh-<8hex>/'`,
  reset `placement_attempts = 0`, set `requeue_deadline = now()+10min`, flip
  `RUNNING → REQUESTED`, emit `instance.resuming {from_host_id, checkpoint}`, notify the
  renter (new `Mailer.SendResumeNotice`) + founder alert. No compat host within the 10-min
  window ⇒ the existing no_capacity sweeper fails it honestly (§4.3 "not guaranteed instant").
- **Placement:** `placeOne` reads the resume columns; a non-empty `resume_image_version`
  becomes the `requireImageVersion` constraint (PlaceResume machinery, already built) and the
  CREATE payload additionally carries `restore_checkpoint`. Normal rows: columns NULL ⇒ SQL
  clause is the existing no-op, payload byte-identical.
- **Old host returns:** instance no longer in its expectation list ⇒ R1 orphan reconciler
  deletes the stale domain (mass-orphan cap applies); the freed-GPU/orphan overlap window is
  bounded by one reconcile cycle and guarded by the port backstop + CREATE retries.

## 3. Wire contract (same-PR tax paid here)

`CREATE_VM` payload gains optional `restore_checkpoint` (object-key prefix of the encrypted
checkpoints; absent on normal creates). v1 agent behavior: accept + no-op (correction #0.2 —
zero-knowledge restore is renter-driven; field is informational/forward-compat for escrow
tier). Landed together: `contracts/wire-v1.md` + `agent/internal/wire` + mockhived + TE-0.
Also fixed in passing: `data_disk_gb` was already emitted by the scheduler but missing from
the wire-v1 CREATE_VM payload table (doc drift).

## 4. Test plan

- domain: new edge legal, old edges untouched.
- scheduler (`resume_test.go`): column-driven resume placement honors `images_ok`; payload
  carries `restore_checkpoint`; normal create payload has no such key (byte-identical guard).
- sweeper: flag off ⇒ RUNNING instance on dead host untouched; flag on ⇒ full resume tx
  (state, columns, GPU, in-flight command, events, renter mail); `delete_requested` skipped.
- e2e (TE-0): two mockhived hosts; create → RUNNING on host-1 → kill agent + SQL-skew host-1
  heartbeat → instance re-placed on host-2 with the origin image + `restore_checkpoint` in the
  CREATE payload → RUNNING again; `instance.resuming` event + resume mail captured; new
  fingerprints stored.
- Shuttle: bash — exercised by shellcheck-style review + docs walkthrough; live proof is
  Phase 2.6 (dev-substrate e2e), which needs the WSL2/KVM rig, not this repo's CI.

## 5. Explicitly out of scope (later phases)

Attestation/reputation (2.3), Trusted tier (2.4), encryption default-ON flip (2.5), the 2.6
dev-substrate proof, escrow tier, CRIU/cuda-checkpoint (§4.2), R2 accounts (founder-ops 1B).

## 6. Execution record

Implemented in this change set; full unit + TE-0 suite green locally against real Postgres.
