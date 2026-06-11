# Documentation System — Technical & Onboarding Docs (V1)

Role: Documentation Lead. Status: V1 design. Conforms to PROJECT_STATE.md (2026-06-10). Aligned with product-manager.md, ux-designer.md, control-plane.md, host-agent.md, vm-infra.md, networking.md, security.md, storage.md; landing-page.md's ownership split ("docs content beyond linking" is mine) adopted.

## Charter

Own the documentation system: what documents exist, who owns each one's content, where they live, and how they stay true to the specs. Author the customer quickstart, host runbook, API reference, and the internal runbook index; publish copy that other roles own (durability, disclosure) verbatim, never paraphrased. Enforce the honesty floor in every doc: forbidden words ("backed up", "durable", "snapshot", "recoverable", any host-blindness claim) never appear. Docs are code: Markdown in git, reviewed in the same PR as the change they describe. Not mine: ToS/AUP legal text (PM), security must-say list (Security), marketing pages (Landing role), test plans (QA).

## Doc tree

Three zones. **Public** = `docs.nodehive.io` (static, linked from landing + dashboard left rail). **Host** = private link emailed at acceptance (not indexed; nothing secret in it, but it is not a marketing surface). **Internal** = private ops repo, plain Markdown, never published.

| # | Document | Zone | Content owner | Source of truth | Audience |
|---|---|---|---|---|---|
| D1 | Customer quickstart — zero to SSH | Public | Docs Lead | PM journey steps 2–8; control-plane API | Customers |
| D2 | Connecting via SSH (fingerprints, keepalive, host-key-changed) | Public | Docs Lead | networking.md (copy lifted verbatim) | Customers |
| D3 | Instance lifecycle & states (badges, force reboot, delete semantics) | Public | Docs Lead | control-plane state machine; UX badge table | Customers |
| D4 | Durability & your data (`/docs/durability`) | Public | Storage Architect | storage.md canonical statement + semantics table, verbatim | Customers |
| D5 | API reference | Public | Docs Lead | control-plane.md endpoint tables | Customers (API users) |
| D6 | Customer FAQ & troubleshooting | Public | Docs Lead | networking failure modes; PM copy | Customers |
| D7 | Pricing / interruption semantics page | Public | PM | product-manager.md (printed, locked posture) | Customers — listed for completeness; Landing role publishes |
| D8 | ToS / AUP / disclosure | Public | PM (Security must-say list 1–8 binding) | security.md §Disclosure | Customers — legal; I verify must-say coverage |
| D9 | Host runbook — prep, install, troubleshooting, FAQ | Host | Docs Lead | vm-infra VFIO runbook + qualification checklist; host-agent enrollment + config spec | Host operators |
| D10 | Host Agreement | Host | PM/Founder | PM host journey; Security host-egress clause | Host operators — legal; not docs-authored |
| D11 | Internal runbook index (`ops/README.md`) | Internal | Docs Lead | this document | Founder + AI agents |
| D12 | Incident response runbook | Internal | Docs Lead (procedures sourced from owners) | networking failure table; host-agent failure matrix; storage watermarks | Founder |
| D13 | Host onboarding runbook (founder side) | Internal | Docs Lead | PM host journey; control-plane admin API; networking gateway append; UX admin wizard | Founder |
| D14 | Host offboarding runbook | Internal | Docs Lead | PM host journey step 7 | Founder |
| D15 | Golden-image release runbook | Internal | VM Infra (build) + Storage (publish/rollout) | vm-infra build steps; storage rollout/rollback | Founder |
| D16 | Gateway provisioning & 30-min rebuild runbook | Internal | Networking Architect | networking.md, kept verbatim in ops repo | Founder |
| D17 | Backup & restore runbook + drill log | Internal | Storage Architect | storage.md (restore order is load-bearing) | Founder |
| D18 | Token & secrets runbooks (enroll reissue, agent-token revoke, manual password reset w/ identity check) | Internal | Security Architect | security.md token lifecycle | Founder |
| D19 | Launch security checklist | Internal | Security Architect | security.md §Checklist, verbatim | Founder |
| D20 | Curation-call checklist & burn-in procedure | Internal | PM + VM Infra | PM host journey step 2; vm-infra qualification checklist | Founder |

Rule: documents owned by another role are mirrored, not rewritten — a docs page may add navigation and formatting only. Any wording change goes through the owning role.

## Host runbook outline (D9)

