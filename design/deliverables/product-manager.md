# Product Manager — Workflows, Onboarding, V1 Feature Cut
Role: Product Manager. Date: 2026-06-10 (rev 2 — reconciled with control-plane.md and host-agent.md). Conforms to PROJECT_STATE.md (read in full).

## Charter
- Own customer and host workflows end-to-end: signup → instance delete; application → offboarding.
- Own the V1 feature cut-list and the D5 ruling (stop/start/reboot).
- Define onboarding step sequences, screen/API touchpoints, and customer-facing copy (disclosure, interruption semantics).
- Set launch pricing/payout numbers as placeholders for founder sign-off.
- Outputs: this document — journeys, wireframes, copy, cut-list, metrics.
- Not mine: API field-level schemas and auth internals (Control-plane role), agent pipelines (Host-Agent role), screens beyond ASCII intent (UX role).

## Personas

**Customer — "Ravi, indie ML engineer."** Solo dev or 2–5 person team fine-tuning open models, running inference experiments, or rendering. Comfortable with SSH, tmux, and `nvidia-smi`. Price-sensitive; tolerates interruption risk if it's disclosed honestly. Does NOT need: clusters, snapshots, autoscaling. Needs: a working GPU box in <10 minutes, an honest pricing page, and a way to not lose work to a hung VM.

**Host — "Mira, prosumer rig owner."** Owns 1–2 Linux desktops with RTX 3090/4090s (mining refugee, homelab enthusiast, or small studio). 50–500 Mbps uplink, residential or small-business. Can follow a guided install script, will get on a video call, wants predictable monthly payout with near-zero ongoing effort. Will tolerate KYC because supply is invited.

## Customer journey
Every step with its screen/API touchpoint. Phase-0 endpoints per PROJECT_STATE; V1 additions marked **[V1+]** and justified in the cut-list.

| # | Step | Screen | API touchpoint |
|---|------|--------|----------------|
| 1 | Discover; read honest disclosure + interruption semantics | Landing + Pricing page (static) | none |
| 2 | Sign up (email + password; no email verification — per control-plane spec; quota: 1 instance, founder raises on request) | `/signup` | **[V1+]** `POST /v1/auth/signup`, `POST /v1/auth/login` |
| 3 | Land on empty dashboard | `/dashboard` | **[V1+]** `GET /v1/instances` (empty) |
| 4 | Add SSH public key (paste, name it; max 5/account) | `/keys` | **[V1+]** `POST /v1/ssh-keys`, `GET /v1/ssh-keys` |
| 5 | Create instance: one class shown with live count, pick key, accept disclosure checkbox | `/instances/new` | `POST /v1/instances`; **[V1+]** `GET /v1/capacity` (single count) |
| 6 | Watch provisioning (REQUESTED→SCHEDULED→PROVISIONING→RUNNING; poll every 5s) | `/instances/:id` | `GET /v1/instances/:id` |
| 7 | Copy SSH command, connect | `/instances/:id` shows `ssh ubuntu@gw.nodehive.io -p 20007` | none (data path = gateway) |
| 8 | Use the box; reboot from inside if needed (`sudo reboot`) | n/a | none |
| 9 | Hard-reboot a hung VM (RULING below) | `/instances/:id` → "Force reboot" button | **[V1+]** `POST /v1/instances/:id/reboot` |
| 10 | Receive weekly usage email + Stripe payment link (manual, founder-sent) | email | none (billing automation OUT of scope) |
| 11 | Delete instance (typed confirmation; data-destruction warning) | `/instances/:id` → Delete modal | `DELETE /v1/instances/:id` |
| 12 | Failure path: instance hits FAILED → error shown, "not billed, try again" copy | `/instances/:id` | `GET /v1/instances/:id` returns `error_message` |

API access: one API token from `/account` (**[V1+]** `POST /v1/api-keys`, shown once) drives steps 5–11 via curl.

### Wireframe — Create instance (`/instances/new`)
```
+--------------------------------------------------------------+
| NodeHive            Instances | SSH Keys | Pricing | Account |
+--------------------------------------------------------------+
| Create GPU instance                                          |
|                                                              |
| Instance shape (one shape in V1)                             |
|  (o) RTX 4090 24GB · 8 vCPU · 32GB RAM · 200GB    $0.60/hr   |
|      [3 available]   (0 available -> button disabled +       |
|                       "Sold out - email us" mailto link)     |
|                                                              |
| SSH key   [ laptop-key  v ]        (manage keys)             |
| Name      [ ravi-finetune-1     ]                            |
|                                                              |
| [x] I understand: this VM runs on a curated third-party      |
|     host. A skilled host could inspect a running VM — do     |
|     not run data you cannot tolerate exposed. Instance       |
|     disks are NOT backed up. (full terms)                    |
|                                                              |
|                    [ Create instance — $0.60/hr ]            |
+--------------------------------------------------------------+
```

