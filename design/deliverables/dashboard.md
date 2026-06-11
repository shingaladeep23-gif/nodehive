# Dashboard Team — Customer & Host Dashboards, Field-Verified Against the Control-Plane API
Role: Dashboard Team. Date: 2026-06-10. Conforms to PROJECT_STATE.md (read in full). Aligned with: control-plane.md (API of record), ux-designer.md (wireframes/copy adopted verbatim), product-manager.md (D5 ruling, cut-list), host-agent.md, networking.md, security.md, storage.md.

## Charter
Specify every customer and host dashboard screen for V1, field by field, with each displayed value traced to an exact control-plane endpoint + response field. Adopt UX wireframes and PM copy verbatim; this document adds the data contract, actions, empty/error states, and the consolidated API-gaps list for the Program Manager. Implementation posture (adopted from UX): server-rendered HTML, one CSS framework, 5 s polling on transitional states, no SPA. Anything a screen needs that the API does not return is marked **API-GAP** — never silently invented. Not ours: API design (control plane), visual identity, copywriting beyond what PM/UX/security locked.

---

## Customer dashboard spec

Conventions: all endpoints from control-plane.md. Error envelope everywhere: `{"error":{"code","message"}}` — the dashboard renders `error.message` and switches copy on `error.code`. Auth: `nh_session` cookie. Polling rule: state ∈ {REQUESTED, SCHEDULED, PROVISIONING, DELETING} → poll 5 s; RUNNING → poll 60 s (picks up `host_reachable` flips); terminal → no poll.

### S1 — Sign up / Sign in (`/signup`, `/signin`)
**Purpose:** account creation and session start; one centered card each (UX layout adopted).

| Displayed/submitted | Endpoint + field | Notes |
|---|---|---|
| email, password | `POST /v1/auth/signup` → `201 {account_id}` + cookie | min length 10 enforced client-side too (mirror `422 weak_password`) |
| email, password | `POST /v1/auth/login` → `200` + `nh_session` cookie | |
| Sign out (rail) | `POST /v1/auth/logout` → `204` | |

**Actions:** submit; "Forgot password? Email hello@nodehive.io — we reset it manually in V1" (copy per UX/control plane).
**Errors:** `401 bad_credentials` → "Wrong email or password." · `409 email_taken` → "That email already has an account." · `429` → "Too many attempts — wait a minute." **Empty:** n/a.

### S2 — Instances list (`/instances`)
**Purpose:** home screen; table of all non-DESTROYED instances (UX wireframe 1).

| Column | Endpoint + field | Notes |
|---|---|---|
| NAME (links to detail) | `GET /v1/instances` → `name`, `id` | |
| CLASS (e.g. "RTX 4090 24GB") | `instance_type` joined to `GET /v1/instance-types` → `gpu_model` | instance-types fetched once per page load |
| STATE badge | `state` (+ `host_reachable` for the UNREACHABLE variant) | mapping table adopted verbatim from ux-designer.md |
| SSH PORT | `ssh_port` | `--` until RUNNING |
| AGE | derived from `created_at` | client-side only |
| ACTIONS [Delete] | `DELETE /v1/instances/:id` | typed-name confirm modal (PM copy) |

**API-GAP (G3):** control-plane.md says the list returns "[instance summary]" without naming fields. The dashboard requires exactly: `{id, name, state, instance_type, ssh_port, host_reachable, created_at}`. Needs one line of confirmation in control-plane.md.
**Actions:** + New instance → S4; row click → S3; Delete.
**Empty:** "No instances yet. First, add an SSH key → then [ + New instance ]. You'll be SSH'd in within minutes." (UX). **Error:** banner "Can't reach NodeHive. Retrying… Your instances are unaffected." + auto-retry. **Footer copy (locked billing posture):** "Usage is invoiced weekly by email. No card on file."

### S3 — Instance detail (`/instances/:id`)
**Purpose:** the money screen — connect info, state, reboot/delete (UX wireframe 2, PM wireframe).

