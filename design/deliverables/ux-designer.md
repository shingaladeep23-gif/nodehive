# NodeHive — UX/UI Design Deliverable (V1)
Role: UX/UI Designer. Date: 2026-06-10. Source of truth: PROJECT_STATE.md (read in full). Aligned against: product-manager.md (D5 ruling, pricing, journeys), control-plane.md (API + auth), host-agent.md (enrollment), networking.md (fingerprints, SSH copy). Conflicts flagged at bottom.

## Charter
Design the customer/host-facing surfaces for V1: landing page, dashboard (instances list, instance detail, SSH key management), VM creation flow, and host onboarding wizard.
Outputs: ASCII wireframes with real copy, UI state mappings to the locked instance state machine, and empty/error/loading states per screen.
Everything must be buildable by 1 founder + AI agents: server-rendered pages, one CSS framework, no custom component library.
Out of scope for me: visual brand identity, marketing pages beyond one landing page, API design (needed endpoints declared as dependencies).

## Design direction
Tone: plainspoken and technical — we sell to people who live in a terminal. Copy reads like good README prose; the honesty posture is a feature, printed, never buried.
Density: high. Tables over cards where data is tabular. Monospace for everything copy-pasteable (SSH commands, fingerprints, tokens, ports).
Color: one accent for primary actions; red reserved for DELETE/FAILED; yellow for transitional states.
Implementation: server-rendered HTML + a sprinkle of JS — copy buttons and 5s polling on transitional states. No SPA framework.
Every screen maps 1:1 to an endpoint in control-plane.md; no screen requires data the API doesn't return (gaps flagged under Conflicts).

---

## Landing page wireframe

```
+----------------------------------------------------------------------------+
| NodeHive                                   Pricing   Docs   [ Sign in ]    |
+----------------------------------------------------------------------------+
|     Raw GPU boxes. SSH in minutes.                                         |
|     Whole NVIDIA GPUs on vetted independent Linux hosts.                   |
|     No notebooks, no lock-in. Just an Ubuntu 24.04 VM with a GPU in it.    |
|                                                                            |
|     +------------------------------------------------------+              |
|     |  $ ssh ubuntu@gw.nodehive.io -p 20014                 |              |
|     |  ubuntu@train-01:~$ nvidia-smi                        |              |
|     |  | NVIDIA GeForce RTX 4090 | 24576MiB |               |              |
|     +------------------------------------------------------+              |
|                                                                            |
|     [ Get a GPU -> ]          Read the honest fine print v                 |
+----------------------------------------------------------------------------+
|  WHAT YOU GET                                                              |
|  Whole GPU              Ubuntu 24.04, CUDA-ready    Your SSH key only      |
|  One VM per GPU. Full   NVIDIA driver pre-baked     Injected at first      |
|  VFIO passthrough, no   in the image. apt and pip   boot. Password login   |
|  timeslicing, no        work like any EC2 box.      is disabled.           |
|  neighbors.                                                                |
+----------------------------------------------------------------------------+
|  PRICING                                                                   |
|  +-----------------------------+  +-----------------------------+         |
|  | RTX 4090 · 24GB VRAM        |  | RTX 3090 · 24GB VRAM        |         |
|  | 8 vCPU / 32GB RAM / 200GB   |  | 8 vCPU / 24GB RAM / 200GB   |         |
|  | $0.60 / hr                  |  | $0.35 / hr                  |         |
|  | [ Create instance ]         |  | [ Create instance ]         |         |
|  +-----------------------------+  +-----------------------------+         |
|                                                                            |
|  WHAT "STANDARD TIER" MEANS (verbatim from PM, locked honesty posture)     |
|  Your instance runs on a curated, identity-verified third-party machine   |
|  — not a datacenter. A skilled host could inspect a running VM; do not    |
|  run data you cannot tolerate exposed. Hosts commit to 24 hours' notice   |
|  before planned maintenance. Unplanned interruptions can and will         |
|  occasionally happen — interrupted hours are credited, lost work is not   |
|  recoverable. Instance disks have no backups. Treat every instance as     |
|  ephemeral: keep code in git, push artifacts to storage you control.      |
+----------------------------------------------------------------------------+
|  Host a GPU? Supply is invited and vetted. -> hello@nodehive.io            |
|  footer: nodehive.io · status · docs · terms · hello@nodehive.io           |
+----------------------------------------------------------------------------+
```