### Wireframe — Instance detail (`/instances/:id`)
```
+--------------------------------------------------------------+
| ravi-finetune-1                          state: ● RUNNING    |
|--------------------------------------------------------------|
| Connect:                                                     |
|   ssh ubuntu@gw.nodehive.io -p 20007          [copy]         |
| Key: laptop-key · Class: RTX 4090 24GB · $0.60/hr            |
| Created: 2026-06-10 14:02 UTC · Uptime: 3h 12m               |
|--------------------------------------------------------------|
| VM unresponsive? Try `sudo reboot` inside the VM first.      |
| [ Force reboot ]   (hard reset — like pulling the power)     |
| [ Delete instance ]                                          |
+--------------------------------------------------------------+
```

### Real copy — pricing-page interruption semantics (LOCKED honesty posture)
> **What "Standard tier" means.** Your instance runs on a curated, identity-verified third-party machine — not a datacenter. A skilled host could inspect a running VM; do not run data you cannot tolerate exposed. Hosts commit to 24 hours' notice before planned maintenance; we email you and you should save your work. Unplanned interruptions (power, ISP, hardware) can and will occasionally happen — interrupted hours are credited, lost work is not recoverable. Instance disks have no backups and no durability guarantee. Treat every instance as ephemeral: keep code in git, push artifacts to object storage you control.

### Real copy — delete confirmation modal
> **Delete ravi-finetune-1?** This permanently destroys the instance and everything on its disk. There are no backups and no undo. Type the instance name to confirm.

## Host journey

| # | Stage | What happens | Touchpoint |
|---|-------|--------------|------------|
| 1 | Application | Host fills form: GPU model, CPU/RAM, disk, uplink speed (speedtest screenshot), location, hours machine can be dedicated | Hosted form (Tally/Google Form) — no host dashboard in V1 |
| 2 | Curation call | 30-min video call with founder; checklist: identity (KYC doc), motivation, hardware verification (live `lspci`, `free -h`, speedtest), expectation-setting (payout, 24h-notice rule, dedicated machine) | Video call + founder checklist (Ops role owns checklist doc) |
| 3 | Acceptance | Founder emails acceptance + Host Agreement (payout terms, notice rules, termination) + install guide; assigns host ID and gateway port block | Email; founder creates host record + agent token in control plane (admin CLI/SQL) |
| 4 | Install | Host installs Ubuntu 24.04, runs guided installer: IOMMU/VFIO checks, GPU binds to vfio-pci at boot, installs libvirt stack + golden image + agent + WireGuard peer config. Hard gate: installer aborts if IOMMU groups are dirty | Install script + runbook (Host-Agent + Ops roles); agent calls `POST /agent/register`, `POST /agent/heartbeat` |
| 5 | First VM (burn-in) | Founder creates a test instance on the new host, SSHes via gateway, runs GPU burn-in 24h, then deletes it. Host goes "live" only after pass | Founder uses normal customer flow + `POST /instances` pinned to host (admin-only pin) |
| 6 | Ongoing ops | Agent heartbeats; host emails founder ≥24h before maintenance; founder relays to affected customer; monthly payout email with GPU-hours statement + manual transfer | Email/Signal; heartbeat alerting (Ops role); no self-serve host UI |
| 7 | Offboarding | Host gives 14 days' notice (or founder terminates for violation). Founder sets host `no_new_instances`, emails affected customers with 7-day migration window, deletes remaining instances at deadline, removes WireGuard peer + DNAT block, sends final payout, marks host retired | Admin flag on host record + runbook (Ops role) |

**Host payout decision:** host receives **65%** of customer revenue for GPU-hours actually billed on their machine, paid monthly, manually (bank transfer/PayPal/Wise). No payout dashboard; a monthly statement email generated from instance start/stop timestamps. Placeholder split — founder sign-off required.

## Onboarding flows

