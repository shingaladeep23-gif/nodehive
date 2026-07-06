# NodeHive — PM DECISIONS (Program Manager rulings, wave-2 consolidation)
Author: Program Manager. Date: 2026-06-10.
Status: BINDING. Every ruling below supersedes contradicting text in any deliverable. Owners listed per ruling must amend their documents BEFORE build starts (Phase 0 reconciliation sweep). Bias applied throughout: smallest shippable, honesty posture, 1 founder + AI agents.

Review verdict summary: 14 of 15 deliverables approve-with-changes, docs-lead.md approved clean. No blocks. All REQUIRED reviewer findings are converted into rulings or mandatory amendments below.

---

## 1. CONFLICT LOG

Format: ID — conflict — **RULING** — rationale (one line) — amendment owner(s).

### A. The four known wave-1 conflicts

**R-01 — Auth mechanism (magic-link vs email+password).**
RULING: Email+password per control-plane.md (argon2id, hashed sessions, HttpOnly/Secure/SameSite=Lax). Formal line for PROJECT_STATE: "D7-V1: email+password per control-plane.md Auth." Additionally (security F-CP-3, mandatory): ship email verification at signup and a defined password-reset identity floor (reset only to the verified address; manual resets require reply-from-registered-address). 
Rationale: PM already withdrew magic-link; only the formal ruling was owed — this is it. 
Amend: ux-designer.md (delete stale Conflict #1), control-plane.md (add email verification + reset floor), PROJECT_STATE.md (Coordinator adds the D7-V1 line).

**R-02 — D5 reboot ruling propagation.**
RULING: Hard reboot SHIPS. control-plane.md MUST amend: (a) `REBOOT_VM` added to commands.type CHECK, max_attempts=3; (b) `POST /v1/instances/:id/reboot`, owner-scoped authz, idempotent; (c) 409 while another command is in-flight; DELETE waits for reboot terminal; (d) terminal reboot failure leaves instance RUNNING + founder event + customer-visible error. host-agent.md is already compliant. Security restates H8's invariant against the shipped command set including customer-triggered REBOOT_VM. Failure-injection adds reboot rows (R-33). vm-infra deletes its stale "D5 default stands" bullet.
Rationale: PM ruled under PROJECT_STATE's explicit delegation; five documents already build against it; control-plane.md is the last holdout.
Amend: control-plane.md, security.md, failure-injection.md, vm-infra.md.

**R-03 — Class/availability API triplication (`GET /v1/capacity` vs `GET /v1/instance-types` vs `GET /v1/classes`).**
RULING: `GET /v1/instance-types` is the single canonical availability/class endpoint (authenticated; `available_count` subsumes the capacity read). PM withdraws `GET /v1/capacity`; UX withdraws `GET /v1/classes` + `host_class`. `instance_type` is accepted on `POST /v1/instances` always (optional while one class exists); Dashboard sends it always — ratified as forward-compatible.
Rationale: Dashboard G7, Docs, QA, IT, and TRB all converged on instance-types; it survives the 3090 fast-follow with zero new endpoints.
Amend: product-manager.md, ux-designer.md; control-plane.md adds one line ratifying always-accepted `instance_type`.

**R-04 — Pricing placeholders ($0.60/hr customer, 65% host split, $0.39/billed-GPU-hour derived).**
RULING: Confirmed as the ONLY candidate numbers; this is an EXTERNAL FOUNDER BLOCKER, not a design conflict (see §5). UX's invented $0.35/hr RTX 3090 price is PURGED — no 3090 number exists anywhere until fast-follow; founder sign-off must cover a closed set of numbers.
Rationale: design is complete around the placeholders; publishing is gated, building is not.
Amend: ux-designer.md (remove $0.35 card).

### B. Launch class, shape, and naming

**R-05 — Instance shape (PM/UX 8 vCPU/32 GB/200 GB vs vm-infra gpu.c1 28 vCPU/48 GB/500 GB).**
RULING: vm-infra's gpu.c1 shape is canonical: **28 vCPU / 48 GB RAM / 500 GB disk** per RTX 4090 instance. PM's wireframe numbers were placeholders; vm-infra owns shapes and derived gpu.c1 from host-qualification math; storage's disk-budget formula already keys off 500 GB; QA already tests against vm-infra.
Rationale: shape must be what a qualified host can actually deliver — the qualification owner wins; copy follows reality, never the reverse.
Amend: product-manager.md, ux-designer.md, landing-page.md (pricing card + /hosts disk requirement), docs-lead.md (unblock D1/D7 shape table), dashboard.md (disclosure copy).

**R-06 — Single-class launch (PM one class vs UX two pricing cards).**
RULING: ONE launch class — RTX 4090 only. RTX 3090 is fast-follow. UX revises landing and create-form wireframes to one card. vm-infra marks class-a/b as qualification-reference only; exactly one `instance_types` seed row ships.
Rationale: PM already ruled; halves copy, seed data, and qualification plumbing for launch.
Amend: ux-designer.md, vm-infra.md.

**R-07 — Customer-visible type naming (`rtx4090.1x` vs `gpu.c1`).**
RULING: API/customer-visible instance_type id = `rtx4090.1x` (control plane owns API naming). `gpu.a1/b1/c1` remain internal host-qualification vocabulary only — never printed to customers.
Rationale: customers buy a GPU, not a host class; one public name, one internal name, mapped once.
Amend: docs-lead.md (D1/D7 print rtx4090.1x), vm-infra.md (note the mapping).

### C. Core protocol and control-plane spec (the unbuildable-until-fixed set)

**R-08 — Heartbeat protocol forked four ways.**
RULING: control-plane.md adopts the MERGED heartbeat contract as the single wire spec. Request adds (additive): `wg_handshake_age_s`, `disk_free_gb`, `disk_total_gb`, `preflight_errors[]`, `drift[]`, `images_ok[]`. Response = `{ expected_instances: [...] }` — MANDATORY full expectation list (FI R4 ratified), not `{}`, not a delta. host-agent.md's field tables are the wire-format source of truth; control-plane.md mirrors them verbatim.
Rationale: the locked reconcile semantics ("compare libvirt reality vs control-plane expectation") are impossible without an expectation channel; four documents demanded this merge; zero new endpoints.
Amend: control-plane.md (primary), networking.md + storage.md (cite the merged contract).

**R-09 — CREATE_VM payload / register-response field hygiene.**
RULING: control-plane drops `hostname` from the CREATE_VM payload (agent derives `nh-<first-8-hex>` from vm_name — that derivation is the contract) and drops unused `vm_shape`/`image_version` from the register response (register-time image_version also conflicts with storage's rollout flow).
Rationale: a "verbatim contract" containing fields the other side never reads is a drift generator.
Amend: control-plane.md; host-agent.md states the hostname derivation as contract text.

**R-10 — Image-version source of truth (instance_types.image_version vs storage's images table).**
RULING: storage.md's `images` table with the one-CURRENT partial unique index WINS. control-plane drops/re-points `instance_types.image_version`; `instances.image_version` is stamped from CURRENT at scheduling. Add storage's noted rider: becomes per-class CURRENT if a second class ever needs a different image line.
Rationale: one source of image truth; storage owns the registry/rollout/rollback lifecycle end to end.
Amend: control-plane.md, storage.md (rider line).

**R-11 — Port selection (control-plane lowest-free vs networking per-host cursor).**
RULING: per-host cursor. Also add `CHECK port_block_start <= 59000` to hosts (gateway accept range bound).
Rationale: avoids immediate port recycling → "REMOTE HOST IDENTIFICATION HAS CHANGED" scares for returning customers; one-line change in the allocation transaction; TRB concurs.
Amend: control-plane.md; QA NET-7 / IT J08 assert "rare host-key-changed" accordingly.

**R-12 — New-host activation gap (register → ONLINE before gateway peer/burn-in exists).**
RULING: `/agent/register` transitions host to **DRAINING** (not ONLINE). Founder PATCHes ONLINE only after (a) gateway WG peer + DNAT block installed, (b) gateway smoke test passes, (c) the unified Host Go-Live Gate (R-31) passes. Networking's onboarding runbook adds this as an explicit step.
Rationale: closes the hole where a customer instance reaches RUNNING with no working public SSH path; gives PM's "live only after burn-in" rule a mechanism.
Amend: control-plane.md, networking.md.

**R-13 — Admin host-pin mechanism (missing; burn-in and image canary depend on it).**
RULING: minimal mechanism — admin-only optional `host_id` field on `POST /v1/instances` (honored only for is_admin accounts; scheduler bypasses spread-first and places on the named host even when DRAINING). No new endpoint.
Rationale: PM host-journey step 5, storage rollout step 3, QA TE-2, and IT J09/Gate-3 all need it; this is the smallest shape that works with R-12's DRAINING-first flow.
Amend: control-plane.md.

**R-14 — ACK-on-fetch attempt accounting (two lost long-poll responses exhaust CREATE max_attempts=2).**
RULING: CREATE max_attempts=3 (aligns with REBOOT_VM's 3). DELETE stays 5.
Rationale: cheapest fix to a real lost-response failure mode; no semantics change.
Amend: control-plane.md.

**R-15 — Scheduler disk clause.**
RULING: adopt storage's clause — `hosts.disk_budget_gb`, reserve-as-if-full sum filter, plus `disk_free_gb > 75` heartbeat backstop. `disk_budget_gb` is entered by the founder at `POST /v1/admin/hosts` (curation-call figure) and auto-corrected from the first heartbeat's `disk_total_gb`.
Rationale: nothing else stops placement onto a disk-critical host; the measurement question is settled by trusting the machine over the phone call.
Amend: control-plane.md, storage.md (measurement note).

**R-16 — Dead-host state-machine exits (FI R2) + alert consumers (FI R3) + mass-orphan cap (FI R1).**
RULING: ALL THREE RATIFIED. R2: PROVISIONING + host OFFLINE > 30 min → FAILED(host_lost_mid_provision), GPU→FAULTY; DELETING + host OFFLINE > 24 h → FAILED, GPU→FAULTY. R3: control plane consumes `wg_handshake_age_s > 300` (host.tunnel_down), non-empty `preflight_errors`, any `drift[]` → founder-email events. R1: agent caps orphan-cleans at 1 per reconcile pass; more orphans → mass-orphan-blocked drift entry + founder ack required. Cap of exactly 1 confirmed for V1 (1–2 GPU hosts); revisit at >2 GPUs.
Rationale: closes the only dead-ends in the instance table; gives the failure matrix a detection layer; R1 is the single technical backstop against a stale DB restore deleting every customer VM.
Amend: control-plane.md (R2/R3), host-agent.md (R1).

**R-17 — host_reachable split-brain (heartbeats ride HTTPS, customers ride WireGuard).**
RULING: `host_reachable = heartbeat fresh AND wg_handshake_age_s < 300`. No new UX states — a truthier input to the existing badge.
Rationale: without it the dashboard shows healthy RUNNING instances nobody can SSH into; costs one AND clause.
Amend: control-plane.md; dashboard/UX docs note the definition.

**R-18 — Agent token fast revocation (security F-CP-1/X-2).**
RULING: add admin force-revoke — `POST /v1/admin/hosts/:id/revoke-token` invalidates `agent_token_hash` immediately regardless of active instances (host drops to OFFLINE on next 401; re-enroll via new enrollment token). Gateway peer removal is added to the RETIRE runbook (R-21).
Rationale: a leaked root-level host credential must be revocable in minutes, not after the last customer deletes their VM.
Amend: control-plane.md, host-agent.md (401 → halt + manual re-enroll already specced).

**R-19 — SSH-key account cap.**
RULING: control plane enforces PM's 5 keys/account cap (422 on the 6th).
Amend: control-plane.md.

### D. Networking, isolation, and nftables ownership

**R-20 — nft table ownership + persistence (host-agent "sole owner" + rules.nft vs networking "none on disk" vs security's nodehive_base).**
RULING: TWO tables, TWO owners, settled: (1) `inet nodehive` — agent-owned (netshim), per-VM DNAT + forward-accept, chain priority filter−1, atomically rebuilt from `expected_instances` on reconcile and the 5-min audit, **NO on-disk persistence** — `/etc/nodehive/rules.nft` is DELETED from host-agent.md; reconcile is the persistence mechanism. (2) `inet nodehive_base` — installer-owned static isolation per security H4/H5/H6 (guest→host drop, guest egress filter incl. RFC1918/169.254/wg0/tcp25, `<port isolated='yes'/>`), persisted at `/etc/nodehive/base.nft`, loaded at boot. The agent's 5-min audit MUST also assert `nodehive_base` exists (F-HA-2). networking.md lists H4/H5/H6 as binding invariants of the SSH path it owns. FI's test-only `inet chaos` table is sanctioned as a third, test-only owner.
Rationale: resolves the contradiction without inventing a new mechanism; a flushed isolation table must not fail silent while DNAT keeps working.
Amend: host-agent.md, networking.md, security.md (cross-cite).

**R-21 — Gateway hardening + host-side wg0 exposure (security #2, F-NET-2, F-NET-3).**
RULING: ADOPTED, all three: (a) gateway input accept for 20000–59999 gains `iif <pub-if>`; gateway drops NEW connections arriving on wg0; (b) host adds an `iif wg0` input drop for everything except established + DNAT-translated flows (break-glass SSH on 22 stays outside the customer range); (c) host RETIRE event instructs gateway peer + DNAT removal, and the enrollment event prints the expected wg_pubkey so the founder can compare control-plane vs gateway keys (closes X-4's silent-mismatch footgun).
Rationale: whole-block DNAT must not expose host-local services to every customer; stale trust must die with the host.
Amend: networking.md, host-agent.md (installer), control-plane.md (event text).

**R-22 — Stale cross-references between networking.md and host-agent.md (and host-agent → vm-infra).**
RULING: current host-agent.md text is CANONICAL: native nftables `inet nodehive` at priority filter−1 (no iptables anywhere), DNAT targets the deterministic DHCP-reserved IP (never lease-sniffing), heartbeat carries `wg_handshake_age_s`. networking.md rewrites Conflicts #1/#2/#4/#5 and restates its three invariants against the nft-table design. host-agent.md corrects its stale citation of vm-infra's deleted kvm-hidden/vendor_id elements (define-from-XML conclusion stands: rom bar off, video none, multifunction hostdev). MANDATE: a one-pass cross-reference sweep of all five core docs before any code (Phase 0).
Rationale: the designs converged; the conflict registers didn't — stale text invites builders to implement superseded variants.
Amend: networking.md, host-agent.md.

**R-23 — Guest NIC anti-spoof (X-6).**
RULING: vm-infra adds libvirt nwfilter `clean-traffic` (no MAC/IP/ARP spoof) to the guest interface in domain.xml; agent rejects `virsh domifaddr` mismatches.
Rationale: `<port isolated='yes'/>` blocks east-west but not MAC-spoof toward the host; closes the co-tenant DNAT-hijack residual on 2-GPU hosts.
Amend: vm-infra.md, host-agent.md.

**R-24 — Golden image sshd keepalive + ENOSPC policy + qualification formula.**
RULING: all three adopted: `ClientAliveInterval 60` + `ClientAliveCountMax 10` in the golden image sshd drop-in; `error_policy='enospc'` on the root-disk driver element (pause, don't corrupt); qualification disk check becomes "free ≥ 100 GB + shape_disk_gb × rentable GPUs" (replaces flat ≥1 TB). Turing rejection and ≥8 GB VRAM floor RATIFIED as consistent with the locked passthrough constraint.
Rationale: each is a peer's load-bearing ask with trivial cost; the formula fixes 2-GPU under-provisioning.
Amend: vm-infra.md. (Also fix minor: checklist #1's VT-x citation → runbook step 9 `kvm-ok`.)

### E. Product, copy, and frontend

**R-25 — Billing promise vs billing data ("unreachable hours credited automatically").**
RULING: copy softened everywhere to "interrupted/unreachable hours are credited on your weekly statement" — the word "automatically" is BANNED (it's manual). The manual credit data source is DEFINED: a documented founder SQL query over heartbeats/events computing per-host unreachable windows intersected with instance lifetimes (control-plane ships the query in the ops runbook; no endpoint, no automation).
Rationale: the honesty posture forbids promising automation that doesn't exist; the promise itself is keepable once the query exists.
Amend: landing-page.md (FAQ 7 + pricing card), product-manager.md, control-plane.md (runbook query), docs-lead.md.

**R-26 — Copy-constants sweep (single ruling for all verbatim-drift items).**
RULING: enrollment token TTL = **72 h**, prefix = **`nh_enroll_`** (Security owns token lifecycle; Security issues the correction); uplink floor = **50 Mbps** (VM Infra owns qualification); single public contact = **hello@nodehive.io** (PM amends in-app support@ copy); footer **status link CUT** for V1; **"Hosts" nav entry KEPT** (UX adds it; landing fixes attribution); hero terminal hostname uses the real `nh-<short8>` form; landing /docs ownership row → **Docs Lead**; **Docs Lead is designated the copy registry of record** — their source-comment + CI-grep machinery extends to ALL public surfaces (site, dashboard strings, docs), with an allowlist/marker so locked negations ("NOT backed up") don't false-positive.
Rationale: six trivial drifts individually, a wrongly-built dashboard collectively; one owner with mechanical enforcement ends the class of bug.
Amend: ux-designer.md, product-manager.md, landing-page.md, docs-lead.md.

**R-27 — Dashboard substitutions and scoping (Dashboard C4/C5/S6, test fixes).**
RULING: ALL RATIFIED: uptime → created-at age; API-token prefix display dropped; host dashboard = founder-facing admin surface only (`/admin/hosts`, is_admin-gated) with self-serve as a documented seam; G5/G6 accepted gaps (no earnings endpoint, no admin bulk instance ops — psql/runbook). Dashboard fixes its own two test bugs: acceptance test 3 budget corrected to ≤120 s worst case; test 7 success toast → inline banner (toast system stays deferred).
Rationale: every substitution is honest, flagged, and cheaper than the alternative.
Amend: dashboard.md.

**R-28 — Host-key fingerprints (Dashboard G2) elevated to launch-blocking.**
RULING: control plane MUST store `host_key_fingerprints` from the CREATE result detail and surface them on `GET /v1/instances/:id` BEFORE first paying customer. Security checklist #17, dashboard S3, UX connect block, quickstart step 5, and doc D2 all depend on it; the gateway-MITM mitigation is fingerprint comparison, so this is the honesty posture's load-bearing feature. If it slips, ALL dependent copy ships in pre-written degraded form (Docs Lead holds the degraded variant).
Rationale: flagged in four documents, owned in none — now owned: Control Plane delivers, Dashboard renders, Docs verifies.
Amend: control-plane.md (G2), docs-lead.md (BLOCKED:G2 marker + degraded copy).

**R-29 — Dashboard serving origin.**
RULING: devops decision RATIFIED — the monolith serves dashboard static files on the single origin `api.nodehive.io` (no CORS, SameSite=Lax works, one cert). Marketing/docs stay static on nodehive.io / docs.nodehive.io.
Amend: control-plane.md (serve static), ux-designer.md (note).

**R-30 — PM doc one-liners.**
RULING: host records are created via `POST /v1/admin/hosts` (not "admin CLI/SQL"); `events` is an internal audit/billing-seam table with no V1 API exposure (ratified); host-retirement port-block stranding accepted at V1 scale (conscious decision recorded).
Amend: product-manager.md, control-plane.md (no change, ratification only).

### F. Test estate, ops, and launch gates

**R-31 — Go-live gate triplication + fixture duplication.**
RULING: (a) ONE host go-live gate: the **Host Go-Live Gate** document, owned by **QA Lead**, composed of IT's Gate-2 journeys (J09+J01+J05+J08+J10 green on that host) + the 24 h GPU burn-in (FOLDED IN as a mandatory row, not a separate founder step) + FI's burn-in chaos subset (power-loss idle, agent crash, WG drop, disk full). Passing this gate is the precondition for the founder's DRAINING→ONLINE PATCH (R-12). (b) ONE protocol fixture: **mockhived**, owned by **Integration Testing Lead**, with QA's fake-agent failure-mode vocabulary merged as the control-file vocabulary; QA's TE-0 consumes mockhived — the separate "fake agent" spec is retired.
Rationale: one founder cannot maintain two stubs or run three overlapping gates; one gate also gives R-12 its mechanism.
Amend: qa-lead.md, integration-testing.md, failure-injection.md.

**R-32 — Mandatory test additions (TRB REQUIRED findings).**
RULING: QA adds: (1) **neighbor-survives-churn** — two RUNNING instances on one host, CREATE/DELETE/REBOOT churn on one, survivor's SSH stays live through atomic nft rebuilds (the single missing test that would let a broken V1 ship); (2) TE-1 **R1 mass-orphan test** — agent vs seeded stale DB → mass-orphan-blocked, zero deletions; (3) an F1–F9 failure-matrix regression row with stated cadence ownership; (4) a TE-0 **alert-path test** — fake-agent-injected watermark/drift event → alerter emits email. IT adds: wedged-guest reboot variant (sysrq-c, virsh reset, error-no-cleanup), F3 split-brain journey appended to J10's family, F7 control-plane-outage as a Gate-launch row. FI adds: REBOOT_VM rows (power loss/agent crash mid-reboot; terminal reboot failure leaves RUNNING + founder event) and the DRAINING-host-dies case; CP-1b keyed to agent pipeline/journal edits.
Rationale: each closes a reviewer-identified hole in coverage of an already-ruled behavior.
Amend: qa-lead.md, integration-testing.md, failure-injection.md.

**R-33 — Acceptance timing budgets.**
RULING: QA's budgets RATIFIED: RUNNING p50 ≤ 5 min / hard fail 8 min, SCHEDULED ≤ 20 s, SSH ≤ 10 s, hard-reboot SSH-back ≤ 4 min, DESTROYED ≤ 2 min, no-capacity FAILED at 10 min, signup-to-SSH ≤ 10 min. Customer copy stays "usually under 5 minutes" — compatible with p50 ≤ 5. gpu.dev0 (2 vCPU/3 GB/20 GB) SANCTIONED as TE-1-only; TE-1 runs the control plane off-box to spare the 6 GB laptop.
Amend: qa-lead.md (off-box note), vm-infra.md (sanction gpu.dev0).

**R-34 — F1a recovery mechanism.**
RULING: CREATE marks `virsh autostart` on the domain (one command) AND reconcile remains authoritative (starts expected-RUNNING domains that are shut off). CP-1a verifies both.
Rationale: belt (autostart) and suspenders (reconcile) cost one shell-out; ≤5 min power-loss recovery shouldn't wait on a reconcile cycle.
Amend: host-agent.md, failure-injection.md.

**R-35 — Storage↔host-agent restore-path promises.**
RULING: host-agent.md formally adopts: journal entries retain FULL CREATE_VM payloads; 90-day journal retention; published stable journal file format; imagesync `.partial`+fsync+atomic-rename+Range-resume + 24 h partial GC. Without these the DB-restore (journal replay) runbook is fiction.
Amend: host-agent.md.

**R-36 — DevOps monitoring fixes (TRB REQUIRED).**
RULING: (a) PAY for UptimeRobot 1-minute checks (~$8/mo; new total ~$28.50/mo, under the $35 ceiling) — detection budgets stay honest; (b) the in-monolith alerter pings healthchecks.io every cycle (dead-man for the dead-man); SES production-access (sandbox exit) + domain verification added to founder setup; (c) CI deploy key blast radius bounded: protected GitHub environment with required reviewer for prod workflow_dispatch + forced-command-restricted SSH key; (d) compensating control stated: Tier-A CI (mockhived reaches RUNNING) per merge + alert when the staging nightly hasn't run for 3 days; (e) "No containers" CONFIRMED as product-architecture-only (CI service containers and off-box restore drills are tooling, allowed).
Amend: devops.md, security.md (threat row, see R-37).

**R-37 — Supply-chain threat rows (security REQUIRED).**
RULING: security.md adds threat rows for (a) compromised GitHub/CI producing a malicious nodehived (root on every host) and (b) malicious monolith via the prod deploy key. Mitigations specced: GitHub 2FA + branch protection, protected deploy environment, CI-published artifact sha256 verified at agent install, installed-agent sha recorded per host (control-plane `agent_version` + sha field). Also: dashboard web-surface row (CSP header, template auto-escaping — customer-controlled instance `name` is rendered).
Amend: security.md, devops.md, host-agent.md (installer verifies sha), control-plane.md (record sha).

**R-38 — Secrets custody.**
RULING: devops resolution RATIFIED — WG gateway PrivateKey is a placeholder in git; raw key exists only on-box + founder offline keystore (age private key NEVER on any VPS); secrets-home table (0600 box files / offline keystore / GitHub Actions secrets) ratified 1:1 against security's inventory.
Amend: networking.md (repo-mirror text), security.md (ratification note).

**R-39 — Docs scope and mechanics.**
RULING: public API reference covers the customer /v1 surface only (agent + admin endpoints documented internally) — RATIFIED; same-PR docs-sync rule is BINDING on control-plane changes; QA adopts the API-reference spot-check regression row; host runbook lives behind the acceptance-email link (unindexed); forbidden-words CI grep ships WITH the allowlist/marker mechanism from day one.
Amend: docs-lead.md (advisories folded in), qa-lead.md (regression row).

### G. Ratifications requiring no change (recorded so nobody "fixes" them)

- host-agent plain-`rm` scrub + vm-infra no-disk-encryption deferral: consistent with disclosed posture (security #5).
- Disqualify-on-shared-IOMMU-group hard line, define-from-XML rendering path, deterministic MAC→IP reservations as DHCP-compliant: ratified.
- Enrollment-token pre-registration race: accepted residual — short TTL + burn-on-use, documented property (F-CP-5).
- Gateway-first-connect MITM residual: accepted and disclosed; fingerprint verification (R-28) is the mitigation.
- Storage R2 usage compliant with "no distributed storage" lock (ops assets only).
- FAILED-state port release paired with agent PORT_CONFLICT guard: confirmed safe (FI ask).

### H. PRD v2 ratification (founder, 2026-07-06)

**R-40 — PRD_V2 Δ register RATIFIED (Δ1–Δ10).**
RULING: all ten deltas (dashboard billing/checkpoint panels, encryption default-ON at GA, dynamic
instance catalog, OpenAPI at GA, host availability windows, earnings endpoint+UI, agent
auto-update, billing automation with credits-by-code, public status page, multi-admin roles)
become binding requirements for the market-ready (GA) product. The V1 curated-Linux launch keeps
the original UNIFIED §7 OUT list unchanged. PRD_V2 status flips PROPOSED → RATIFIED.
Amend: PRD_V2.md (status), master-plan-market-ready.md (no change — already assumed).

**R-41 — Security/resilience policy answers Q1–Q4 CONFIRMED.**
RULING: Q1 tiered key escrow (escrow default for resume-enabled instances, zero-knowledge
otherwise); Q2 checkpoint cadence default 30 min, renter-tunable 10–120 min, snapshot storage
billed; Q3 failed attestation → quarantine + payout hold, de-list on confirmation; Q4 Trusted
tier at launch = attested consumer hosts only (no special-hardware gate).
Amend: marketplace-security-resilience.md §8 (answers recorded), PRD_V2.md REN-3/REN-4/HOST-5/REN-7.

**R-42 — Payments geography: INDIA entity (Q5).**
RULING: the business entity is India-based. Consequence (researched 2026-07-06): Stripe is
invite-only in India, requires a registered business, settles INR with always-automatic payouts,
and India is not a normal Connect platform country — the PRD_V2 HOST-5 Stripe-Connect-Express
assumption is WITHDRAWN. Payout rails for hosts and billing rails for international renters are an
OPEN Phase-4 selection: candidates are RazorpayX payouts (domestic hosts), Wise Business (
international hosts), and a merchant-of-record (e.g. Paddle) for renter billing; host KYC no
longer rides Stripe Connect onboarding and needs its own mechanism. Shadow-billing metering
(master plan 4.1) is rails-agnostic and proceeds unchanged. Registering the Indian business
entity joins the founder blocker list.
Amend: PRD_V2.md HOST-5/BIZ-1/Q5, master-plan risk table.

**R-43 — Track sequencing: PARALLEL with Phase-1 priority (Q6).**
RULING: Phases 1A (dashboard/site), 2 (Track S), and 3.2 (M4A-1 agent core) run concurrently;
founder time (accounts, hardware, curation, legal) is allocated to Phase 1 first. Phase 1 launch
is not gated on Phases 2–3.
Amend: master-plan-market-ready.md (Q6 resolved as assumed).

**R-44 — Branch protection deferred to founder-ops (recorded gap).**
RULING: GitHub branch protection/rulesets on the private repo require a paid plan (verified
2026-07-06; classic protection and rulesets both 403 on free/private). Options: GitHub Pro
(~$4/mo, fits the $35 ceiling) or org migration. Until then the §2.11 "branch protection" control
is OPEN; CI on push-to-main is the compensating control. Joins founder blocker list item 4.

---

## 2. DEPENDENCY MAP (producer → consumer: artifact)

**Spec layer (Phase 0 — everything below blocks on these):**
- Control Plane → Host Agent, Dashboard, QA, IT, Docs: amended control-plane.md (R-02, R-08..R-19, R-28) — the API of record.
- Host Agent → IT: frozen wire-protocol field tables = mockhived conformance contract.
- Host Agent → Storage, QA, IT, FI: journal file format + full-CREATE-payload retention (R-35).
- VM Infra → Landing, Docs, Dashboard, PM: ratified gpu.c1 shape numbers (R-05) for every printed spec.
- VM Infra → Host Agent: domain.xml (+nwfilter, +enospc) and user-data templates; agent renders, never authors.
- Security → UX, Docs, Landing: corrected token TTL/prefix copy (R-26); must-say items.

**Build layer:**
- Control Plane → DevOps: `GET /healthz`, alerter loop, dashboard static serving, numbered SQL migrations.
- Networking → DevOps: gateway runbook verbatim → provision-gateway.sh; repo-first config rule.
- Storage → DevOps: backup procedure → nodehive-backup.timer; R2 bucket + lifecycle.
- VM Infra + Storage → all test tiers: golden image build (vm-infra) + registry/rollout (storage); GPU release gate blocked on IOMMU verification or first host.
- Host Agent → DevOps: nodehived CI artifact versioned by git describe + published sha256 (R-37).
- Control Plane → Dashboard: G1–G4 fields live (reboot endpoint, fingerprints, list field sets, admin heartbeat-health fields).
- Landing ↔ Docs: shared static deploy pipeline; cross-links.

**Test/launch layer:**
- IT (mockhived) → QA TE-0 → DevOps CI merge gate: the per-merge RUNNING proof.
- QA (Host Go-Live Gate, R-31) → Founder ONLINE PATCH (R-12): no host live without a gate pass.
- Networking → QA/IT: test-gateway VPS from the runbook (prod gateway never a test target).
- FI → Control Plane/Host Agent: R1/R2/R3/R4 implemented = chaos pass criteria testable.
- Security launch checklist → QA regression (witnessed run) → launch.
- DevOps monitoring (R-36) → FI detection column: alerts must exist before the matrix's detection cells are real.

**External (founder) layer:**
- Founder pricing sign-off → Landing publish, /hosts earnings, host agreement, dashboard earnings copy, docs D1/D7.
- Founder accounts (Hetzner/Cloudflare/R2/SES/UptimeRobot/healthchecks) → DevOps everything.
- First curated host → TE-2, Tier B (7/12 journeys), burn-in, full chaos suite, Gate-launch.
- FX705DD IOMMU live-Linux verification → golden-image GPU release gate, TE-1 realism.

---

## 3. EXECUTION ORDER (1 founder + AI agents)

**Phase 0 — Spec reconciliation sweep (days 1–3, blocks ALL build).**
Apply every amendment in §1 to the named documents; Coordinator adds the D5/D7 ruling lines to PROJECT_STATE.md; one-pass cross-reference sweep of the five core docs (R-22). Output: control-plane.md and host-agent.md agree verbatim on every wire field. Nothing is coded before this lands.

**Phase 1 — Software with zero hardware (weeks 1–3, three parallel AI-agent tracks).**
- Track A (critical path): control-plane monolith — schema + migrations, auth (R-01), scheduler (R-11/R-13/R-15), agent API with merged heartbeat (R-08), reboot (R-02), sweepers/alert consumers (R-16), healthz, fingerprints (R-28), dashboard static serving. Plus mockhived (IT-owned) and TE-0 CI green per merge.
- Track B: landing page + docs scaffold (MkDocs) — build everything, PUBLISH nothing gated (pricing, shape table now unblocked by R-05; pricing numbers still founder-gated).
- Track C: dashboard screens against the amended spec (reboot + fingerprints behind flags until Track A lands them).

**Phase 2 — Host side + ops (weeks 2–5, overlaps Phase 1).**
- nodehived agent + installer (R-20 two-table nft, R-16 R1 cap, R-34 autostart, R-35 journal promises, R-37 sha verify).
- Buy + provision gateway VPS and staging VPS (devops scripts from networking runbook); DNS; Caddy/TLS; backup timer; monitoring with R-36 fixes.
- Golden image: non-GPU build steps now; GPU release gate waits on IOMMU verification or first host.

**Phase 3 — TE-1 end-to-end on the dev laptop (weeks 4–6).**
gpu.dev0 scaled shape, control plane off-box; full pipeline CREATE→SSH→reboot→DELETE; neighbor-survives-churn, R1 stale-DB, alert-path tests (R-32); security hardening verification (nft tables, isolation probes); FI's laptop-runnable chaos rows (CP-2/3/6/7/8).

**Phase 4 — First curated host (calendar-blocked on supply).**
Founder curation call → installer → register lands DRAINING (R-12) → gateway peer + smoke test → **Host Go-Live Gate** (R-31: Gate-2 journeys + 24 h burn-in + chaos subset) → founder PATCHes ONLINE. Tier B journeys + remaining chaos rows run here. Smart-plug power-loss rows included.

**Phase 5 — Launch gate.**
Full chaos suite once; security launch checklist run end-to-end, QA witnessing; founder pricing sign-off lands → publish landing/pricing/hosts/docs; quickstart walked against a real instance; first paying customer.

**Deferred (unchanged, recorded):** RTX 3090 class, host self-serve dashboard, status page, billing automation, OpenAPI generation, load testing, browser automation, chaos platform, snapshots, TEE/attestation, port-block reuse after retirement.

---

## 4. COMMUNICATION MAP (who syncs, on what, cadence)

| Roles | Topic | Cadence |
|---|---|---|
| Control Plane ↔ Host Agent | Wire protocol (commands/heartbeat/enrollment field tables) | Daily during Phase 0–1; then on-change, same-PR doc sync |
| Control Plane ↔ Dashboard ↔ Docs Lead | API fields/error codes; G1–G4 landing; same-PR docs-sync rule | Per PR (mechanical) + weekly drift check |
| Host Agent ↔ Networking ↔ Security | Two-table nft contract (R-20), isolation invariants, audit scope | One Phase-0 reconciliation session; re-review on any rule change |
| QA ↔ Integration Testing ↔ Failure Injection | mockhived ownership/vocabulary, Host Go-Live Gate contents, coverage map | Weekly test-estate sync |
| VM Infra ↔ Storage | Golden image build → registry → rollout/rollback pipeline | Per image release (release runbook) |
| DevOps ↔ Storage (+QA witness) | Backup timer, restore drills, journal-replay game-day | Monthly drill; quarterly game-day with FI |
| DevOps ↔ Security | Secrets table, deploy-key controls, supply-chain mitigations (R-37) | Phase-0 ratification; quarterly config-drift audit |
| PM ↔ Landing ↔ UX ↔ Docs Lead | Copy registry of record (R-26); locked-copy verbatim sync | One sweep after Phase 0; then CI-grep enforced, on-change |
| Security ↔ all public-copy producers | Must-say items 1–8 review; launch checklist | Gate before any publish; full witnessed run pre-launch |
| PM ↔ Founder | Pricing/ToS sign-off, host recruiting pipeline, account creation, hardware buys | Weekly until sign-off; then per host onboarded |
| Networking ↔ DevOps | Gateway runbook execution, dead-man timer, repo-first config | Once at provision; on-change after |

---

## 5. REMAINING BLOCKERS (unresolvable at design time)

1. **Founder pricing sign-off** — $0.60/hr customer, 65% host split ($0.39/billed-GPU-hour derived). Gates: landing/pricing publish, /hosts earnings, host agreement, dashboard earnings copy, security checklist #18, AC-12/J03 copy assertions.
2. **First curated GPU host does not exist** — Tier B (7/12 journeys), TE-2, burn-in, full chaos suite, and Gate-launch all serialize on it. The FX705DD cannot substitute. THE launch-schedule critical path; founder recruiting starts now, in parallel with Phase 1.
3. **FX705DD live-Linux IOMMU/ACS verification** — gates golden-image GPU release and TE-1 realism (~65–75% feasibility; PCIe topology clean from Windows, ACS unknown).
4. **Founder account/infra purchases** — Hetzner (CP + gateway + staging VPS), Cloudflare (DNS + R2), AWS SES production access (sandbox exit + domain verification), UptimeRobot paid 1-min tier (R-36), healthchecks.io, GitHub org with 2FA/branch protection, smart plugs for burn-in hosts. Budget ~$28.50/mo, ceiling $35/mo.
5. **ToS/AUP final legal text** (incl. host-egress clause, residential-IP/logging disclosure) — founder/legal; gates landing /terms and host agreement.
6. **Founder offline keystore** — age keypair generation + WG key custody + token escrow; gates backup-restore drill and secrets table activation.
7. **Founder-as-pager acceptance** — phone-pages for API-down/gateway-dead, intermittent staging capacity; PM has ratified, founder must accept operationally.
8. **Calendar commitments** — monthly restore drill, quarterly journal-replay game-day, monthly config-drift audit, pre-launch full chaos suite.