| Displayed | Endpoint + field | Notes |
|---|---|---|
| Title / breadcrumb | `GET /v1/instances/:id` → `name` | |
| State badge / stepper | `state`; FAILED also renders `error_message` | stepper: REQUESTED+SCHEDULED→"Queued", PROVISIONING→"Provisioning", RUNNING→done |
| SSH command + [Copy] | `ssh_command` | rendered server-side by API; null until RUNNING — show stepper instead |
| Port (in command) | `ssh_port` | |
| Host-key fingerprint + [Copy] | **API-GAP (G2)** — agent reports `host_key_fingerprints[]` in CREATE result `detail`; not stored/surfaced by `GET /v1/instances/:id` | security checklist #17 and networking's MITM mitigation depend on this; section hidden behind a build flag until field lands |
| Class, vCPU/RAM/disk, $/hr | `instance_type` joined to `GET /v1/instance-types` → `gpu_model, vcpus, ram_mb, disk_gb, price_usd_hour` | rendered verbatim from API — screen is immune to the shape-numbers conflict (C2) |
| Image | `image_version` | monospace, e.g. `nodehive-ubuntu2404-nv550-v3` |
| Created + age | `created_at` | **Decision:** PM wireframe's "Uptime: 3h 12m" is replaced by "Created … (2d 4h ago)" — the API has no uptime field and reboots would falsify it; honest substitute, noted in Conflicts (C4) |
| Reachability banner | `host_reachable` | `false` while RUNNING → yellow banner, UX copy verbatim ("…you are not billed for unreachable hours…") |
| Disk warning line | static copy | "200 GB — EPHEMERAL, no backups" (durability posture; size from instance-types) |

**Actions:** [Copy] (client); **[Force reboot]** → `POST /v1/instances/:id/reboot` — **API-GAP (G1)**, PM ruled SHIP, control-plane.md not yet amended; confirm dialog "Unsaved work in memory will be lost." Button precedes the hint "VM unresponsive? Try `sudo reboot` inside the VM first." (PM copy). **[Delete instance]** → `DELETE /v1/instances/:id` (202), typed-name modal (PM copy verbatim).
**Empty/error:** 404 → "Instance not found or destroyed. [Back to instances]". FAILED → red banner: "Provisioning failed: `<error_message>`. You were not billed for this attempt — capacity was returned. [Delete] [Try again]". Reboot error → "Couldn't reboot: `<message>`. The VM was not affected." `409 already_destroyed` on delete → treat as success, return to list.

### S4 — Create instance (`/instances/new`)
**Purpose:** single-form create (UX flow step 1; PM journey step 5).

