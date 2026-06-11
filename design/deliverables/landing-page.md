# Landing Page Team — Marketing Site: Structure, Copy, Honesty Constraints (V1)

Role: Landing Page Team. Status: V1 design. Conforms to PROJECT_STATE.md (2026-06-10). Aligned with product-manager.md (disclosure + interruption copy, single-class launch, pricing placeholders), ux-designer.md (landing wireframe + tone), security.md (must-say items 1–8, trust-box copy), storage.md (durability statement), vm-infra.md (host qualification checklist), networking.md (SSH path facts).

## Charter
- Own the public marketing site: information architecture, every word of customer-facing pre-login copy, and the honesty constraints that bind all marketing claims.
- Lift locked copy verbatim from PM (disclosure, interruption semantics) and Security (trust box); never paraphrase locked wording.
- Recruit curated hosts via a hosts page that filters out unqualified applicants before they reach the founder.
- Static site, server-rendered, no CMS, buildable by 1 founder + AI agents.
- Not mine: dashboard screens (UX), docs content beyond linking (Storage/Networking own durability/fingerprint pages), ToS/AUP legal text (PM owns; Security owns the must-say list).

## Site map

| Path | Page | Content owner | Notes |
|---|---|---|---|
| `/` | Homepage | this doc | Headline, terminal demo, features, how-it-works, pricing, trust box, FAQ |
| `/pricing` | Pricing | this doc + PM | One class card + PM's interruption-semantics block verbatim (LOCKED: printed on pricing page) |
| `/hosts` | Host recruiting | this doc | Pitch, requirements, earnings framing, application link (external form per PM host journey step 1) |
| `/docs` | Docs index | Storage/Networking/UX | Quickstart, `/docs/durability` (Storage's canonical statement), fingerprint verification, force-reboot guidance |
| `/terms` | ToS + AUP | PM/Security | Carries Security must-say items 1–8 not already on `/` and `/pricing` |
| `/signup`, `/signin` | App entry | UX | Not marketing pages; nav links only |

Nav (matches UX wireframe): `NodeHive · Pricing · Docs · Hosts · [Sign in]`. Footer: `nodehive.io · docs · terms · hosts · hello@nodehive.io`. Single public contact address: **hello@nodehive.io** (decision — see Conflicts #3). No status page in V1 (DEFERRED; see Conflicts #4).

## Homepage copy

**Headline (verbatim from UX wireframe, adopted):**
> Raw GPU boxes. SSH in minutes.

**Subhead:**
> Whole NVIDIA GPUs on vetted independent Linux hosts. No notebooks, no lock-in, no fine print hidden in the fine print. Just an Ubuntu 24.04 VM with a GPU in it — `ssh` in and run `nvidia-smi`.

Hero terminal (static, per UX wireframe):
```
$ ssh ubuntu@gw.nodehive.io -p 20014
ubuntu@nh-3f2a91c4:~$ nvidia-smi
| NVIDIA GeForce RTX 4090 | 24576MiB |
```
Primary CTA: `[ Get a GPU → ]` → `/signup`. Secondary link: "Read the honest fine print ↓" (anchors to trust box).

**Three feature blocks:**

1. **The whole GPU. Actually.**
   One VM per GPU, full VFIO passthrough. No timeslicing, no MIG slices, no noisy neighbors on your card. What `nvidia-smi` shows is what you have.

2. **A real Linux box, ready in minutes.**
   Ubuntu 24.04 with the NVIDIA driver pre-baked. Passwordless `sudo`, `apt` and `pip` work like any EC2 box. Your SSH key is injected at first boot; password login doesn't exist.

3. **Honest by design.**
   Your instance runs on a curated, identity-verified person's machine — not a datacenter. We print exactly what that means (host visibility, interruptions, no backups) before you click Create, not after something breaks.

**How it works (3 steps):**

1. **Add your SSH key.** Sign up with an email, paste your public key (`ssh-keygen -t ed25519` if you don't have one). No card required.
2. **Create an instance.** One shape, one price, live availability shown. You'll check a box confirming you've read the host-visibility disclosure — we mean it.
3. **SSH in.** Usually under 5 minutes. Copy the command from your dashboard, verify the host-key fingerprint we show you, and run `nvidia-smi`.

**Pricing section (homepage summary; full version on `/pricing`):**

One card at launch (single class per PM cut-list — see Conflicts #1):

> **RTX 4090 · 24 GB VRAM**
> 8 vCPU / 32 GB RAM / 200 GB NVMe disk
> **$0.60 / hour** — billed for hours your instance is reachable. Unreachable hours are credited.
> No card at signup. Weekly invoice by email. New accounts start with a 1-instance limit — email us to raise it.
> [ Create instance ] · Sold out? hello@nodehive.io for the waitlist.

(Shape numbers print PM's create-screen spec; vm-infra's `gpu.c1` differs — Conflicts #2. Price is a placeholder pending founder sign-off.)

**Trust box (verbatim from security.md, ship-ready, placed above the footer on `/` and `/pricing`):**

> **Honest by design.** Your instance runs on a real person's machine — curated, identity-verified, and known to us, but not a datacenter. A skilled host could inspect a running VM, so don't put data on it that you couldn't tolerate exposed. Disks aren't encrypted at rest and aren't forensically wiped on delete. GPU memory may carry residue between renters. Your traffic exits through the host's own internet connection. We log connection metadata at our gateway for 30 days for abuse handling — never your session contents, which are encrypted end-to-end between you and your VM. If a vendor tells you their distributed cloud is as private as AWS, they're lying. We won't.

**`/pricing` additionally carries PM's interruption-semantics block verbatim (LOCKED):**

> **What "Standard tier" means.** Your instance runs on a curated, identity-verified third-party machine — not a datacenter. A skilled host could inspect a running VM; do not run data you cannot tolerate exposed. Hosts commit to 24 hours' notice before planned maintenance; we email you and you should save your work. Unplanned interruptions (power, ISP, hardware) can and will occasionally happen — interrupted hours are credited, lost work is not recoverable. Instance disks have no backups and no durability guarantee. Treat every instance as ephemeral: keep code in git, push artifacts to object storage you control.

**FAQ (8 Q&As, on `/` below the trust box):**

**1. Can the person who owns the host machine see my data?**
A skilled host operator could inspect a running VM — memory and disk. We don't pretend otherwise: there is no technical confidentiality from the host in V1. What protects you is procedure, not magic: every host is invited, identity-verified, under a signed agreement, and personally known to us. Do not run data you cannot tolerate exposed.

**2. What happens when a host goes offline?**
Your instance becomes unreachable and your dashboard says so. You are not billed for unreachable hours. Hosts commit to 24 hours' notice for planned maintenance; unplanned interruptions (power, ISP, hardware) can and will occasionally happen. Interrupted hours are credited — lost work is not recoverable. If the host's hardware dies, your disk is permanently gone.

**3. Are there backups? What happens when I delete an instance?**
No backups, no snapshots, no undo — by design, and we say so before you create. Your disk is a single file on one consumer NVMe drive. Deleting an instance destroys it immediately; "destroyed" means unlinked from the host's filesystem, not forensically shredded. Treat every instance as ephemeral: code in git, artifacts in storage you control. Full details: `/docs/durability`.

**4. What exactly do I get?**
A KVM virtual machine running Ubuntu 24.04 with the NVIDIA driver pre-installed, a whole physical GPU passed through (no sharing), passwordless `sudo`, and outbound internet. It behaves like a barebones EC2 GPU box. No control panel inside the VM, no pre-installed frameworks — `pip install` what you need.

**5. How do I connect, and how do I know nobody's intercepting my SSH session?**
`ssh ubuntu@gw.nodehive.io -p <your port>`. Traffic passes through our gateway, but SSH is encrypted end-to-end between you and your VM — the gateway can't read it. Your dashboard shows your instance's host-key fingerprint; verify it on first connect. That's your protection against interception, and it's why we show it.

**6. Can I stop or pause my instance to save money?**
No. One VM owns one whole GPU, so a stopped instance would still block the GPU and cost the same — we'd rather not fake a feature. You can `sudo reboot` inside the VM, and there's a Force-reboot button for a hung VM (hard reset — like pulling the power). To stop paying, delete the instance — which destroys its disk.

**7. How does billing work?**
$0.60/hour while your instance exists and is reachable. No card at signup. We email you a weekly statement with a payment link. Unreachable hours are credited automatically. New accounts can run 1 instance; email hello@nodehive.io and we'll raise it after a quick chat.

**8. Why does my VM's public IP look like a home connection? What do you log?**
Because it is one — traffic exits through the host's residential or small-business connection; expect consumer-grade IP reputation and geolocation. Outbound port 25 is blocked. Our gateway logs connection metadata (source IP, ports, timestamps, byte counts) for abuse attribution — kept 30 days, then deleted; session contents are never visible to us. Acceptable use: no unlawful content, no attacking anyone, no resale of access. Violations end the instance and the account.

## Hosts page copy (`/hosts`)

**Headline:** Your idle RTX rig can earn its keep.

**Pitch:**
> NodeHive rents SSH-accessible GPU VMs to ML engineers — and the GPUs live in machines like yours. We are not a permissionless marketplace: supply is invited, identity-verified, and small enough that the founder talks to every host. You dedicate a Linux machine; we handle customers, scheduling, networking, and support. Your machine accepts no inbound connections — our agent dials out. You earn 65% of the revenue your GPU bills, paid monthly.

**What we ask of you (lifted from the VM-infra host qualification checklist — read before applying):**

| Requirement | Minimum |
|---|---|
| GPU | NVIDIA RTX 3000/4000 series, ≥ 8 GB VRAM, one whole GPU dedicated to NodeHive (RTX 20xx is not supported) |
| Display | Your monitor runs off the iGPU or a *different* GPU — the dedicated card has nothing plugged in |
| CPU | 8 cores / 16 threads with virtualization + IOMMU support (we verify on a call) |
| RAM | 32 GB (64 GB preferred) |
| Disk | NVMe SSD with ≥ 1 TB free for us |
| Internet | ≥ 50 Mbps up *and* down, sustained; ISP that doesn't block UDP |
| OS | Fresh Ubuntu 24.04 Server, headless, dedicated to this (our installer checks everything and refuses politely if hardware isolation isn't clean) |
| Commitment | 24/7 power, no other heavy workloads, 24 hours' notice before planned maintenance, 14 days' notice if you want out |
| Identity | KYC on a 30-minute video call with the founder — supply is invited, not anonymous |

**Earnings (no fabricated numbers — this is the policy):**
> You earn **65% of customer revenue for GPU-hours actually billed on your machine**. At today's launch price of $0.60/hour, that's **$0.39 per billed GPU-hour**, paid monthly by bank transfer with an itemized statement. We will not show you a "projected monthly earnings" figure, because we'd be making it up: utilization at launch is unknown and hours your machine is offline or idle bill nothing — so they pay nothing. When we have real utilization data, we'll publish it.

**What you accept (honesty cuts both ways):**
> Customer traffic exits from *your* IP address. We block outbound mail, enforce an acceptable-use policy, verify every customer's payment trail, and keep gateway attribution logs to back you up in any complaint — but you accept residual abuse-complaint risk, and it's in the Host Agreement in plain words.

**Process:** Apply (form: GPU model, CPU/RAM, disk, speedtest screenshot, location, dedication hours) → 30-min video call (identity, live hardware check, expectations) → guided installer on fresh Ubuntu 24.04 → 24-hour burn-in test we run → you're live. Target: live within 7 days of acceptance.

CTA: `[ Apply to host ]` (links to the hosted form per PM host journey) · Questions: hello@nodehive.io

## Honesty constraints

Claims we must NOT make, anywhere on the site, ever (binding on all future copy edits):

| # | Banned claim | Why / source |
|---|---|---|
| 1 | Any encryption-at-rest, secure deletion, or host-blindness claim | Security binding rule: zero technical confidentiality from host |
| 2 | "Backed up", "durable", "snapshot", "recoverable" about instance disks | Storage honesty floor; the word is **ephemeral** |
| 3 | Any uptime percentage, SLA, or availability guarantee | LOCKED: no SLA overpromising; only "interrupted hours are credited" |
| 4 | "Datacenter", "enterprise-grade", "tier-N" infrastructure language | Hosts are prosumer machines; saying so is the product |
| 5 | Projected/typical host earnings per month | Utilization unknown; only the split (65%) and per-billed-hour rate are real |
| 6 | "Instant" provisioning | Readiness is SSH-banner-verified; say "usually under 5 minutes" |
| 7 | "Unlimited bandwidth/traffic" | Gateway VPS uplink is the bandwidth ceiling (networking.md) |
| 8 | "As private/secure as AWS/GCP" or any big-cloud equivalence | Trust box explicitly disclaims this |
| 9 | Confidential computing, TEE, attestation in any form | Out of V1 scope (LOCKED) |
| 10 | "We never log" / "zero logs" | Gateway logs connection metadata 30 days; disclosed, not denied |

Enforcement: launch checklist item 9 greps the built site for banned strings.

## Launch checklist

| # | Item | Gate |
|---|---|---|
| 1 | Founder signs off $0.60/hr price and 65% host split | Blocks publishing any number |
| 2 | Shape numbers reconciled (PM 8/32/200 vs vm-infra gpu.c1 28/48/500) | Blocks pricing card + hosts page (Conflicts #2) |
| 3 | PM interruption-semantics block on `/pricing`, verbatim | LOCKED requirement |
| 4 | Security must-say items 1–8 present across `/`, `/pricing`, `/terms` | Security checklist #18; Security reviews final copy |
| 5 | Trust box verbatim from security.md on `/` and `/pricing` | No paraphrasing |
| 6 | FAQ answers diffed against PM/Security/Storage wording | No drift from locked copy |
| 7 | Hosts-page requirements match vm-infra checklist (current rev) | Re-verify at publish |
| 8 | ToS/AUP final text live at `/terms` (PM) incl. host-egress clause | Required before first signup |
| 9 | Banned-claims grep of built site (strings from Honesty table) passes | Zero hits |
| 10 | All links resolve: signup, docs/durability, host application form, hello@nodehive.io | Manual click-through |
| 11 | DNS: nodehive.io site live, HTTPS only, HSTS | Matches security posture |
| 12 | UX landing wireframe updated to single-class pricing | Conflicts #1 resolved |

## DEFERRED
- Status page — no monitoring product exists; footer link cut until one does.
- Blog / SEO content / changelog — zero leverage before first customers.
- Testimonials, logos, social proof — none exist; fabricating any violates the posture.
- Comparison/"vs AWS" pages — invites claims the honesty table bans.
- Second pricing card (RTX 3090) — follows PM's single-class launch; UX card design exists for fast-follow.
- Live capacity count on marketing pages — availability shown at create; keeps the site fully static.
- Self-serve host application portal — hosted form + founder triage per PM; contradicts curated supply.
- Newsletter/waitlist automation — mailto link per PM cut-list.
- Analytics beyond server logs — no third-party trackers.
- Dark mode / animations — zero revenue impact.

## Dependencies
- **Founder**: sign-off on $0.60/hr and 65% split before any number is published (checklist 1).
- **PM**: arbitrate the shape mismatch (Conflicts #2); final ToS/AUP text incl. host-egress clause; confirm hello@nodehive.io as the single public address; ratify the hosts-page earnings framing.
- **Security**: review final copy against must-say items 1–8 (their checklist #18); confirm trust-box verbatim use.
- **UX**: update landing wireframe to single-class pricing; site adopts their tone, nav, and hero layout.
- **VM Infra**: notify on any host-qualification checklist change — `/hosts` requirements mirror it.
- **Storage**: publish `/docs/durability` (FAQ 3 links to it).
- **Networking**: DNS for nodehive.io; confirm gw.nodehive.io appears in copy exactly as customers will use it.

## Conflicts
1. **UX vs PM on launch classes**: ux-designer.md's landing wireframe shows two pricing cards (RTX 4090 $0.60 + RTX 3090 $0.35); product-manager.md's cut-list ships ONE class (4090), with 3090 as fast-follow. This site follows PM; UX wireframe needs a one-card revision. Program Manager to ratify.
2. **Instance shape mismatch** (already flagged by security.md #4): PM/UX print 8 vCPU / 32 GB / 200 GB for the RTX 4090; vm-infra.md's `gpu.c1` is 28 vCPU / 48 GB / 500 GB. Pricing copy here prints PM's numbers provisionally; publishing is gated on resolution (checklist 2).
3. **Public contact address**: PM's failure copy uses support@nodehive.io; UX uses hello@nodehive.io everywhere. Decision here: hello@nodehive.io is the single public address; PM's in-app failure copy should be amended to match.
4. **Status page**: UX footer wireframe lists "status"; no role designed one. Cut from the marketing footer (DEFERRED) — flagging so UX and this site stay consistent.
5. **With PROJECT_STATE: none.** Interruption semantics are printed on the pricing page (locked requirement), the standard-tier disclosure appears verbatim, no SLA or confidentiality claims are made anywhere.