Auth screens (per control-plane.md: email + password, argon2id, no reset flow): `/signup` and `/signin` are one centered card each — email field, password field (min 10 chars, no composition rules), one button. Under sign-in: "Forgot password? Email hello@nodehive.io — we reset it manually in V1."

---

## Dashboard wireframes

Shell: fixed left rail — Instances / SSH keys / API token / Docs / Sign out — content pane right. Same shell everywhere.

### 1. Instances list (`/instances` → `GET /v1/instances`)

```
+--------+-------------------------------------------------------------------+
| NodeHive|  Instances                                     [ + New instance ] |
|        |                                                                   |
| > Inst.|  NAME       CLASS      STATE          SSH PORT   AGE     ACTIONS  |
|   Keys |  -----------------------------------------------------------------|
|   API  |  train-01   RTX 4090   * RUNNING      20014      2d 4h   [Delete] |
|   Docs |  whisper-x  RTX 3090   ~ PROVISIONING --         38s     [Delete] |
|  ----  |  old-job    RTX 4090   ! FAILED       --         1h      [Delete] |
|  Sign  |                                                                   |
|  out   |  Billing: usage is invoiced weekly by email. No card on file.     |
+--------+-------------------------------------------------------------------+
```

State display mapping (locked state machine → UI):

| API state    | Badge        | Color  | Row behavior                              |
|--------------|--------------|--------|-------------------------------------------|
| REQUESTED    | QUEUED       | gray   | poll every 5s                              |
| SCHEDULED    | QUEUED       | gray   | collapsed with REQUESTED — internal detail |
| PROVISIONING | PROVISIONING | yellow | poll every 5s, spinner glyph               |
| RUNNING      | RUNNING      | green  | port shown; `host_reachable:false` → badge becomes "UNREACHABLE" (yellow) with tooltip "Host offline — you are not billed for unreachable hours." |
| DELETING     | DELETING     | yellow | actions disabled, poll                     |
| DESTROYED    | (hidden)     | —      | removed from default list                  |
| FAILED       | FAILED       | red    | row links to detail w/ `error_message`     |

### 2. Instance detail (`/instances/:id` → `GET /v1/instances/:id`, poll 5s while transitional)

```
+--------+-------------------------------------------------------------------+
|  rail  |  < Instances / train-01                         [ Delete instance ]|
|        |                                                                   |
|        |  * RUNNING    RTX 4090 24GB · $0.60/hr    created 2026-06-08 09:12|
|        |                                                                   |
|        |  +-- CONNECT -------------------------------------------------+  |
|        |  |  ssh ubuntu@gw.nodehive.io -p 20014              [ Copy ]  |  |
|        |  |                                                            |  |
|        |  |  Host key fingerprint (verify on first connect):           |  |
|        |  |  SHA256:hQ7mZk31xVb9...                          [ Copy ]  |  |
|        |  |  Tip: add `ServerAliveInterval 30` to your SSH config to   |  |
|        |  |  keep sessions alive across brief network blips.           |  |
|        |  +------------------------------------------------------------+  |
|        |                                                                   |
|        |  SPECS                                                            |
|        |  GPU       RTX 4090 24GB (whole GPU, VFIO passthrough)            |
|        |  vCPU/RAM  8 vCPU / 32 GB        Disk  200 GB — EPHEMERAL,        |
|        |  Image     nodehive-ubuntu2404-v3       no backups                |
|        |                                                                   |
|        |  VM unresponsive? Try `sudo reboot` inside the VM first.          |
|        |  [ Force reboot ]  (hard reset — like pulling the power)          |
+--------+-------------------------------------------------------------------+
```

The Copy button copies `ssh_command` verbatim from the API (rendered server-side, null until RUNNING). Force reboot ships per PM's D5 ruling (`POST /v1/instances/:id/reboot`); a confirm dialog warns "Unsaved work in memory will be lost." Delete modal (copy verbatim from PM): "**Delete train-01?** This permanently destroys the instance and everything on its disk. There are no backups and no undo. Type the instance name to confirm. [Cancel] [DELETE]".

