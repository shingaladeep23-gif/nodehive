# Founder Guide — Running the First Windows Development Host Mode Instance

DEV/TEST ONLY. This is **not** Windows host support. It proves the **software path**
(Control Plane → nodehived → real host → real VM → SSH) on your Windows laptop using WSL2.
It does **not** test GPU passthrough / `nvidia-smi` — that needs bare-metal Linux (TE-1b/TE-2).

Full design + rationale: `design/execution/windows-dev-host-mode.md`.

## Before you start

- Windows 11 with WSL2 (you already have it — Docker Desktop uses it).
- The repo at `D:\NodeHive` (in WSL that is `/mnt/d/NodeHive`).
- ~1 hour; ~2 GB download (Ubuntu rootfs + cloud image + Go).
- **6 GB RAM is tight.** Close other apps. We cap WSL2 at 4 GB and the guest at 1 GB.
- If anything wedges, jump to **Rollback** at the bottom — nothing here is precious.

Each step prints `PASS:` lines and a `VALIDATION` line. **Do not advance until you see them.**

---

## Step 1 — Create the dev distro (Windows PowerShell)

```powershell
cd D:\NodeHive
powershell -ExecutionPolicy Bypass -File dev\wsl\01-create-distro.ps1
```

This imports an isolated WSL2 distro `nh-dev`, enables systemd, and sets `.wslconfig`
(nested virt + 4 GB cap; your original `.wslconfig` is backed up).

**VALIDATION:** the script ends with `PASS: Distro ready` and `systemd active`. Confirm:
```powershell
wsl -d nh-dev -- uname -a
wsl -d nh-dev -- ps -p 1 -o comm=     # should print: systemd
```
If the rootfs download failed, the script tells you the two fallbacks (`-RootfsPath`, or
`wsl --install -d Ubuntu-24.04` + `wsl --export`). **Report the result before Step 2.**

## Step 2 — Provision the distro (inside nh-dev)

```powershell
wsl -d nh-dev
```
then inside the distro:
```bash
cd /mnt/d/NodeHive
bash dev/wsl/02-provision.sh
```

Installs libvirt/QEMU/Postgres/Go, brings up a dummy `wg0`, downloads the dev golden image
(plain Ubuntu cloud image), and builds the **real** `nodehive-api` and `nodehived`.

**VALIDATION:** ends with `PASS: Provision complete`. Watch for one important line:
- `PASS: /dev/kvm present` → fast. **OR** `WARN: /dev/kvm ABSENT` → it still works but the VM
  will be **slow** (TCG emulation). Either is fine for the proof; report which you got.
- If you see `FAIL: nft cannot create an inet table`, stop — your WSL2 kernel lacks nftables;
  that's risk #3 in the design doc and needs a custom kernel. Report it.

## Step 3 — Start the control plane (inside nh-dev)

```bash
bash dev/wsl/03-run-controlplane.sh
```
**VALIDATION:** `PASS: control plane healthy: {"status":"ok","db":"ok"}`.
(The monolith runs in the background; logs at `~/.nodehive-dev/cp.log`.)

## Step 4 — Seed + enroll the host (inside nh-dev)

```bash
bash dev/wsl/04-seed-and-enroll.sh
```
Seeds `gpu.dev0` + the CURRENT image + an admin, creates the dev host, runs the **real
nodehived** in `NODEHIVE_DEV_NO_PASSTHROUGH=1` mode, brings the host ONLINE, and then clears
the one dev-only quarantine (below) so the scheduler will place onto it.

**VALIDATION:** `PASS: Host ONLINE and placement-eligible`, then
`PASS: attestation quarantine cleared — host is placement-eligible`.
**Expected dev noise (harmless):** the host shows `preflight_errors` and a base-table drift,
and may show UNREACHABLE — because real-host isolation (`base.nft`) and real WireGuard are
**not** loaded in dev. For the same reason the host fails attestation and the alerter
(Track S #5) **quarantines** it — correct in production (a host that can't prove isolation
gets no VMs), so the script waits for that quarantine and clears it once. It stays clear (the
attestation alert never recovers in dev, so the alerter won't re-fire). None of this blocks
placement. (agent logs: `~/.nodehive-dev/agent.log`.)

## Step 5 — Create an instance and SSH in (inside nh-dev) — THE PROOF

```bash
bash dev/wsl/05-create-and-ssh.sh
```
Creates an instance via the API, watches it go REQUESTED→SCHEDULED→PROVISIONING→RUNNING on
**real libvirt**, then SSHes into the guest.

**VALIDATION:** `PASS: PHASE 1 PROOF COMPLETE`, with the guest printing `NODEHIVE_DEV_SSH_OK`
and its `uname`. That is the full software path proven on your laptop. You can re-enter the
guest yourself:
```bash
ssh -i ~/.nodehive-dev/id_ed25519 ubuntu@192.168.122.100
```

If it reaches RUNNING but SSH fails, the guest booted but cloud-init key injection lagged —
the script already retries for ~100 s; if still failing, inspect `virsh console nh-<id>`.
If it goes FAILED, the script prints the agent log tail and the **journal** for the failing
pipeline step — paste that back.

### Optional: exercise the rest of the lifecycle
```bash
source dev/wsl/lib.sh
api POST /v1/instances/$INST/reboot      # hard reboot; instance stays RUNNING
api DELETE /v1/instances/$INST           # -> DESTROYED; then check zero residue:
virsh list --all | grep nh-              # should be empty
nft list table inet nodehive             # the DNAT rule should be gone
```
(Get `$INST` from `api GET /v1/instances`.)

---

## What you have — and have NOT — proven

PROVEN (TE-1a): the real control plane, the real agent wire/journal/executor, the real CREATE
pipeline against real libvirt (domain define+start, cloud-init seed, SSH-banner readiness),
the real nft DNAT table loading, and SSH into a real guest with the injected key.

NOT proven (by design): GPU passthrough, in-guest `nvidia-smi`, the WireGuard gateway hop
(Phase 2), and host security isolation (`base.nft`, H4/H5/H6). Those are bare-metal / Phase-2 /
real-host concerns. A green run here is **not** GPU-path confidence.

## Rollback

- **Re-run a step:** steps 3–5 are idempotent; just run them again.
- **After a WSL restart (reboot-safe):** just re-run `04` → `05`. Both re-establish the
  runtime state a restart drops — dummy `wg0` and the libvirt default network — and `04` also
  reclaims the single dev VM slot (destroys any orphan `nh-*` domain and drops the stale
  `192.168.122.100` reservation a prior run left), so no manual `virsh`/`ip` fix-ups are
  needed. (`03` restarts the control plane if it isn't already up.)
- **Soft reset (keep the distro):** `bash dev/wsl/06-teardown-distro.sh` (stops processes,
  destroys dev VMs, clears nft/wg). Add `--full` to also drop the dev database, then re-run
  from Step 2's tail (`03` → `04` → `05`).
- **Complete removal (requirement 7):** from Windows PowerShell:
  ```powershell
  powershell -ExecutionPolicy Bypass -File dev\wsl\99-teardown.ps1
  ```
  This unregisters `nh-dev` (erasing all dev state) and restores your original `.wslconfig`.
  The source affordance (CR-1) stays inert unless `NODEHIVE_DEV_NO_PASSTHROUGH=1`; to remove
  it entirely, revert CR-1 and delete `dev/wsl/`. **Production is never affected.**