### Customer onboarding (target: signup → SSH in under 10 minutes)
1. Enter email + password at `/signup` (no email verification in V1 — adopted from control-plane spec; account starts at quota 1).
2. Auto-login → `/dashboard` empty state: "No instances yet. First, add an SSH key."
3. `/keys`: paste public key (validated client+server: `ssh-ed25519`/`ssh-rsa` prefix), name it, save.
4. `/instances/new`: one shape shown with live count (`GET /v1/capacity`), select key, name instance, check disclosure box → Create.
5. `/instances/:id` auto-opens; state chip advances REQUESTED → SCHEDULED → PROVISIONING → RUNNING (poll 5s). Expected < 5 min (readiness = SSH banner, per system shape).
6. RUNNING view shows copyable SSH command + first-connect hint (`nvidia-smi` to verify GPU).
7. If FAILED: red banner with `error_message`, copy: "You were not billed for this attempt. Capacity was returned — please try again or email support@nodehive.io." (Includes the no-capacity case: control plane fails a REQUESTED instance after 10 min without placement — PM ratifies that timeout.)

No payment step at signup (billing automation out of scope): first 24 GPU-hours run on trust + founder eyeball; weekly manual invoice afterward; non-payment after 7 days → warning email → instance deleted after 72 more hours. Design seam: `invoices` concept stays out of schema; usage derives from instance timestamps.

### Host onboarding (target: acceptance → live in ≤ 7 days)
1. Submit application form.
2. Founder triage (reject/schedule call within 48h).
3. Curation call: KYC + live hardware verification + expectations script.
4. Acceptance email: Host Agreement to sign, host ID, port block, install guide link.
5. Fresh Ubuntu 24.04 install (dedicated machine, headless on iGPU per D1).
6. Run installer script → hard gates: IOMMU clean, GPU on vfio-pci, golden image checksum OK, WireGuard tunnel up, agent registered + heartbeating.
7. Founder runs 24h burn-in test instance (step 5 of host journey).
8. Pass → host flagged live; capacity appears in `GET /v1/capacity`. Fail → installer/founder debug loop, max 2 retries, then polite decline.

## V1 feature decisions

### RULING (D5): stop/start/reboot in V1
**DECISION: stop/start DEFERRED. Hard reboot SHIPS in V1** as `POST /instances/:id/reboot` + a "Force reboot" button.

Rationale:
- **Stop/start has no V1 economics.** One VM per whole GPU (locked): a stopped VM still pins the GPU and its disk, so the GPU can't be re-rented. With billing automation out of scope, we cannot charge a "stopped" rate — a stopped instance would cost the customer the same as a running one. Zero customer value, two new states, new agent pipelines, new failure modes. Cut.
- **Hard reboot is data-loss insurance, not a luxury.** The realistic failure on prosumer boxes is a hung guest (OOM, driver wedge). Without it, the customer's only recourse for a hung VM is DELETE — destroying their disk — or paging the founder at 3am. Cost to ship is tiny and reuses everything that exists: one new command type (`REBOOT`) on the existing commands queue; agent runs `virsh reset`; **no state-machine change** (RUNNING → RUNNING); readiness re-check is the existing SSH-banner probe; idempotent by nature (resetting a running domain twice is safe).
- Soft reboot needs no feature at all: `sudo reboot` inside the guest works (libvirt keeps the domain). The UI says so before offering force reboot.

### Cut-list

| Feature | V1? | One-line rationale |
|---|---|---|
| Email + password auth, no verification, founder-manual reset | **SHIP** | D7 requires real auth; PM adopts control-plane's spec — no email sending in the signup critical path (magic-link DEFERRED) |
| Open signup with `instance_quota = 1` (founder raises manually) | **SHIP** (ratified) | Control-plane's abuse brake; cheaper than invite codes; matches curated-supply scale |
| One API token per account (for `POST /v1/instances` via curl) | **SHIP** | "API" is in the locked customer experience; one token, shown once, revoke = regenerate |
| Account-level SSH keys (max 5), exactly one injected at create | **SHIP** | Cloud-init injects one key (D2); post-boot key management is the customer's job inside the VM |
| `GET /v1/instances` (list), `GET /v1/capacity` (one available-GPU count) | **SHIP** | Dashboard cannot exist without list; capacity count prevents create-then-wait-10-min-to-learn-sold-out — minimal, read-only additions |
| Hard reboot endpoint + button | **SHIP** | Per RULING above |
| ONE host class at launch (RTX 4090 24GB, fixed shape per D6) | **SHIP** | Single class removes class-picker from create API/screen entirely; second class (3090) is a fast-follow when such a host is actually invited |
| Launch pricing: $0.60/hr; 65% to host | **SHIP** (placeholder) | Concrete numbers unblock pricing page + host agreement; founder sign-off required |
| Manual weekly invoicing via Stripe payment links | **SHIP** (process, not code) | Locked: billing automation out of build scope; this is the manual procedure |
| Host self-serve dashboard | **DEFERRED** | <10 invited hosts; email + monthly statement suffices; founder is the interface |
| Stop/start | **DEFERRED** | Per RULING |
| Waitlist automation | **DEFERRED** | "Sold out — email us" mailto link is enough at V1 scale |
| In-dashboard usage/billing display | **DEFERRED** | Weekly invoice email covers it; no metering pipeline exists by design |