One document, four parts, sent as a single page with anchors. The installer's terminal output is the interactive guide; this doc is what the host reads before the call and consults when stuck. Aligned step-for-step with vm-infra's VFIO runbook and host-agent's enrollment flow.

1. **Before you start** — what you're committing to (24/7 power, dedicated machine, 24h maintenance notice, customer traffic exits your IP — Host Agreement summary); hardware floor (qualification checklist rows 1–9, including ≥50 Mbps uplink and the RTX 3000/4000-only rule); "your display must run on the iGPU or a second, different-model GPU — the rented GPU has nothing plugged in."
2. **Host prep (with the founder, on the call)** — Ubuntu Server 24.04 fresh install; BIOS walkthrough (VT-x/SVM, IOMMU, primary display = iGPU, CSM off, Above-4G on) lifted from vm-infra step 1; identify the GPU (`lspci -nn | grep -i nvidia`, expect exactly two functions); kernel cmdline + vfio-pci softdep config (vm-infra steps 3–4, commands verbatim); reboot; verify (`dmesg | grep -e DMAR -e AMD-Vi`, `lspci -nnk`, IOMMU group check). Plain-language gate copy: *"If your GPU shares an IOMMU group with anything else, the machine doesn't qualify. We don't use isolation workarounds — that's a promise to renters, not red tape."*
3. **Install & enroll** — receive enrollment token from founder (single-use, expires 72 h); run installer over SSH; what the installer does (hard-gates IOMMU/vfio/image checksum, installs libvirt stack + agent, generates WireGuard keypair, writes `/etc/wireguard/wg0.conf` + `/etc/nodehive/agent.yaml`, prints the WG pubkey the founder adds to the gateway); golden image download (~4.5 GB, 12–15 min at 50 Mbps); "registered + heartbeating" success criteria; the founder's 24 h burn-in instance and what "live" means.
4. **Troubleshooting** — table keyed to installer/agent error strings, rendered verbatim (host-agent dependency): `gpu-not-vfio` → initramfs not updated or wrong IDs, rerun step 2.4; `image-checksum` → re-download runs automatically, check disk; `ENROLLMENT TOKEN REJECTED` → token expired/typo, ask founder for a new one; `IDENTITY LOST — RE-ENROLL REQUIRED` → contact founder; no WG handshake → ISP blocks UDP, see founder (host may be declined); agent up but wizard shows nothing → outbound 443 blocked, installer not run as root.
5. **FAQ** — *Can I use the machine for other things?* No while listed (checklist row 11). *Can renters see my files/LAN?* No: guests reach DHCP/DNS only, LAN and tunnel pivots are dropped, VM-to-VM blocked (security H4–H6). *Can renters get me in legal trouble?* Their traffic exits your IP; outbound mail is blocked, AUP enforced, gateway logs attribute access, you're covered per the Agreement. *How do I do maintenance?* Email ≥24 h ahead; founder relays to customers. *When am I paid?* Monthly statement email, 65% of billed GPU-hours, manual transfer. *How do I quit?* 14 days' notice; offboarding runbook applies.

## Customer quickstart outline (D1)

