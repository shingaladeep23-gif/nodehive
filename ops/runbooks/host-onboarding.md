# D9/D13/D20 — Curated host onboarding (TE-2)

Founder checklist: curation → ONLINE. Non-GPU rows are live now; GPU-specific rows are marked
**[B3/TE-2-gated]** (they belong to the golden-image GPU release gate + the Go-Live Gate GPU
subset, T42 — not B3-independent onboarding).

| # | Step | Action | Pass / evidence |
|---|---|---|---|
| 1 | Curation call (D13) | 30-min KYC; live `lspci`, `free -h`, speedtest; §2.6 qualification: 8c/16t + VT-x/SVM + IOMMU, 32 GB RAM, disk ≥ `100 + n×shape_disk_gb`, **uplink ≥ 50 Mbps**, Ubuntu 24.04 headless, 24/7 power | checklist filled. **[GPU: Ampere/Ada ≥8 GB VRAM, 2 PCI functions, Turing-reject — B3/TE-2-gated]** |
| 2 | Create host | `POST /v1/admin/hosts {name, instance_type, port_block_start, disk_budget_gb}` → row **ENROLLING**; `nh_enroll_` token (72 h, single-use) shown once; port block + WG IP reserved | 201; token captured; block unique |
| 3 | Acceptance email (D9) | Host Agreement + unindexed runbook link; **token out-of-band** (separate channel) | sent; token not in repo/logs |
| 4 | VFIO prep | BIOS VT-d/AMD-Vi; kernel `amd_iommu=on iommu=pt`; **vfio-pci ids + initramfs**; reboot; verify clean IOMMU group | **[GPU vfio-bind + clean-group/no-ACS gates — B3/TE-2-gated; installer enforces on GPU hosts]** |
| 5 | Installer over SSH | `agent/installer/install-host.sh`: sha256 verify (R-37), libvirt stack, WG keypair, `agent.yaml`, `base.nft` (H4/H5/H6), libvirt `default` net `<port isolated='yes'/>`, `nodehived.service`. **Prints host WG pubkey** | installer exits 0; `agent.sha256` recorded; WG pubkey printed |
| 6 | Register → DRAINING | agent preflight + imagesync → `POST /agent/register` → **DRAINING (R-12)**; token hash burned; event prints expected `wg_pubkey` (R-21) | `/admin/hosts` shows DRAINING, clean `preflight_errors`, `images_ok` populated, fresh heartbeat |
| 7 | Gateway peer (repo-first, D20) | `ops/gateway/add-host.sh --port-block-start <N> --host-pubkey <key>` after committing the same edit to the repo. Repo first, box second | committed before applied; no drift |
| 8 | Gateway smoke | `wg show` handshake; `nc -vz gw.nodehive.io <first block port>` increments the host counter; **compare printed WG pubkey vs the register event (R-21)** | handshake < 300 s; counter increments; pubkeys match |
| 9 | Go-Live Gate (R-31) | non-GPU rows via admin-pinned instances (R-13): J01 create→RUNNING→SSH, J05 reboot, J08 fingerprints, J10 power-cycle; security rows: `nodehive_base` active, `aa-status`; chaos subset: agent crash, WG drop, disk-full. **[J09 in-guest isolation w/ GPU, GPU-reset ×3, 24 h burn-in — B3/TE-2-gated]** | every non-GPU row green in the ops journal |
| 10 | PATCH ONLINE | gate green → `PATCH /v1/admin/hosts/:id {status:"ONLINE"}`; first heartbeat already auto-corrected `disk_budget_gb` (R-15) | status ONLINE recorded |

Failure handling (§3.4): register 401 → `ENROLLMENT TOKEN REJECTED`, reissue; 409 already_registered →
manual re-enroll; preflight failures → register anyway, errors ride heartbeats, **host never passes the gate**.
