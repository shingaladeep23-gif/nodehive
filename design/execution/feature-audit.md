# NodeHive feature audit — real vs. partial vs. absent (2026-07-11)

Owner: CTO. Method: read the actual codebase — 15 migrations, 55 HTTP routes, every internal
package, the Windows stubs, the dashboard templates, and the ops scripts — not memory. Each row
cites evidence. Honest by construction: "real" means backend logic that runs and is tested in
the software substrate; it does NOT mean "proven on GPU hardware" or "live in production" unless
stated.

**One nuance up front (matters for every 'real' claim):** the CI/e2e suite drives a **simulated
agent** (`mockhived`, a protocol fixture) against a real Postgres + the real control plane. So
"tested end-to-end" proves the *control-plane + protocol* logic. The **real** Linux agent + KVM
VM + SSH path is proven separately (TE-1a, 2026-06-24) and the real Windows agent enroll live
(M4A-1, 2026-07-10) — but the hypervisor is NOT exercised in CI, and **GPU-in-guest is unproven
on any hardware**.

---

## COLUMN 1 — Real & true in the codebase (backend logic, tested)

| Feature | Evidence |
|---|---|
| Accounts: signup, argon2id, email verify, sessions, API keys, SSH keys | migration 0001; `auth` pkg; `authapi.go`; e2e TestSprint1EndToEnd |
| Instance FSM + scheduler (placement, quota, disk budget, port cursor, pin) | 0003; `scheduler`, `domain`, `sweeper`; e2e + unit |
| Command queue + agent protocol (register/heartbeat/commands/result), frozen wire | `agentapi.go`; `contracts/wire-v1.md`; `mockhived`; TE-0 |
| **Linux** VM lifecycle backend (CREATE/DELETE/REBOOT) | `virtshim` shells to **virsh/qemu-img/cloud-localds**; `pipeline`; **proven TE-1a** (real KVM VM + SSH) |
| Network isolation (2 nft tables H4/H5/H6), WireGuard watch, host-key pinning | `netshim` shells to **nft**; `wgwatch`; `domain.SSHKeyFingerprint` |
| Sweepers (offline flip, requeue, dead-host exit, purges), alerter (edge events + dead-man) | `sweeper`, `alerter`; unit tests vs Postgres |
| Customer dashboard (auth, instances, ssh/api keys, create+disclosure, admin fleet) | `templates/*.html` (11 pages); dashboard e2e |
| Guest-disk encryption (renter LUKS, default-ON 100 GB) | 0008; `nodehive-datavol`; scheduler DataDiskGB; datapath-drill |
| Encrypted checkpoint shuttle (tar→age→rclone/local) | `agent/image/nodehive-checkpoint`; drill PASSED |
| Resume orchestration (host-loss → re-place on compat host → notify) | 0006; `sweeper.stepResumeHostLoss`; `PlaceResume`; e2e |
| Attestation + reputation + quarantine + payout-hold | 0007; `agentapi` verdict; `alerter` teeth; e2e |
| Trusted tier (attested-host scheduler constraint) | scheduler `trusted` clause; e2e |
| **Metering** → weekly usage_lines (resume gaps unbilled, R-25 credits) | 0010; `metering`; DB + e2e |
| **Money**: invoices, prepaid credits, spend caps, host earnings (65%), payout records, HELD-on-hold | 0011; `metering` + `billingapi`; **live-proven over HTTP**; e2e |
| Self-serve host onboarding + quota + structural approval gate | 0009; `hostsapi`; e2e |
| Device authorization (RFC-8628) + /activate | 0009; `deviceauth.go`; e2e |
| Availability windows (weekly UTC schedule; scheduler skip) | 0012; `domain.AvailableAt`; e2e |
| Dynamic multi-class catalog (auto-class self-serve host from reported GPU) | 0013; `catalog` pkg; e2e |
| Multi-admin roles (support tier + role mgmt, self-demote guard) | 0014; `requireSupport`; e2e |
| GDPR account erasure (scrub PII, keep financial ledger) | 0015; `accountapi.go`; e2e |
| Consented host auto-provisioner (hostprep: Hyper-V/DISM, RmGpuVmMode, OEM firmware-WMI, Linux GRUB/vfio) | `agent/internal/hostprep`; `nodehive-hostprep`; live-run on ASUS |
| GPU/host compatibility detection (READY/NEEDS_SETUP/REJECT) | `gpudetect`, `nodehive-hostcheck`; live on real laptop |
| **Windows** agent CORE (service, DPAPI token, disk metrics, preflight, enroll/heartbeat) | `agent_windows.go`, `winstore`, `winpreflight`; **live-proven M4A-1** |
| Linux agent auto-update (ed25519-signed manifest, sha256, shadow-swap+rollback) | `agent/internal/selfupdate`; unit tests |
| OpenAPI 3.1 spec + 3-way sync gate | `docs/openapi.yaml`; `check-openapi-sync.sh` |
| Marketing site + docs (built) | `site/`, `docs/`; copy-honesty gates in CI |
| Ops: deploy/gateway/backup scripts, runbooks, credit SQL | `ops/`; unexecuted against real infra |

