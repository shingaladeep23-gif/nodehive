# TE-1b prep — production hardening of the VM provisioning path

Date: 2026-06-13. Owner: CTO / Host Agent Lead. Scope: fix every production issue Phase 1
execution exposed, so the VM provisioning path is production-quality BEFORE GPU work (TE-1b).
No GPU passthrough in this pass. Precedence: UNIFIED_DESIGN → PM_DECISIONS → this doc.

Validation substrate: WSL2 `nh-dev` running **unprivileged libvirt-qemu (stock config)** with
instances/images under `/var/lib/nodehive` — i.e. the exact production permission model (the
Phase-1 qemu-as-root workaround has been removed, so dev now validates production faithfully).

---

## Issue 1 — Unprivileged QEMU workspace permissions (PRIORITY 1)

**Root cause.** The CREATE pipeline created the per-VM workspace `0700` and imagesync wrote the
golden image `0600`, both root-owned. Production runs QEMU **unprivileged** (`libvirt-qemu`, H2).
On `virsh start`, libvirt's dynamic ownership chowns the per-VM *files* to `libvirt-qemu`, but it
cannot traverse a `0700` parent directory to reach the disk, and cannot read a `0600` golden
image — and the golden image is `chattr +i`, so libvirt cannot chown it either. Result on a real
host: `error: Cannot access storage file '…/disk.qcow2' (as uid:64055 …): Permission denied`.
(Phase 1 only got past this with a dev-only qemu-as-root hack, which masked the real bug.)

**Impact.** Every CREATE fails at `define-start` on any host running unprivileged QEMU — i.e.
the entire fleet. Launch-blocking for TE-1b/TE-2.

**Production-safe solution.**
- Per-VM workspace created **`0711`** (traversable, not listable — the standard libvirt
  images-dir pattern), with an explicit `chmod` so it holds regardless of the agent's umask.
- Golden image written **`0644`** (world-readable) + explicit `chmod` before `chattr +i`, so
  unprivileged QEMU reads the read-only backing file directly.
- State dir `/var/lib/nodehive` created **`0711`** by the installer.
- Per-VM *mutable* files (disk overlay, NVRAM, seed ISO) keep default perms and are relabeled to
  `libvirt-qemu` by libvirt's dynamic ownership (default on) — unchanged, correct.
- The golden image stays `chattr +i` (R-35) AND world-readable; because it is read-only it does
  not need chowning. (On-box validation confirms libvirt does not fail relabeling the immutable
  read-only backing; if a host's libvirt build does, the documented fallback is a per-disk
  `<backingStore><source><seclabel model='dac' relabel='no'/></source></backingStore>`.)

**Files changed.** `agent/internal/pipeline/pipeline.go` (workspace 0711 + chmod);
`agent/internal/imagesync/imagesync.go` (image 0644 + chmod before +i);
`agent/installer/install-host.sh` (`chmod 0711 /var/lib/nodehive`).

**Tests added.** `pipeline_test.go:TestCreateWorkspacePerms` (POSIX-only: workspace == 0711);
`imagesync_test.go:TestImageWorldReadable` (POSIX-only: image == 0644). Both gated to linux so
they run in CI and skip on the Windows dev box.

**Validation procedure.** On `nh-dev` with **unprivileged** QEMU: full CREATE → the VM `virsh
start`s and reaches RUNNING (no permission-denied), SSH succeeds. _Result: see Validation summary._

---

## Issue 2 — host_key_fingerprints generation + validation (PRIORITY 2)