Target: a terminal-fluent reader from zero to `nvidia-smi` in under 10 minutes (PM metric #1). Every command copy-pasteable; every screen name matches UX wireframes.

1. **Create an account** — `/signup`, email + password (min 10 chars). No card. Accounts start with a 1-instance quota; email us to raise it.
2. **Add your SSH public key** — `/keys` → Add key. No key yet? `ssh-keygen -t ed25519`. Paste the `.pub` line — never the private key.
3. **Create the instance** — `/instances/new`: one shape, live availability count, pick your key, name it, read and check the disclosure box (we mean it — link to D4). Create.
4. **Watch it provision** — Queued → Provisioning → Running, usually under 5 minutes. The page polls itself.
5. **Connect** — copy the command shown: `ssh ubuntu@gw.nodehive.io -p <port>`. **Before you accept the host key, compare the fingerprint with the one on your dashboard** — this is your protection against interception (networking copy, verbatim). First thing to run: `nvidia-smi`.
6. **Use it like a barebones EC2 box** — passwordless sudo, `apt`/`pip` yours, no password login exists. Add `ServerAliveInterval 30` to your SSH config (networking tip, verbatim). Hung VM? `sudo reboot` inside first; the Force-reboot button is a power-pull.
7. **Work like it's ephemeral** — code in git, artifacts to object storage you control; link to D4. Delete from the instance page when done — disk destroyed immediately, no undo.
8. **API in 60 seconds** — create a token at `/api-token`; `curl -H "Authorization: Bearer $TOKEN" https://api.nodehive.io/v1/instances`; link to D5.

## API reference plan (D5)

- **Format: hand-maintained Markdown** mirroring control-plane.md's tables. OpenAPI generation is explicitly deferred by the control-plane role, so the reference is prose-plus-tables with a per-endpoint curl example; no generated artifacts, no Swagger UI.
- **Scope: customer surface only** — `/v1/auth/*`, `/v1/api-keys`, `/v1/ssh-keys`, `/v1/instances` (+ `:id`, DELETE, `:id/reboot` per PM ruling), `GET /v1/instance-types`. Agent endpoints (`/agent/*`) and admin endpoints are documented in the internal ops repo only — they are contracts between us and our own software, not a public API.
- **Page structure**: Conventions (base URL, bearer auth, error envelope `{"error":{"code","message"}}`, UUIDv7 IDs, UTC ISO-8601, state machine diagram); then one section per resource: endpoint table (method, path, request fields, response fields, error codes — lifted from control-plane.md verbatim), one curl request/response pair, honest notes (e.g., `ssh_command` is null until RUNNING; `host_reachable` is a 60-second-freshness signal, not an SLA).
- **Error-code index**: a single table of every `snake_case` code with customer-facing meaning and what to do (`quota_exceeded` → email us; `no_capacity` → instance fails honestly after 10 min, you were not billed).
- **Sync rule (binding)**: any PR that changes an endpoint, field, or error code must update D5 in the same PR — reviewer checklist item. The reference carries a "matches control-plane spec rev" line; QA's regression checklist gets one row: "API reference spot-check: 3 random endpoints match implementation."

## Internal runbooks

**D12 Incident response.** Structure: severity ladder (SEV1 customer-facing outage / data loss risk; SEV2 single host or instance degraded; SEV3 cosmetic), then a "first 15 minutes" page per incident class, each sourced from the owning spec and kept to one screen: gateway down (networking failure #5 — rebuild-from-runbook in 30 min is the HA story); host offline (heartbeat gap → control-plane OFFLINE handling; do NOT auto-evict, surface `host_reachable:false`, founder decides per locked semantics); SSH path broken with VMs running (networking failure table #1/#2 diagnostics verbatim, including the MSS-clamp signature and `ping -M do -s 1352`); stuck instance / FAILED delete → GPU FAULTY quarantine procedure; disk watermark CRITICAL/EMERGENCY (storage table; `virsh resume` after ENOSPC pause); control-plane DB loss → **stop, open D17, do not start the API** (restore order is load-bearing). Every page ends with "what to tell customers" honest-copy snippets pre-approved by PM.

**D13 Host onboarding (founder side).** End-to-end checklist stitching the four owning specs in execution order: application triage → curation call (D20 script: KYC, live `lspci`/`free -h`/speedtest, expectations) → `POST /v1/admin/hosts` (record port block; token shown once, 72 h TTL) → host runs D9 parts 2–3 → founder appends gateway WG peer + DNAT block stanza and reloads (networking onboarding, ~5 min) → verify register + heartbeat in admin wizard → 24 h burn-in instance pinned to host → security checklist rows for this host (IOMMU evidence archived, `nodehive_base` active, `aa-status`) → flip live. Each step names its owning spec section so the runbook never forks from the source.

**D15 Golden-image release.** Two phases, two owners, one document: Build (vm-infra steps 1–9 verbatim: fetch/verify Ubuntu base, driver install, freeze, sshd hardening incl. networking's `ClientAliveInterval 60`/`CountMax 10`, smoke-test gate, sysprep, sparsify) → Publish & roll out (storage runbook verbatim: upload to R2 + registry INSERT as TESTING → canary on one host with a pinned test instance → fleet config push → CURRENT flip last — the scheduler must never reference an image a host lacks) → Rollback (single-tx flip back, REVOKED semantics, running instances untouched) → GPU release gate (real instance, `nvidia-smi` correct) before schedulable.

## Tooling decision

**DECISION: Markdown in git, two repos, one static generator. No wiki, no Notion, no CMS.**

- Public + host docs: `/docs` directory in the main monorepo, built with **MkDocs + Material theme** to static HTML at `docs.nodehive.io`, deployed by the same static pipeline as the landing page (landing-page.md: static, no CMS). Rationale: built-in search and nav for zero JS work; one `mkdocs.yml`; buildable by 1 founder + AI agents.
- Internal runbooks: plain Markdown in the **private ops repo** (the same repo networking already mandates for gateway config mirrors). No build step — read in editor/GitHub. Internal docs never enter the public pipeline by construction (different repo, not a flag).
- Conventions (enforced by review, one page in the ops repo): commands and anything copy-pasteable in monospace; locked copy quoted verbatim with a `<!-- source: <file>#<section> -->` comment; forbidden-words list (storage honesty floor + security binding rule) checked with a grep in CI (`grep -riE 'backed up|durable|snapshot|recoverable|encrypted at rest' docs/` must return only the durability page's explicit negations).
- Docs-or-it-didn't-ship: launch checklist gains one row — D1–D6 and D9 published and spot-checked against a real instance walk-through before the first paying customer.

## DEFERRED

- Generated API docs (OpenAPI/Swagger) — control plane defers OpenAPI; hand tables are cheaper below ~20 endpoints.
- Versioned docs / changelog site — git history is the changelog at V1 scale.
- Searchable internal knowledge base — the ops repo README index is enough for one founder.
- Video walkthroughs / GIFs — terminal-fluent audience; text + copy buttons win.
- Localization — English only.
- Public status page authoring — "status" footer link exists; a manual static page suffices until there's something to automate.
- In-dashboard contextual help beyond the Docs link — UX rail link covers it.
- Host self-serve troubleshooting portal — founder is on the call; D9 part 4 is the portal.
- Docs feedback widget — `hello@nodehive.io` footer on every page.

## Dependencies

- **Control Plane**: frozen endpoint/field/error tables as D5 source; commitment to the same-PR docs-sync rule; final name for the availability endpoint (see Conflicts #1).
- **PM**: pricing numbers and shape table resolution (Conflicts #4) — D1/D7 print them; ToS/AUP final text; pre-approved "what to tell customers" incident snippets; ratify the public-API-only scope of D5.
- **VM Infra**: VFIO runbook and qualification checklist final text (D9 source); image build steps for D15.
- **Host Agent**: canonical list of installer/agent error strings (D9 troubleshooting prints them verbatim); `agent.yaml` reference block.
- **Networking**: fingerprint-verification and keepalive copy (lifted verbatim into D1/D2); gateway runbook text for D16; MTU diagnostic for D12.
- **Security**: must-say compliance review of D1–D6, D9 before publish; token lifecycle table for D18; confirm 72 h enrollment TTL for D9/D13 copy.
- **Storage**: durability statement + semantics table verbatim (D4); restore runbook (D17); rollout/rollback for D15.
- **UX/Dashboard**: Docs link target confirmed (`docs.nodehive.io`); error-state copy stays in sync with D6.
- **Landing role**: shared static deploy pipeline; cross-links (their "docs" footer → my tree).
- **QA**: adopt the API-reference spot-check row in regression.

## Conflicts

1. **Availability endpoint has three names**: PM says `GET /v1/capacity`, control-plane.md specs `GET /v1/instance-types` (with availability count), ux-designer.md asks for `GET /v1/classes`. Same read, one endpoint needed. Docs will document control-plane's `GET /v1/instance-types` (it owns the API); PM/Coordinator should ratify and sync the other two deliverables.
2. **Enrollment-token TTL**: security.md mandates 72 h; ux-designer.md's admin wizard copy says "valid 24h". Docs use 72 h (Security owns token lifecycle); wizard copy needs a one-word fix. Also the wizard shows prefix `nhe_` vs the specced `nh_enroll_` — docs use `nh_enroll_`.
3. **Host uplink floor**: vm-infra qualification requires ≥50 Mbps; ux-designer.md's wizard checklist says "25 Mbps+ upload". D9 uses 50 Mbps (VM Infra owns qualification); flagging for sync.
4. **Instance shape mismatch (already flagged by Security #4, still open)**: PM/UX wireframes show RTX 4090 at 8 vCPU/32 GB/200 GB; vm-infra's `gpu.c1` is 28 vCPU/48 GB/500 GB; control-plane's example type id is `rtx4090.1x` vs vm-infra's `gpu.c1` naming. D1/D7 cannot print a spec table until PM resolves; docs carry a `<!-- BLOCKED: shape table -->` marker.
5. **With PROJECT_STATE.md: none.**