## Success metrics (5)
1. **Time-to-first-SSH**: signup → successful SSH login, median < 10 min (p90 < 30 min).
2. **Provisioning success rate**: instances reaching RUNNING without FAILED ≥ 95%.
3. **Paid utilization**: billed GPU-hours ÷ live-host GPU-hours ≥ 40% by month 3.
4. **Interruption rate**: unplanned interruptions per instance-week ≤ 0.1 (honesty posture: publish it).
5. **Support load**: founder support touches per instance-week ≤ 0.5 (proxy for "buildable/runnable by 1 founder").

## DEFERRED (consolidated)
- Stop/start instance ops — no economics under one-VM-per-GPU without billing automation.
- Second host class (RTX 3090) + class picker at create — fast-follow when a 3090 host is invited; avoids class param in `POST /v1/instances` and a classes endpoint now.
- Magic-link auth / email verification / self-serve password reset — email+password with founder-manual reset is cheaper at V1 user counts.
- Host self-serve dashboard/portal — founder-mediated email ops at <10 hosts.
- In-dashboard billing/usage meters — manual weekly invoices cover V1.
- Waitlist automation — mailto link.
- Multiple SSH keys per instance / key rotation UI — customer manages `authorized_keys` in-guest.
- Instance renaming, tags, projects/teams, org accounts — single-user accounts only.
- Custom images / image selection — exactly one golden image per D2.
- Self-serve host application portal & automated vetting — contradicts curated/invited supply intentionally.
- Customer-visible host identity/location picker — one anonymous pool per class; reduces matching complexity.
- Promised SLA/credits formula beyond "interrupted hours credited" — no SLA overpromising (locked).

## Dependencies
- **Control-plane (control-plane.md)**: add `POST /v1/instances/:id/reboot` + `REBOOT` command type to the spec (currently listed there as deferred "awaiting PM decision" — this document is that decision); add `GET /v1/capacity` (single available-GPU count, no auth-sensitive data); admin mechanism for host-pinned burn-in instances and the `no_new_instances` (DRAINING) host flag. Everything else (auth, ssh-keys CRUD, list endpoint, quota-1 signup, 10-min no-capacity timeout) is adopted as specced.
- **Host-Agent role (host-agent.md)**: REBOOT command handler (`virsh reset` + existing SSH-banner readiness recheck, no state change); installer hard-gate list (IOMMU/VFIO/golden-image checksum) matching host onboarding step 6.
- **Ops/Infra role**: curation-call checklist doc, burn-in runbook, heartbeat alerting, host offboarding runbook, gateway port-block assignment procedure.
- **UX role (ux-designer.md)**: create screen carries the single-shape layout + capacity count and the force-reboot affordance on instance detail per the wireframes here.
- **Founder**: sign-off on placeholder pricing ($0.60/hr), 65% host split, and trust-based first-24h billing posture.

## Conflicts
1. **With PROJECT_STATE: none.** D5 delegates the stop/start/reboot ruling to PM; this document exercises that delegation (hard reboot ships, stop/start stays deferred). All endpoint additions fall under the "V1 may extend minimally — justify every addition" allowance and are justified in the cut-list.
2. **Cross-deliverable, for Program Manager to ratify:** control-plane.md and host-agent.md both list reboot as DEFERRED "awaiting PM decision" / "D5 default stands." This PM ruling supersedes that placeholder; both documents need a one-command-type amendment (`REBOOT` → `virsh reset`, no new instance states). control-plane.md also routes D5 ratification to the Program Manager while PROJECT_STATE assigns it to PM — resolved here in PROJECT_STATE's favor.
3. **Resolved by convergence:** earlier PM positions (magic-link auth, two-class launch) are withdrawn in favor of control-plane.md's email+password spec and a single-class launch, eliminating the class-picker gap in `POST /v1/instances`.