**Root cause.** `probe.Keyscan` ran `ssh-keygen -lf /dev/stdin <out>` — passing the scanned keys
as a positional argument while `ssh-keygen -lf /dev/stdin` reads from the process's stdin, which
`run.Runner` never feeds. So it always returned empty and R-28 fingerprints were never produced
(CREATE still succeeded via R-28's degraded path, hiding the defect).

**Impact.** `host_key_fingerprints` is empty on every instance → the dashboard cannot show the
fingerprint the customer must verify on first SSH (R-28, launch-blocking; mitigates the
gateway-MITM residual, accepted-risk #5).

**Production-safe solution.** Compute the OpenSSH SHA256 fingerprint directly in Go from the
`ssh-keyscan` output — `SHA256:` + unpadded-base64(`sha256`(raw key blob)) — no dependency on
feeding `ssh-keygen` via stdin. Comments/blanks skipped, undecodable blobs skipped, deduplicated.
`probe.go:FingerprintsFromKeyscan` (exported, unit-tested). Keyscan timing is fine: it runs after
the SSH banner, so the guest's host keys are already served.

**Files changed.** `agent/internal/probe/probe.go`.

**Tests added.** `probe_test.go:TestFingerprintsFromKeyscan` (parse/dedup/comment-skip + exact
SHA256 algorithm) and `TestFingerprintsFromKeyscanEmpty` (degraded path: empty/comment/undecodable
→ no fingerprints, no panic). On-box: agent fingerprint cross-checked against `ssh-keygen -lf`.

**Validation procedure.** Full CREATE → `GET /v1/instances/:id` returns a non-empty
`host_key_fingerprints[]` that matches `ssh-keyscan|ssh-keygen` of the live guest. _Result: see below._

---

## Issue 3 — Launch blockers found during Phase 1 execution (recap + status)

All discovered by actually running the path; fixed during Phase 1 and retained here:
- **base.nft probe drop** (host→guest readiness probe replies dropped by H4) — FIXED (added
  `iifname "virbr0" ct state established,related accept`); kernel-validated.
- **virtshim `delete-last`** (invalid `virsh net-update` command broke DHCP cleanup) — FIXED → `delete`.
- **imagesync not re-run on agent restart** (`images_ok` empty → CREATE precondition fails) — FIXED.
- **`error_policy='enospc'`** (invalid libvirt enum → schema validation failure) — FIXED → `enospace`.

**Newly discovered during this hardening pass — DHCP lease reuse (launch blocker, FIXED).**
- *Root cause:* when a GPU slot is reused (delete instance A, create B on the same GPU within
  the libvirt DHCP lease window, ~1 h), A's lease lingers on the reserved IP (e.g. `.100`).
  dnsmasq won't hand the in-use IP to B's MAC, so B gets a dynamic IP — which then trips the
  R-23 domifaddr check (`reserved .100, domain reports .168`) and CREATE fails for up to an hour.
- *Impact:* delete+recreate on the same host fails until the old lease expires. Real customer flow.
- *Fix:* on CREATE, after adding the reservation, release any active lease on the reserved IP held
  by a different MAC (`dhcp_release virbr0 <ip> <mac>`), so the new VM gets its reserved IP.
- *Files:* `agent/internal/virtshim/virtshim.go` (`ReleaseStaleLease`, `staleLeaseMACs`);
  `agent/internal/pipeline/pipeline.go` (call in dhcp-reservation step + Virt interface);
  `agent/installer/install-host.sh` + `dev/wsl/02-provision.sh` (`dnsmasq-utils` dependency).
- *Tests:* `virtshim_test.go:TestStaleLeaseMACs`. Validation below.

Minor (non-blocking, noted): the reconciler emits drift kind `port-conflict` when the
`nodehive_base` audit fails — a mislabel (it is not a port conflict). Production loads `base.nft`
so it does not fire; revisit if a dedicated drift kind is wanted (wire/contract change).

---

## Validation summary

Substrate: WSL2 `nh-dev`, Ubuntu 24.04, **unprivileged libvirt-qemu (stock config — no
qemu-as-root)**, instances + golden image under `/var/lib/nodehive`. All on-box, 2026-06-13.

- **Unit/integration (CI):** `go test ./...` green incl. new `TestCreateWorkspacePerms`,
  `TestImageWorldReadable`, `TestFingerprintsFromKeyscan(+Empty)`, `TestStaleLeaseMACs`;
  `GOOS=linux` cross-compile OK; TE-0 + real-agent e2e green vs Postgres 16.
- **#1 permissions — PASS.** CREATE → RUNNING → SSH under unprivileged QEMU. Evidence:
  `ps` shows the VM's `qemu-system-x86` running as **`libvirt+`** (not root); workspace
  `stat` = **711**, golden image = **644**; the image carried `chattr +i` (immutable) and the
  VM still started — libvirt did not fail relabeling the read-only backing. (Open question from
  the analysis resolved: no `backingStore relabel='no'` needed.)
- **#2 fingerprints — PASS.** `GET /v1/instances/:id` returned 3 `host_key_fingerprints`, and the
  agent value matched a fresh `ssh-keyscan` of the live guest (`guest host-key fingerprint
  matches the API value`).
- **#3 lease reuse — PASS.** Reproduced the failure (delete A → create B on the same slot → B
  got `.168`, R-23 fail) WITHOUT the fix; WITH the fix B got its reserved **`.100`** (leases
  confirm `.100` → B's MAC) and was SSH-able. (The 05 script's later "host key changed" on `.100`
  reuse was a persisted-known_hosts test artifact — accepted risk #16 — now handled by
  `UserKnownHostsFile=/dev/null` in the dev script.)

Dev-env note (not a product issue): Ubuntu 24.04's modular libvirt daemons idle-exit (~120 s),
which dropped the network mid-session in WSL2; `02b-session.sh` now disables that idle-exit. On a
real 24/7 host the network is autostart and stays up.