---

## COLUMN 2 — Looks done but NOT real end-to-end (stub / computed-not-executed / unprovisioned / unproven)

*This codebase has essentially no "fake frontend" — every dashboard form posts to a real
endpoint. The honest analog of "simulation" here is: present in code but not actually working
end-to-end in the real world.*

| Feature | Why it is not fully real | Evidence |
|---|---|---|
| **GPU passthrough into the guest** (the core product) | Code path exists (rom-file, hostdev) but **`nvidia-smi` in a guest has NEVER run on hardware**. A dev `DevNoPassthrough` mode renders non-GPU VMs. | `pipeline.go` DevNoPassthrough; STATUS TE-1b ❌; te1b-execution-plan |
| **Windows VM serving** | Windows host **enrolls and heartbeats for real**, but CREATE/DELETE/REBOOT are **stubs returning `errM4A2`** — a Windows host cannot run a VM yet. | `stubs_windows.go` (winVirtStub/winNetStub/winProbeStub) |
| **A host actually serving a renter over the internet** | Enrollment is real, but the **gateway WireGuard peer + DNAT are added MANUALLY by the founder** — the control plane only emits a note; there is no auto-peering. No gateway is provisioned. | `agentapi.go` "add gateway peer" note; `ops/gateway/add-host.sh` (manual); no CP peering code |
| **Host gets paid / renter gets charged** | Invoices, payouts, earnings, credits are **computed and stored for real**, but **no money moves** — there is no payment/rail integration; `mark-paid` is a manual admin flip. | `metering`, `billingapi`; payout_accounts store details but nothing disburses |
| **Checkpoint durability across host loss (live)** | The shuttle encrypts + ships for real, but **live R2 upload needs cloud creds** that don't exist; drill used a local store. | `nodehive-checkpoint` REMOTE unset path; STATUS 1B.1 |
| **"Attestation" as cryptographic proof** | It is an **unsigned measured-config report** (honest by design) — deters + detects, does not cryptographically prove integrity. | wire-v1 attestation note; ceilings-to-yes C7 |
| **CI proves the real hypervisor** | CI/e2e run against **`mockhived` (a simulated agent)** — real KVM/Hyper-V is never exercised in CI. Real VM path proven out-of-band (TE-1a), not per-merge. | `mockhived`; qa/e2e uses it |
| **Golden image** | Build script exists; **no published image artifact** — nothing to boot a real instance from yet. | STATUS 1B.3; `build-golden.sh` |
| **Marketing site / docs are LIVE** | Built and gated, but **not deployed** (needs Cloudflare account); publish gates deliberately OPEN. | `site/GATES.md`; STATUS 1A.2 |
| **Money surfaces in the dashboard** | Billing/earnings/payouts/availability/roles are **API + DB real but have NO dashboard page** yet (frontend deferred). | `templates/` has no billing/earnings pages |

---

## COLUMN 3 — Asked for / envisioned but NOT in the codebase at all

| Feature | Status |
|---|---|
| Real payment processor + payout rail (RazorpayX / Wise / MoR) + host KYC | Not built; rails decision open (R-42). Records exist, integration does not. |
| M4A-2 Windows VM backend (hvshim / winnet / wgwin) | Not built (stubs only). Needs a Windows Pro box for the GPU half. |
| Transparent GPU checkpointing (CRIU + cuda-checkpoint) | Not built; researched + un-deferred (ceilings C9). Needs Linux GPU hardware. |
| Gateway auto-peering (CP tells the gateway to add/remove WG peers + DNAT) | Not built; today it is a manual founder step. This is what makes self-serve hosts actually serve. |
| Desktop host app (M4A-4 onboarding/monitor GUI) | Only a shell exists (`nodehive-hostapp`, ran 2026-07-04); not the real app. |
| Abuse tooling / Stripe Radar / fraud screening | Not built (payment-integration-gated). |
| Status page, paging integration, support inbox | Not built (Phase 5 ops). |
| Scale drills, third-party pen test | Not done (Phase 5). |
| GPU-P / DDA VM path on Windows (the actual Windows GPU product) | Not built; hardware spike (M4A-0) not run. |
| KPI / §8 metrics instrumentation | Not built (Phase 5). |
| Multi-region, marketplace search/discovery, spot/bidding pricing | Not envisioned in scope (single-region, fixed founder pricing by design). |

---

## The one-paragraph truth

The **entire two-sided-marketplace control plane is real and tested**: a renter can be created,
placed, run on a **real Linux KVM VM with SSH** (proven), isolated, billed, credited, capped;
a host can self-enroll, be attested, be paid (on paper), set availability, be auto-classed, and
be auto-prepared. What is **NOT real end-to-end** are the three things that need the physical
world: **(1) a GPU actually appearing inside the guest** (never run on hardware), **(2) a host
actually reaching a renter** (gateway peering is manual + unprovisioned), and **(3) money
actually moving** (no rail integration). Windows hosts enroll but **cannot run VMs** (stubs).
Everything in Column 3 is either decision-gated (rails) or hardware-gated (GPU proof, Windows
VMs, CRIU) — not a coding gap.