`host_reachable:false` on a RUNNING instance shows a yellow banner: "The host machine is offline. Your instance is unreachable until it returns; you are not billed for unreachable hours. If it cannot return, the disk is gone — this is the deal on the pricing page."

No event log on this screen — the `events` table has no V1 API exposure (control-plane.md); the provisioning stepper below is driven by `state` alone.

### 3. SSH key management (`/keys` → `GET/POST/DELETE /v1/ssh-keys`)

```
+--------+-------------------------------------------------------------------+
|  rail  |  SSH keys (max 5)                                  [ + Add key ]  |
|        |                                                                   |
|        |  NAME            FINGERPRINT             ADDED      ACTIONS       |
|        |  ---------------------------------------------------------------- |
|        |  laptop-ed25519  SHA256:Yx3kQ9...        May 30     [ Delete ]    |
|        |  ci-deploy       SHA256:8mPa2c...        Jun 02     [ Delete ]    |
|        |                                                                   |
|        |  Keys are injected once, at instance creation. Deleting a key     |
|        |  here does NOT remove it from running instances — manage          |
|        |  ~/.ssh/authorized_keys inside the VM for that.                   |
+--------+-------------------------------------------------------------------+

Add key (modal):
+--------------------------------------------------+
|  Add SSH public key                              |
|  Name        [ laptop-ed25519              ]     |
|  Public key  [ ssh-ed25519 AAAA...  (paste) ]    |
|  ed25519 or rsa>=3072. Never paste a private     |
|  key (starts with -----BEGIN).                   |
|  No key yet? Run: ssh-keygen -t ed25519          |
|                          [ Cancel ] [ Add ]      |
+--------------------------------------------------+
```

Deletion is always allowed (instances snapshot the key text at create — control-plane.md); the honest copy above replaces any blocking logic. Client-side reject of anything containing `PRIVATE KEY`.

### 4. API token (`/api-token` → `POST/GET/DELETE /v1/api-keys`) — one compact screen

```
|  API token                                                        |
|  nh_live_4Qz...  created Jun 02 · last used 2h ago  [ Regenerate ]|
|  Shown in full exactly once, at creation. Regenerate revokes the  |
|  old token immediately.                                           |
|  Try it:  curl -H "Authorization: Bearer $TOKEN" \                |
|           https://api.nodehive.io/v1/instances          [ Copy ]  |
```

---

## VM creation flow (2 steps — under the 3-step cap, matching PM's single-form journey)

### Step 1 — Configure (`/instances/new`, one form, no wizard chrome)

```
+--------+-------------------------------------------------------------------+
|  rail  |  New instance                                                     |
|        |                                                                   |
|        |  Host class                                                       |
|        |  (•) RTX 4090 24GB · 8 vCPU · 32GB · 200GB   $0.60/hr             |
|        |        3 available now                                            |
|        |  ( ) RTX 3090 24GB · 8 vCPU · 24GB · 200GB   $0.35/hr             |
|        |        SOLD OUT — email hello@nodehive.io to join the waitlist    |
|        |        (row disabled)                                             |
|        |    One shape per class: whole GPU, fixed specs. No sliders. (D6)  |
|        |                                                                   |
|        |  SSH key   (•) laptop-ed25519  SHA256:Yx3kQ9...                   |
|        |            ( ) ci-deploy       SHA256:8mPa2c...                   |
|        |            + Add a key first if this list is empty                |
|        |  Name      [ train-01        ]  optional, a-z 0-9 -, max 63       |
|        |                                                                   |
|        |  [ ] I understand: this VM runs on a curated third-party host.    |
|        |      A skilled host could inspect a running VM — do not run       |
|        |      data you cannot tolerate exposed. Instance disks are NOT     |
|        |      backed up.            (required — button disabled until      |
|        |                             checked)                              |
|        |                                                                   |
|        |                          [ Create instance — $0.60/hr ]           |
+--------+-------------------------------------------------------------------+
```

Submit → `POST /v1/instances` → redirect to instance detail.

### Step 2 — Watch provisioning (instance detail in transitional state — no separate screen)

```
|  ~ PROVISIONING                                                            |
|  [x] Queued    [~] Provisioning    [ ] Running                             |
|  Usually under 5 minutes. The SSH command appears here when ready.         |
|  First thing to run once you're in: nvidia-smi                             |
```

