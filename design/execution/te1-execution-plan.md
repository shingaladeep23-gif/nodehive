# TE-1 — EXECUTION PLAN (BINDING)

Date: 2026-06-13. Owner: CTO / Host Platform Lead. Precedence: UNIFIED_DESIGN.md →
PM_DECISIONS.md → IMPLEMENTATION_PLAN.md (T35/T36) → this plan. Architecture FROZEN.
Out of scope (do not touch during TE-1): Windows host support, landing pages, dashboards,
billing, marketplace.

## Objective (the one thing TE-1 proves)

The complete real-world path, end to end, on hardware the design targets:

```
Control Plane (off-box) → nodehived → REAL Linux host → REAL VM → [GPU passthrough] → SSH → [nvidia-smi]
```

We do NOT assume success. Every step below has an explicit VALIDATION gate. We do not advance
past a gate until its evidence is in hand. "Do not assume success" is the operating rule.

## TE-1a vs TE-1b (honest split)

| Tier | Proves | Hardware dependency | Status |
|---|---|---|---|
| **TE-1a** | CP → agent → host → VM → SSH (non-passthrough domain) | none — runs on any libvirt box | the real target of T36 |
| **TE-1b** | + GPU passthrough + in-guest `nvidia-smi` | **gated on B3** (this laptop's IOMMU/VBIOS/reset) | 65–75% on the FX705DD; falls to TE-2 if the laptop can't |

The IMPLEMENTATION_PLAN is explicit (§3): "B3 gates only the GPU rows of TE-1, not T36 itself:
a non-passthrough domain still proves CREATE→SSH end-to-end. Do not let B3 stall the chain."
We run B3 FIRST so we know which tier we are proving, then we proceed regardless.

---

## 1. Required hardware

| Item | Spec | Have? | Notes |
|---|---|---|---|
| **Host** | FX705DD: Ryzen 5 3550H (4c/8t, **AMD-V + Vega iGPU**), GTX 1050 3GB, 6GB RAM | YES | iGPU drives the host display; GTX 1050 is the passthrough candidate (D1 topology). **6GB RAM is tight** — see Risk H-RAM. |
| **USB stick** | ≥ 4 GB, for Ubuntu 24.04 live + installer | ? | needed for B3 (live, non-destructive) and the host install |
| **Off-box server** | 1× public-IP VPS (Hetzner CX22/CX32, Ubuntu 24.04) running BOTH control plane AND gateway (the §2.11 staging layout) | **NO (B4)** | REQUIRED: the gateway WG endpoint the host dials out to. Control plane MUST be off the host (R-33). |
| **Client machine** | the Windows dev box (SSH client + `curl` for the API) | YES | drives `/v1` directly — no dashboard in TE-1 |
| **Network** | host internet (wifi/wired) that can reach the VPS:443 (long-poll) and VPS:51820/udp (WG) | YES | residential NAT is fine — host dials OUT, PersistentKeepalive=25 |

Single-VPS topology for TE-1 (sanctioned staging shape, §2.11):

```
        Windows dev box (you)                Hetzner VPS (public IP)
        ssh + curl  ───────HTTPS:443────►  ┌──────────────────────────────┐
                                           │ nodehive-api + Postgres 16    │  CONTROL PLANE
                                           │ Caddy (TLS) OR plain :8080    │
        ssh ...@<vps> -p <port> ──TCP────► │ WireGuard hub 10.77.0.1/24    │  GATEWAY
                                           │ nft DNAT block → 10.77.0.10   │
                                           └───────▲──────────▲───────────┘
                                            WG UDP │          │ HTTPS long-poll
                                            51820  │          │ (NOT via WG)
                                           ┌────────┴──────────┴───────────┐
                                           │ FX705DD (Ubuntu 24.04)        │  HOST
                                           │ nodehived, wg0 10.77.0.10     │
                                           │ libvirt VM nh-<id> .100:22    │
                                           │ GTX 1050 via VFIO (TE-1b)     │
                                           └───────────────────────────────┘
```

---

## 2. Required software

**On the VPS (control plane + gateway):**
- Ubuntu 24.04, `nodehive-api` binary (`GOOS=linux go build ./controlplane/cmd/nodehive-api`), Postgres 16, migrations 0001–0004.
- WireGuard (`wg`, `wg-quick`), nftables, `provision-gateway.sh` (**GAP — does not exist yet, T22; written at Step 2**).
- Optional for the proof: Caddy for TLS + DNS for `api`/`gw.nodehive.io`. TE-1 may start on plain HTTP + raw IP and add TLS once green (TLS is not load-bearing for the proof; the WG+DNAT path IS).

**On the host (FX705DD, Ubuntu 24.04 Server):**
- `qemu-kvm libvirt-daemon-system libvirt-clients virtinst ovmf cloud-image-utils nftables wireguard-tools qemu-utils` (installed by `install-host.sh`).
- `nodehived` binary (`GOOS=linux GOARCH=amd64 go build ./agent/cmd/nodehived`), `install-host.sh`, `base.nft`, `wg0.conf.tmpl`, `agent.yaml.tmpl`, `nodehived.service`.

**Golden image:**
- TE-1a: a plain Ubuntu 24.04 cloud image + the §2.6 sshd drop-in + cloud-init — **no NVIDIA driver needed** (no GPU in the guest).
- TE-1b: the full `build-golden.sh` output (nvidia-driver-550-server held) so the guest can run `nvidia-smi`.
- Served to the host via `images[].url` in agent.yaml. TE-1 shortcut: serve from the VPS over HTTP (R2 is the production home, not required for the first proof).
- Build host: the FX705DD in its Linux session has KVM and can build fast; the VPS would fall back to slow TCG.

---

## 3. Required host preparation (FX705DD)

1. **B3 first (non-destructive):** boot Ubuntu 24.04 live USB, run `sudo bash gpu-feasibility-check.sh`, capture `gpu-report.txt`. This decides TE-1a-only vs TE-1a+1b BEFORE we wipe anything.
2. **Install Ubuntu 24.04 Server** (host is a learning vehicle — clean install recommended; dual-boot acceptable if Windows must stay).
3. **BIOS:** enable SVM (AMD-V); enable IOMMU (AMD-Vi); disable Secure Boot (required for unsigned vfio/nvidia).
4. **Display on iGPU:** ensure the host renders on the Ryzen Vega iGPU so the GTX 1050 is free (D1).
5. **Kernel cmdline:** `amd_iommu=on iommu=pt` + `vfio-pci.ids=<gpu>,<audio>` (the GTX 1050 VGA + its HDMI-audio function); blacklist `nouveau` on the host; `update-initramfs -u`; reboot.
6. **Verify** IOMMU group is clean (GPU + audio ONLY, no other devices) and both functions bound to `vfio-pci`. `install-host.sh` enforces all three hard gates and refuses otherwise — **no ACS override, ever** (H1).

Risk H-RAM: 6 GB total. gpu.dev0 wants 3 GB for the VM; a headless Ubuntu host + libvirt/QEMU needs ~2–3 GB. This is on the edge. Mitigation: for the FX705DD, scale the TE-1 `gpu.dev0` fixture VM RAM to **2 GB** (still a valid proof) and keep host services minimal. Decide at Step 4 based on `free -h` from B3.

---

## 4. Required deployment steps (ordered; each ends at a VALIDATION gate)

> Convention: **[founder]** = physical/account action you perform; **[CTO]** = I produce the
> artifact/command. We STOP at each ✅gate until evidence is reported.

**Step 0 — Prerequisites in hand.** [founder] Confirm: USB stick available; VPS purchasable now (B4); WG key custody plan (B6). ✅gate: starting resources known.

**Step 1 — B3 feasibility.** [founder] Boot live Ubuntu on the FX705DD, run `gpu-feasibility-check.sh`, send back `gpu-report.txt`. [CTO] Read it; rule TE-1b GO / NO-GO; record verdict in PROJECT_STATE. ✅gate: IOMMU groups + VBIOS readability + reset support known; tier decided.

**Step 2 — Provision the VPS (CP + gateway).** [founder] Create the CX22/CX32. [CTO] Write `provision-gateway.sh` (T22) + the CP deploy steps; we run them. ✅gate: `GET /healthz` 200 from the internet; `wg show` shows the hub up; nft DNAT chain present.

**Step 3 — Build + publish the golden image.** [CTO] decide TE-1a (plain) vs TE-1b (driver) image; [founder] run the build on the laptop's Linux session; publish to the VPS HTTP path; record sha256. ✅gate: image + `.sha256` reachable at the URL; sha matches.

**Step 4 — Seed the control plane.** [CTO] SQL: `gpu.dev0` instance type (RAM per H-RAM decision), `images` row → CURRENT, one admin account; [founder] run it; create the host via `POST /v1/admin/hosts` → capture enrollment token + port block. ✅gate: host row ENROLLING; token + port block + derived WG IP recorded.

**Step 5 — Prep + install the host.** [founder] BIOS/kernel/vfio per §3; run `install-host.sh` over SSH with the token. ✅gate: all 3 installer hard gates pass (TE-1b) or are explicitly skipped (TE-1a non-passthrough); agent enrolls; **host appears DRAINING** in `GET /v1/admin/hosts`; first heartbeat shows clean preflight + fresh handshake.

**Step 6 — Gateway peer.** [founder, repo-first] append the host `[Peer]` (AllowedIPs = host /32) + the ranged DNAT rule on the VPS; `wg syncconf` + reload nft. ✅gate: `wg show` handshake to the host; `nc -vz <vps> <first-block-port>` increments the host's nft counter.

**Step 7 — Make placeable.** [founder] either `PATCH /v1/admin/hosts/:id {status:ONLINE}`, or place via admin pin (R-13 works on DRAINING). ✅gate: host eligible / pin path confirmed.

**Step 8 — Create the instance (THE proof begins).** [founder] `POST /v1/instances {ssh_key_id, instance_type:"gpu.dev0"}` via curl; watch state. ✅gate: REQUESTED→SCHEDULED→PROVISIONING→RUNNING within R-33 scaled budget; `GET /v1/instances/:id` shows `ssh_port`, `host_key_fingerprints[]`, `image_version`.

**Step 9 — SSH (TE-1a SUCCESS).** [founder] `ssh ubuntu@<vps> -p <port>` with the key; verify the host-key fingerprint equals the dashboard/API value (R-28). ✅gate: interactive shell in the guest; fingerprint matches.

**Step 10 — nvidia-smi (TE-1b SUCCESS).** [founder] inside the guest: `nvidia-smi`. ✅gate: GPU enumerated correctly. (Only if Step 1 ruled TE-1b GO.)

**Step 11 — Lifecycle proof.** [founder] reboot (`POST :id/reboot`, SSH back ≤ budget); delete (`DELETE`, →DESTROYED); on the host verify zero residue (no domain, dir, nft rule, DHCP reservation — AC-11). ✅gate: reboot + delete + zero-residue all green.

---

## 5. Required validation tests (the AC subset, R-33 scaled budgets)

Binary pass/fail, recorded in the ops journal:

| AC | Check | Budget (R-33 scaled for gpu.dev0) |
|---|---|---|
| AC-3 | CREATE reaches RUNNING | RUNNING p50 ≤ 5 min / hard fail 8 min |
| AC-4 | SSH banner / connect | SSH connect ≤ 10 s after RUNNING |
| AC-5 | hard reboot → SSH back | ≤ 4 min |
| AC-6 | DELETE → DESTROYED | ≤ 2 min |
| AC-7 | **(TE-1b)** in-guest `nvidia-smi` correct | — |
| AC-8 | SCHEDULED reached | ≤ 20 s |
| AC-9 | host-key fingerprint on API == clean `known_hosts` value | exact match (R-28) |
| AC-11 | zero residue after delete | no domain/dir/rule/reservation |
| AC-12 | create API latency | < 2 s |

Plus the load-bearing path facts: heartbeat health columns populate; `host_reachable` true
(fresh heartbeat AND handshake < 300 s); journal carries the full CREATE payload (R-35).

---

## 6. Failure scenarios (symptom → likely cause → action)

| Symptom | Likely cause | Action |
|---|---|---|
| B3: GPU shares IOMMU group with other devices | laptop PCIe topology / no ACS | **TE-1b NO-GO** (no ACS override). Proceed TE-1a; GPU rows wait for TE-2. |
| B3: VBIOS ROM not readable / no reset | laptop VBIOS in ACPI, muxless dGPU | TE-1b high-risk; attempt, but expect possible Code 43 / no-reset. Fall to TE-1a if it fails. |
| `install-host.sh` gate 1/2/3 fails | IOMMU off, not vfio-bound, virt-host-validate | fix BIOS/kernel/vfio per §3; re-run (idempotent). Do NOT bypass gates. |
| Agent registers but stays absent from fleet | wrong control_plane_url / 401 | check `agent.yaml`, token not burned/expired (72 h), logs for `ENROLLMENT TOKEN REJECTED`. |
| No WG handshake host↔gateway | UDP 51820 blocked, wrong keys/endpoint, AllowedIPs | verify peer stanzas both sides, `wg show` latest-handshake; wgwatch bounces after 180 s. |
| RUNNING never reached, stuck PROVISIONING | CREATE pipeline step failed | read agent journal `<command_id>.json` for the failing step + stderr tail; full DELETE body should have left zero residue. |
| SSH banner never appears | guest not booting / DNAT wrong / cloud-init key bad | host `virsh console nh-<id>`; check netshim DNAT rule + reserved IP; verify H8 key. |
| Guest OOM / host thrash | 6GB RAM (H-RAM) | scale gpu.dev0 VM RAM to 2 GB; stop non-essential host services. |
| `nvidia-smi`: "No devices" / Code 43 | driver mismatch, consumer-GPU-in-VM, reset failure | confirm guest driver = 550; for Code 43 the modern driver usually tolerates VMs, but laptop dGPU may not — TE-1b NO-GO, escalate to TE-2. |
| Mass `mass-orphan-blocked` drift after a restart | stale/empty expectation vs journal | EXPECTED safety behavior (R1 cap). Investigate CP state; founder-ack only when confirmed correct. |

## 7. Rollback procedures

- **Instance:** `DELETE /v1/instances/:id` runs the tolerant DELETE pipeline (zero residue). If the host is unreachable, R2 sweepers terminalize (PROVISIONING > 30 min, DELETING > 24 h).
- **Host:** `PATCH RETIRED` once empty, or `POST :id/revoke-token` (R-18) to halt the agent immediately; then remove the gateway peer + DNAT (R-21).
- **Gateway config:** repo-first — every change is a git commit; rollback = `git checkout` + `wg syncconf`/`nft -f` reload. Full gateway is rebuildable < 30 min from `provision-gateway.sh`.
- **Control plane:** additive-only migrations; the DB can be dropped/recreated for TE-1 (no real customers). Backups not required for the throwaway TE-1 DB.
- **Host OS:** the FX705DD can be wiped back to Windows or re-installed; nothing on it is precious.
- **The R1 mass-orphan cap is the technical backstop** against any control-plane state mistake mass-deleting VMs during TE-1 churn.

## 8. Known codebase gaps TE-1 needs (write when we reach the step)

1. **`provision-gateway.sh` (T22) — does not exist.** Written at Step 2. WG hub + nft per §5.3 (`iif <pub-if>` accept on 20000–59999, wg0 new-conn drop, MSS clamp, masquerade, R-21), repo-mirrored with `__FROM_OFFLINE_KEYSTORE__`.
2. **Control-plane deploy recipe (T23 slice)** — minimal: systemd unit for `nodehive-api`, Postgres setup, run migrations. Written at Step 2.
3. **`gpu.dev0` seed SQL + images CURRENT flip + admin SQL** — written at Step 4 (founder runs).
4. **No DNS/TLS assumed for the first proof** — start on IP/HTTP; layer Caddy+DNS only if we want the `gw.nodehive.io`/`api.nodehive.io` names green before TE-2.

These are deployment glue, not features — consistent with "the objective is not more code."

## 9. Execution state tracker

- [ ] Step 0 prerequisites — **WAITING ON FOUNDER**
- [ ] Step 1 B3 feasibility
- [ ] Step 2 VPS (CP + gateway)
- [ ] Step 3 golden image
- [ ] Step 4 seed CP
- [ ] Step 5 host install → DRAINING
- [ ] Step 6 gateway peer
- [ ] Step 7 placeable
- [ ] Step 8 CREATE → RUNNING
- [ ] Step 9 SSH (TE-1a done)
- [ ] Step 10 nvidia-smi (TE-1b done)
- [ ] Step 11 reboot + delete + zero residue