| Displayed | Endpoint + field | Notes |
|---|---|---|
| Class card(s): GPU, shape, price | `GET /v1/instance-types` → `id, gpu_model, vcpus, ram_mb, disk_gb, price_usd_hour` | render one card per row returned — works for PM's one-class launch and UX's two-class mock without code change |
| "N available now" / SOLD OUT | `available_count` | 0 → card disabled + "SOLD OUT — email hello@nodehive.io" mailto |
| SSH key radio list | `GET /v1/ssh-keys` → `id, name, fingerprint` | empty list → key section shows "[ Add a key first ]" link, Create disabled |
| Name field | client → `POST /v1/instances` `name` | optional, `a-z 0-9 -`, ≤63, validated client-side mirroring `422` |
| Disclosure checkbox | none (client-side gate) | PM copy verbatim; Create disabled until checked (security checklist #18) |
| Submit | `POST /v1/instances` `{ssh_key_id, name, instance_type}` → `201 {id,…}` → redirect to S3 | `instance_type` sent always (harmless when one class; required when >1 per control-plane spec) |

**Errors:** `403 quota_exceeded` → "Your account can run 1 instance. Email hello@nodehive.io to raise it." (**Decision:** quota value is never displayed anywhere — there is deliberately no `GET /v1/account`; the 403 copy is the only surface. No gap filed.) · `409 no_capacity` → "Capacity was taken just now — try again." · `404 ssh_key_not_found` → re-fetch keys · `422` inline.
**Empty:** all classes `available_count=0` → UX copy ("Every GPU is rented right now…").

### S5 — SSH keys (`/keys`)
**Purpose:** key CRUD before create (UX wireframe 3).

| Displayed | Endpoint + field | Notes |
|---|---|---|
| NAME, FINGERPRINT, ADDED | `GET /v1/ssh-keys` → `id, name, fingerprint, created_at` | `created_at` presumed per "all tables" schema rule — confirm in list payload (folded into G3) |
| Add modal | `POST /v1/ssh-keys` `{name, public_key}` → `201 {id, name, fingerprint}` | client-side reject of `PRIVATE KEY` substrings (UX) |
| Delete | `DELETE /v1/ssh-keys/:id` → `204` | always allowed; honesty copy: "Deleting a key here does NOT remove it from running instances." |

**Errors:** `422 invalid_public_key`, `409 duplicate_key` ("You already added this key."), max-5 enforcement copy. **Empty:** "No keys yet. [ + Add key ]. Generate one: `ssh-keygen -t ed25519`".

### S6 — API token (`/api-token`)
**Purpose:** one screen for the curl credential (UX wireframe 4).

| Displayed | Endpoint + field | Notes |
|---|---|---|
| Token row: name, created, last used | `GET /v1/api-keys` → `id, name, created_at, last_used_at` | **Decision:** UX's `nh_live_4Qz...` prefix display is dropped — `GET /v1/api-keys` returns no prefix and one key per account needs no identifier; no gap filed |
| Create/Regenerate | `POST /v1/api-keys` → `201 {id, name, token}` shown once; regenerate = create new then `DELETE /v1/api-keys/:old` | order matters: never leave the account token-less on a failed create |
| Try-it curl snippet | static + `token` placeholder | copy per UX |

**Empty:** "No token yet. [ Create token ] — shown in full exactly once." **Error:** "Couldn't create token. [Retry]".

### Customer acceptance test cases
1. Signup → empty list → add key → create → detail reaches RUNNING with copyable `ssh_command` in <5 min, stepper never shows a bare spinner.
2. Kill the create on a host (pull agent) → instance FAILED → red banner shows `error_message` + not-billed copy; Delete returns to list.
3. `host_reachable:false` while RUNNING → badge flips UNREACHABLE within 75 s (60 s heartbeat threshold + 60 s poll), banner copy exact.
4. Delete modal: submit disabled until typed name matches exactly; `DELETE` → state DELETING → row disappears at DESTROYED.
5. Create with 0 availability (race): API `409 no_capacity` renders retry copy, no orphan UI state.
6. Paste a private key → blocked client-side before any request; multi-line public key → server `422` rendered inline.
7. Force reboot on RUNNING → confirm dialog → success toast; instance state never leaves RUNNING (per host-agent REBOOT pipeline).
8. Session expiry mid-poll → 401 → redirect to `/signin`, no error banner loop.

---

## Host dashboard spec

**Scoping decision (honors PM ruling):** PM deferred the host *self-serve* dashboard — "founder is the interface." The V1 host dashboard is therefore the **founder-facing admin surface** (`/admin/hosts`, extending UX's onboarding wizard into steady-state), gated on `is_admin`. It is specced so the same read-only view can later be exposed to hosts with auth changes only. Hosts themselves get: monthly statement email + the installer's terminal output.

### H1 — Hosts list (`/admin/hosts` → `GET /v1/admin/hosts`)
| Column | Endpoint + field | Notes |
|---|---|---|
| NAME | `name` | links to H2 |
| STATUS | `status` (ENROLLING/ONLINE/OFFLINE/DRAINING/RETIRED) | ONLINE green, OFFLINE red, DRAINING yellow, ENROLLING gray |
| CLASS | `instance_type` | |
| HEARTBEAT | `last_heartbeat_at` | rendered as "4s ago"; >60 s renders red (matches OFFLINE sweeper) |
| VMs | `active_instances` | |
| GPUs | `gpus` | **needs shape confirmation** — must include per-GPU `{model, pci_address, status}` so AVAILABLE/ALLOCATED/FAULTY renders; folded into G4 |
| PORT BLOCK | `port_block_start` | e.g. "21000–21999" |
| AGENT | `agent_version` | |

**Actions:** [ + New host ] → UX onboarding wizard (adopted verbatim, including enrollment-token-shown-once and waiting-for-register states). **Empty:** wizard step 1. **Error:** generic retry banner.

### H2 — Host detail (`/admin/hosts/:id`)
**Machine status:** `status`, `last_heartbeat_at`, `agent_version`, `port_block_start` — all from `GET /v1/admin/hosts` (filtered client-side; no per-host endpoint exists and none is requested — list is ≤10 rows).
**GPU/VM state:** per-GPU rows (model, PCI address, AVAILABLE/ALLOCATED/FAULTY) from `gpus` (G4 shape confirmation); FAULTY renders red with copy "Quarantined after failed cleanup — manual intervention (see runbook)." Per-VM list on this host: **API-GAP (G6, accepted)** — admin instance list is deliberately psql-only (control-plane DEFERRED); screen shows `active_instances` count + copy "Instance list: psql runbook."
**Agent health panel:** **API-GAP (G4)** — the agent heartbeats `preflight_errors[]`, `wg_handshake_age_s`, `disk_free_gb`, `drift[]` (host-agent.md) and storage asks for `disk_total_gb`, `images_ok[]`, but `GET /v1/admin/hosts` surfaces none of them. UX's wizard step 3 ("vfio-bound OK", "WG up") already assumes they exist. Ask: persist latest heartbeat payload and add these six fields to the hosts response. Until then the panel shows heartbeat age + agent version only.
**Availability switch:** "Accepting new instances" toggle → `PATCH /v1/admin/hosts/:id {status:"DRAINING"}` / back to `"ONLINE"`. Copy: "Draining: existing VMs keep running; nothing new is placed."
**Kill switch (two stages, both specced):** Stage 1 = drain (above), SHIPS. Stage 2 "Retire host" → `PATCH {status:"RETIRED"}`; `409 has_active_instances` renders: "Retire blocked: N active instances. Per offboarding runbook: email customers (7-day window), delete instances at deadline, then retire." Bulk-deleting another account's instances has **no API (G6, accepted)** — founder runbook + customer-flow deletes. The host's physical kill switch is the power button: host goes OFFLINE in ≤60 s, customers see UNREACHABLE — printed semantics, no UI needed.
**Earnings placeholder:** **API-GAP (G5, accepted by design)** — billing automation is locked out of scope; no usage endpoint exists (events table has no API). Panel renders static copy only: "Payouts: 65% of billed GPU-hours on this machine, paid monthly (bank transfer/Wise). Statement is emailed from instance start/stop timestamps. (Placeholder split — founder sign-off pending.)" Design seam: this panel becomes live when a usage endpoint ever exists.

**Host test cases:** (1) toggle DRAINING → create from a customer account skips this host (single-host fleet → `409 no_capacity`). (2) RETIRED with active instances → 409 copy renders. (3) stop agent → status OFFLINE ≤60 s on H1 without reload (60 s poll). (4) DELETE_VM terminal failure → GPU row flips FAULTY.

---

## Shared component inventory
| Component | Used in | Contract |
|---|---|---|
| State badge | S2, S3, H1, H2 | input: `state` (+ `host_reachable`); colors per UX mapping table — single source |
| Copy button | S3, S6, wizard | copies exact API string (`ssh_command`, token, fingerprint); "Copied" flash |
| Mono block | S3, S5, S6, H2 | monospace, no wrapping, for anything paste-able |
| Typed-confirm modal | S2/S3 delete, H2 retire | confirm enabled only on exact name match; red action button |
| Provisioning stepper | S3 | derived from `state` alone; never a bare spinner |
| Poller | S2, S3, H1 | 5 s transitional / 60 s steady; backoff ×2 to 60 s on errors |
| Error banner | all | renders `error.message`; code-switched copy table per screen |
| Empty-state block | S2, S5, S6, S4 | icon-less, copy + one primary action |
| Data table | S2, S5, H1 | dense, sortable not required at V1 row counts |
| Disclosure checkbox | S4 | PM copy frozen; blocks submit (checklist #18) |
| Skeleton rows | list screens | 3 rows, no shimmer dependency |

## API gaps list (consolidated, for the Program Manager)
| # | Gap | Blocks | Status / ask |
|---|---|---|---|
| G1 | `POST /v1/instances/:id/reboot` + `REBOOT_VM` in commands CHECK (max_attempts 3) | S3 Force-reboot button | PM ruled SHIP; control-plane.md amendment pending (also flagged by PM, UX, host-agent) — build behind flag |
| G2 | Store CREATE-result `host_key_fingerprints[]`; surface on `GET /v1/instances/:id` | S3 fingerprint block; security checklist #17 | flagged by networking + UX; agent side already specced |
| G3 | `GET /v1/instances` summary fields unspecified; ssh-keys list fields unconfirmed | S2, S5 | propose: instances `{id, name, state, instance_type, ssh_port, host_reachable, created_at}`; ssh-keys include `created_at` |
| G4 | `GET /v1/admin/hosts`: surface latest heartbeat health (`preflight_errors`, `wg_handshake_age_s`, `disk_free_gb`, `disk_total_gb`, `images_ok`, `drift`) + confirm `gpus[]` = `{model, pci_address, status}` | H1 GPU column, H2 agent-health panel, UX wizard step 3 | additive; same arbitration bucket host-agent/storage opened |
| G5 | No earnings/usage endpoint | H2 earnings panel | **accepted by design** (billing locked out of scope); static copy ships; no ask |
| G6 | No admin instance list / admin force-delete | H2 per-VM list, kill-switch stage 2 | **accepted** — psql + offboarding runbook (control-plane DEFERRED ratified) |
| G7 | One availability source: `GET /v1/instance-types` is canonical; PM's `GET /v1/capacity` and UX's `GET /v1/classes` are the same need under other names | none (we build against instance-types) | doc sync only — no new endpoint |

## DEFERRED
- Host self-serve dashboard (host-visible login) — PM ruling; admin screens are specced as its seam.
- In-dashboard usage/billing display — billing automation out of scope; one footer line is the seam.
- Event/audit log on instance detail — `events` has no V1 API exposure.
- Live earnings panel — needs a usage endpoint that intentionally doesn't exist (G5).
- Web terminal / in-browser SSH — customers have terminals (UX deferral adopted).
- Search/filter/sort/pagination on tables — pointless under ~20 rows.
- Toast notification system — inline banners suffice; one async pattern (polling) only.
- Dark mode, mobile-optimized layouts — readable-on-phone is enough (UX deferral adopted).
- Quota display / account settings page — no `GET /v1/account` by design; 403 copy covers it.
- Admin fleet UI beyond hosts list/detail — psql is fine for one founder.

## Dependencies
- **Control Plane**: G1–G4 amendments/confirmations above; error envelope and `error.code` values stable (we key copy on them); confirm `instance_type` accepted on `POST /v1/instances` even when one class exists.
- **Program Manager**: ratify G5/G6 as accepted gaps; close G7 by syncing PM/UX docs to `GET /v1/instance-types`; arbitrate shape-numbers conflict (C2) — pricing copy depends, screens don't.
- **UX**: wireframes/copy consumed verbatim; flag back: uptime→created-age substitution (C4), API-token prefix dropped (S6); landing-page two-class pricing vs PM single-class launch needs your sync with PM.
- **Host Agent**: human-readable `preflight_errors[]` strings (rendered verbatim in H2/wizard); `host_key_fingerprints` in CREATE result (already specced).
- **PM/Founder**: sign-off on $0.60/hr and 65% split before the earnings placeholder copy and pricing cards go live.
- **Security**: checklist items #17 (fingerprints) and #18 (disclosure checkbox) are implemented by S3/S4 as specced — review at launch.

## Conflicts
1. **With PROJECT_STATE: none.** All screens map to the locked 7-endpoint surface plus control-plane.md's justified V1 additions; no billing UI, no stop/start, honesty copy printed.
2. **Shape numbers (cross-deliverable, already flagged by security #4):** PM wireframe shows RTX 4090 = 8 vCPU/32 GB/200 GB; vm-infra `gpu.c1` = 28/48/500. Dashboard renders `GET /v1/instance-types` verbatim so the screens are immune, but printed pricing/disclosure copy embeds whichever PM ratifies.
3. **Reboot not yet in the API spec (G1):** PM ruling vs control-plane.md DEFERRED line — consolidated here; we build the button behind a flag rather than pick a side.
4. **Minor deviation from PM wireframe:** "Uptime" replaced with created-at age — the API exposes no uptime and `virsh reset`/in-guest reboots would make any derived figure dishonest; flagged for PM rather than silently changed.
5. **Host dashboard scoping:** our charter names a "host dashboard"; PM deferred host self-serve. Resolved within PM's ruling by speccing it founder-facing (admin auth) with self-serve as the documented seam — Program Manager to confirm this reading.