One screen serves provisioning and steady state; the stepper is derived purely from `state` (REQUESTED/SCHEDULED → Queued, PROVISIONING → Provisioning).

---

## Host onboarding wizard (`/admin/hosts/new` — admin-only, founder-attended)

Decision: there is no self-serve host web flow. Per the locked supply model and host-agent.md, onboarding is a founder-run, call-attended process — so the "wizard" is the founder's admin screen, used live on the call. It needs only the two admin endpoints that already exist (`POST /v1/admin/hosts`, `GET /v1/admin/hosts`). The host's own interface is the installer script's terminal output.

```
Step 1 of 3 — Create host record            (POST /v1/admin/hosts)
+----------------------------------------------------------------+
|  New host                                                      |
|  Name        [ h-berlin-2     ]   Class  [ rtx-3090  v ]       |
|  Port block  [ 21000 ] (next free, auto-suggested)             |
|  Shape       vcpus [8]  ram_mb [24576]  disk_gb [200]          |
|                                          [ Create host ]      |
+----------------------------------------------------------------+

Step 2 of 3 — Install on the host machine   (token shown ONCE)
+----------------------------------------------------------------+
|  Enrollment token (valid 24h, shown once):                     |
|  nhe_7K2M9QXXXX                                     [ Copy ]   |
|                                                                |
|  Pre-install checklist (confirm with host on the call):        |
|  [ ] Ubuntu 24.04 Server, fresh, dedicated machine             |
|  [ ] NVIDIA GPU NOT driving the display (iGPU/2nd GPU) (D1)    |
|  [ ] IOMMU on in BIOS; installer hard-gates on clean groups    |
|  [ ] 25 Mbps+ upload, machine runs 24/7                        |
|                                                                |
|  Run installer over SSH (per host-agent runbook), then:        |
|  [ ] Gateway: append WG peer + DNAT block (networking runbook) |
|                                                                |
|  Waiting for agent to register...  (polls GET /v1/admin/hosts) |
+----------------------------------------------------------------+

Step 3 of 3 — Connected                     (auto-advances on heartbeat)
+----------------------------------------------------------------+
|  h-berlin-2        status ONLINE     agent v0.4.1, hb 4s ago   |
|  GPU  RTX 3090 24GB (0000:01:00.0)   vfio-bound  OK            |
|  WG   up                             Port block  21000-21999   |
|                                                                |
|  Next (manual, per PM host journey): run 24h burn-in test      |
|  instance pinned to this host. Host goes live only after pass. |
+----------------------------------------------------------------+
```

If the installer's preflight fails on the host, the script prints the failure in the host's terminal (e.g. `gpu-not-vfio`); preflight errors also arrive in heartbeats and render verbatim on this screen. No self-serve debugging UI — the founder is on the call.

---

## Empty / error / loading states

| Screen | Empty | Loading | Error |
|---|---|---|---|
| Landing | n/a | static page | n/a |
| Sign in / up | — | button → "Signing in…" disabled | 401: "Wrong email or password." 409 on signup: "That email already has an account." 429: "Too many attempts — wait a minute." |
| Instances list | "No instances yet. First, add an SSH key → then [ + New instance ]. You'll be SSH'd in within minutes." | 3 skeleton rows | Banner: "Can't reach NodeHive. Retrying… Your instances are unaffected." + auto-retry |
| Instance detail | 404 → "Instance not found or destroyed. [Back to instances]" | skeleton; transitional states use the stepper, never a bare spinner | FAILED: red banner "Provisioning failed: <error_message>. You were not billed for this attempt — capacity was returned. [Delete] [Try again]". Reboot error: "Couldn't reboot: <message>. The VM was not affected." |
| SSH keys | "No keys yet. [ + Add key ]. Generate one: `ssh-keygen -t ed25519`" | skeleton rows | Modal inline: "That looks like a PRIVATE key — never paste those." / 422 "Not a valid public key." / 409 "You already added this key." |
| API token | "No token yet. [ Create token ] — shown in full exactly once." | — | "Couldn't create token. [Retry]" |
| Create form | All classes 0 available: "Every GPU is rented right now. Email hello@nodehive.io for the waitlist." No SSH keys: key section shows "[ Add a key first ]" link, Create disabled | availability skeleton; Create → "Creating…" disabled | 403 quota: "Your account can run 1 instance. Email hello@nodehive.io to raise it." 422 name: "Names: a-z, 0-9, dashes, max 63." Generic: "Couldn't create: <message>. Nothing was charged. [Retry]" |
| Admin host wizard | step 1 is the empty state | step 2: "Waiting for agent to register…" + elapsed timer; after 10 min: "Common causes: outbound 443 blocked, installer not run as root, wrong token." | 409 port block: "Block taken — pick the next one." Token expired: "Enrollment token expired (24h). Recreate the host record." Heartbeat lost in step 3: "Agent stopped responding — is the machine awake? Resumes automatically." |

---

## DEFERRED (cut from V1, one line each)
- Stop/start buttons — PM ruling keeps stop/start deferred (no economics under one-VM-per-GPU); only force-reboot ships.
- Event/audit log on instance detail — `events` table has no V1 API exposure; state field + stepper suffice.
- Usage/metrics graphs (GPU util, bandwidth) — no telemetry pipeline exists by design.
- Web terminal / in-browser SSH — large build/attack surface; customers have terminals.
- In-app billing/usage display — billing automation out of scope; one line of copy is the design seam.
- Password reset flow — founder resets manually at V1 user counts (control-plane decision); one line of copy.
- Host self-serve dashboard (earnings, fleet) — founder emails hosts; only the admin onboarding screen ships.
- Admin instance list / fleet UI beyond onboarding — founder uses psql (control-plane decision).
- Waitlist automation — mailto link; button copy survives a future upgrade.
- Teams/orgs, instance rename, tags, search/filter — pointless below ~20 instances per account.
- Mobile-optimized layouts, dark mode — readable-on-phone is enough; zero revenue impact.

## Dependencies
- **Program Manager / Coordinator**: arbitrate the magic-link vs password conflict (Conflicts #1) and propagate the reboot ruling (Conflicts #3); founder sign-off on pricing shown in wireframes ($0.60/$0.35 placeholders).
- **Control Plane**: add `GET /v1/classes` (availability + price per class) and a `host_class` field on `POST /v1/instances` (Conflicts #2); add `POST /v1/instances/:id/reboot` per PM ruling; surface host-key `fingerprints` on `GET /v1/instances/:id` (already in networking.md's dependency list); confirm `ssh_command`, `ssh_port`, `error_message`, `host_reachable` fields as specced — wireframes consume them verbatim.
- **Host Agent**: REBOOT command handler per PM ruling; `ssh-keyscan` fingerprints in CREATE result (networking.md); human-readable preflight error strings — the admin wizard renders them verbatim.
- **Networking**: confirmed copy lifted verbatim (`ServerAliveInterval 30` tip, first-connect fingerprint verification); gateway peer/DNAT runbook linked from wizard step 2.
- **PM**: disclosure and interruption copy lifted verbatim from product-manager.md — flag any edits back to me.

## Blockers
None for design. Build of the create form is gated on Conflicts #2 (class selection API gap).

## Conflicts
1. **PM vs Control Plane on auth**: product-manager.md ships magic-link (no passwords); control-plane.md ships email+password (argon2id, no reset). Wireframes follow the Control Plane (it owns auth internals per PM's own charter), but this needs a PM/Coordinator ruling — the screens change trivially either way.
2. **Class selection API gap**: PM ships two host classes and a create screen with availability, but control-plane.md's `POST /v1/instances` accepts only `ssh_key_id` + `name` (no `host_class`) and there is no `GET /v1/classes`. The create form is undesignable against the current spec; both additions are within PROJECT_STATE's "extend minimally, justify" allowance and are itemized under Dependencies.
3. **Reboot ruling not propagated**: PM ruled force-reboot SHIPS (D5 delegation); control-plane.md and host-agent.md both still list reboot as DEFERRED "awaiting PM". Wireframes include the button; Coordinator should sync the other two deliverables.
4. **No conflict with PROJECT_STATE itself**: all locked constraints honored (no stop/start UI, one shape per class, honesty copy printed, 7-endpoint surface extended only with justified additions, no billing UI).
5. Note, not a conflict: PROJECT_STATE's cloud-init key injection means key changes never reach running instances; the SSH keys screen states this honestly rather than hiding deletion.
