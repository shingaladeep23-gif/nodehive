# Storage — Golden Images, VM Disk Lifecycle, Backup (V1)

Role: Storage Architect. Status: V1 design. Conforms to PROJECT_STATE.md (2026-06-10). Aligned with vm-infra.md, host-agent.md, control-plane.md, product-manager.md; deltas flagged under Conflicts.

## Charter

Own: (1) the golden-image registry, origin storage, rollout/rollback procedure (vm-infra builds images; I own everything after `sha256sum`); (2) VM disk lifecycle rules — overlay accounting, deletion guarantees; (3) host disk capacity model — reservation, watermarks, orphan GC; (4) control-plane Postgres backup/restore + drill; (5) the canonical customer durability statement.
Not mine: image build steps (vm-infra), agent pipelines (host-agent), DB schema beyond the `images` table (control-plane).

---

## Image management

### Versioning scheme (adopts vm-infra, made registry-formal)

Filename IS the version: `nodehive-ubuntu2404-nv<driver>-v<N>.qcow2` (e.g. `nodehive-ubuntu2404-nv550-v3.qcow2`). `<N>` increments monotonically on ANY rebuild, even same driver. Files are immutable forever (D2): a changed byte = a new `v<N>`. A `.sha256` sidecar always accompanies the file.

Control-plane `images` table (new; control-plane role to adopt):

| Column | Type | Notes |
|---|---|---|
| filename | text PK | the version identifier; matches `instances.image_version` |
| sha256 | text NOT NULL | hex; agents verify against this, not the sidecar |
| driver_version | text NOT NULL | e.g. `550-server` |
| virtual_size_gb | int NOT NULL | 30 (base, pre-overlay-resize) |
| file_size_mb | int NOT NULL | post-sparsify download size; rollout planning |
| status | text NOT NULL CHECK IN ('TESTING','CURRENT','SUPERSEDED','REVOKED') | lifecycle below |
| built_at / notes | timestamptz / text | audit |

Partial unique index: `(status) WHERE status='CURRENT'` — **exactly one CURRENT image fleet-wide at any time** (single shape, single image line; D2/D6). The scheduler stamps `instances.image_version` from the CURRENT row at placement time (this answers control-plane's currently-unspecified source for that NOT NULL column). Status transitions are founder SQL; no API endpoint (admin UI deferred fleet-wide).

| From | To | Trigger |
|---|---|---|
| (insert) | TESTING | upload complete, registry row inserted |
| TESTING | CURRENT | canary pass; previous CURRENT → SUPERSEDED in the same tx |
| CURRENT | SUPERSEDED | superseded by a newer CURRENT |
| TESTING/CURRENT/SUPERSEDED | REVOKED | image is defective/vulnerable; must never back a new instance |

### Origin storage (decision)

**Cloudflare R2**, bucket `nodehive-images`, public read via custom domain `images.nodehive.io` (matches host-agent's config example). Rationale baked into the decision: zero egress fees (each rollout pushes ~4–5 GB to every host), ~$0.015/GB-mo storage (≤10 images ≈ pennies), plain HTTPS GET fits the agent's imagesync contract. Images are public-readable by design — they contain only Ubuntu + NVIDIA driver + our sshd/sysprep config, zero secrets (cloud-init injects all per-instance data). Hosts download over public HTTPS direct to R2, **not** through WireGuard or the control plane (locked: bulk bytes never transit the control plane).

A second, **private** bucket `nodehive-backups` holds DB backups (below). Separate R2 API tokens; the backup token lives only on the control-plane VPS.

### Distribution to hosts (adopts host-agent imagesync; download contract tightened)

Agent downloads every image listed in `/etc/nodehive/agent.yaml` to `/var/lib/nodehive/images/<filename>`. Contract:

1. Download to `<filename>.partial` (resume with HTTP Range on retry).
2. fsync, compute sha256, compare to the config value (which the founder copies from the registry — not the sidecar; sidecar is for humans).
3. Match → atomic rename to `<filename>`, then `chattr +i`. Mismatch → delete `.partial`, retry with backoff; persistent failure rides `preflight_errors` in every heartbeat (host effectively drained for placements needing that image).
4. Stale `.partial` older than 24 h at startup → delete (orphan GC, below).

Sizing reality check: 4.5 GB at a 50 Mbps host ≈ 12–15 min; acceptable at single-digit host counts, done once per rollout, off the placement critical path.

### Rollout runbook (new image to fleet)

Precondition: vm-infra build runbook steps 1–8 done, smoke-test gate passed.

1. Upload `.qcow2` + `.sha256` to R2; verify `curl -sI https://images.nodehive.io/<filename>` returns 200 and correct Content-Length.
2. `INSERT INTO images (..., status='TESTING')`.
3. **Canary**: on ONE host (the most recently burned-in), add the image entry to `agent.yaml`, `systemctl restart nodehived`; confirm heartbeat shows no `preflight_errors` and `images_ok` lists the new filename. Founder creates a test instance pinned to that host with `image_version` forced to the TESTING image (admin pin mechanism already required by PM's burn-in flow); verify `cloud-init status --wait` = done, `nvidia-smi` correct, then DELETE.
4. **Fleet**: repeat the config edit + restart on every remaining host (founder break-glass SSH over WG); wait until every ONLINE host reports the image in `images_ok`.
5. **Flip** (single tx): `UPDATE images SET status='SUPERSEDED' WHERE status='CURRENT'; UPDATE images SET status='CURRENT' WHERE filename='<new>';` New placements use the new image from the next scheduler pass. Running instances are untouched — their overlays pin the old file by backing-chain reference.

Ordering invariant: **the flip is last**. The scheduler must never emit a CREATE_VM whose image a target host lacks (agent CREATE precondition would bounce it; correct but wasteful).

### Rollback

1. Bad image discovered (boot failures, driver regression): single tx — old image back to `CURRENT`, bad image to `REVOKED`. Done; new placements immediately use the old file, which is still on every host (immutable, never deleted while referenced, still in `agent.yaml`).
2. Instances already created from the revoked image: founder decides per case — they keep running (a REVOKED image only blocks NEW placements); if the defect is in-guest fatal, email affected customers per honesty posture and delete/recreate on request.
3. At next maintenance: remove the REVOKED entry from each `agent.yaml` and GC the file per the orphan-image runbook.

Retention rule: a host carries at most **3 images** (CURRENT + up to 2 still referenced by running overlays or staged TESTING). The founder GCs beyond that.

---

## VM disk lifecycle

### Creation (adopts host-agent CREATE step 3 verbatim)

`qemu-img create -f qcow2 -b /var/lib/nodehive/images/<image> -F qcow2 disk.qcow2 <disk_gb>G` (D4). Overlay is thin: ~200 KB at creation, grows with guest writes toward `disk_gb` plus ~1–2% qcow2 metadata. Guest sees `disk_gb` from first boot (growpart/resizefs per vm-infra). Golden image is opened read-only by QEMU and is `chattr +i` — two independent guarantees it is never mutated (D2).

Per-instance disk artifacts (all under `/var/lib/nodehive/instances/<instance_id>/`): `disk.qcow2` (≤ disk_gb + 2%), `seed.iso` (~1 MB), `nvram.fd` (4 MB), `domain.xml` (~8 KB).

### Space accounting model (decision: reserve-as-if-full)

Thin overlays are an implementation detail, **never** a capacity assumption. Capacity math treats every active instance as consuming its full `disk_gb`. Consequence: a host can never be oversubscribed on disk by the scheduler, and "host disk full under normal operation" becomes structurally impossible — the watermark machinery below is a backstop for the abnormal cases (log explosions, founder files, qcow2 metadata, multiple staged images).

Per-host disk budget, recorded at enrollment in `hosts.disk_budget_gb` (new column; = free GB on the `/var/lib/nodehive` volume minus the fixed reserve):

| Item | Reserve |
|---|---|
| Golden images (≤3 × ~5 GB) | 15 GB |
| Journal, seeds, nvram, logs, .partial slack | 10 GB |
| Hard safety floor (never allocatable) | 75 GB |
| **Fixed reserve total** | **100 GB** |
| Per-instance | full `shape_disk_gb` each |

Qualification corollary: a host qualifies for `n` rentable GPUs only if free disk ≥ `100 GB + n × shape_disk_gb`. (For 1× class-c: 600 GB — vm-infra's 1 TB check passes with margin. For 2× class-c: 1.1 TB — see Conflicts.)

### Deletion guarantees (exact semantics)

DELETE pipeline (host-agent, adopted) ends in `rm -rf` of the instance directory. The guarantee we make and the one we don't:

- **Guaranteed**: after the instance reaches DESTROYED, its disk is unlinked from the host filesystem; the overlay no longer exists as a file; the space is reusable; no NodeHive system retains any copy (no snapshots exist anywhere, by construction).
- **NOT guaranteed**: physical erasure. Unlinked blocks persist on the host's NVMe until overwritten or trimmed. No secure wipe in V1 (host-agent deferral, ratified here): the host could have read the live disk anyway — wiping defends against nothing in the disclosed threat model and adds NVMe wear + hours of I/O.
- `discard='unmap'` on the virtio disk (vm-infra) lets guest TRIM return freed blocks to the host while running, so deleted-in-guest data tends to be physically discarded earlier — a tendency, not a promise.

Backing-chain safety: the agent refuses to remove any golden image while `qemu-img info --backing-chain` on any overlay references it (host-agent imagesync rule, adopted). Deletion order is therefore always overlay-before-image, enforced mechanically.

---

## Host disk management

### Capacity reporting

Heartbeat already carries `disk_free_gb` (host-agent). Additive ask (flagged in Dependencies): `disk_total_gb` (the `/var/lib/nodehive` volume size) and `images_ok[]` (filenames present + sha-verified). Three numbers, 15-second freshness, no new endpoints.

### Reservation + placement rules

1. **Scheduler filter addition** (control-plane scheduler step 1): host eligible only if `Σ shape_disk_gb of its non-terminal instances + new shape_disk_gb ≤ disk_budget_gb` AND last reported `disk_free_gb > 75`. The first clause is the reserve-as-full invariant (near-vacuous when qualification holds — that's the point: enforced by construction, asserted in code). The second is the runtime backstop.
2. **Agent CREATE precondition stays as specced** (`disk_free_gb ≥ disk_gb/4 + 20`): it is the last-line host-local gate; looser than the scheduler's, so it never bounces a legitimately scheduled CREATE.

### Watermarks (evaluated control-plane-side from heartbeat; alert = event row + founder email)

| Level | Trigger (`/var/lib/nodehive` volume) | Automatic action | Founder action |
|---|---|---|---|
| WARN | free < 150 GB or < 15% | event `host.disk_warn` | investigate within 24 h; GC orphan images, check logs |
| CRITICAL | free < 75 GB or < 8% | placements stop on host (scheduler backstop clause) | treat as incident; free space before next placement |
| EMERGENCY | free < 20 GB | as above + alert every heartbeat | running VMs at risk of I/O pause — act now |

Disk-full behavior of running VMs (additive ask to vm-infra domain XML): set `error_policy='enospc'` on the root disk driver. On host ENOSPC, QEMU **pauses** the guest instead of surfacing I/O errors that corrupt customer filesystems; founder frees space and `virsh resume`. Cheap, reversible, the difference between "your VM stalled for 20 minutes" and "your filesystem is toast."

### Orphan GC

| Orphan class | Detector | Action | Owner |
|---|---|---|---|
| Instance dir with no expected instance | agent reconciler (exists) | full DELETE body, `orphan-cleaned` drift | agent, automatic |
| `.partial` download older than 24 h | imagesync at startup | delete | agent, automatic |
| Golden image: unreferenced AND not in `agent.yaml` | monthly runbook: for each image, grep `qemu-img info --backing-chain` of every overlay; zero refs → `chattr -i` + `rm` file + sidecar | manual (host-agent deferred auto-GC; ratified — single-digit image count) | founder |
| Journal files > 90 days | retention ask on host-agent | delete | agent, automatic |
| Registry row REVOKED/SUPERSEDED with zero referencing instances and zero hosts carrying it | quarterly SQL review | delete R2 object; keep registry row forever (audit) | founder |

### Concrete test cases

- **T1 disk-full backstop**: fill `/var/lib/nodehive` with a fallocate balloon to <75 GB free → next heartbeat: CRITICAL event fires, scheduler skips host; a forced CREATE_VM errors `insufficient-disk`; remove balloon → placements resume. Pass = no manual reset needed anywhere.
- **T2 deletion guarantee**: create instance, write 50 GB in-guest, DELETE → instance dir absent, `du` on images dir unchanged, no overlay references golden image, port freed (control-plane partial unique index).
- **T3 corrupt image**: flip one byte in a host's golden image (after `chattr -i`) → preflight sha mismatch rides heartbeat; imagesync re-downloads on restart; CREATE during the window fails `image-checksum`.
- **T4 rollout/rollback**: run rollout runbook to a 2-host fleet; flip; create instance (new image); rollback; create instance (old image); both reach RUNNING; revoked-image instance keeps running.
- **T5 ENOSPC pause**: balloon host disk to near-zero while guest runs `dd` → guest pauses (`virsh domstate` = paused), no guest fs corruption after free + resume.

---

## Control-plane backup

Scope: the ONE Postgres database (D8) — accounts, ssh_keys, hosts, gpus, instances, commands, events, images. Everything else is rebuildable: gateway config mirrored in the ops repo (networking), host state reconstructible from agents, golden images durable on R2 + builder copies.

### Backup procedure (cron on the control-plane VPS, hourly at :07)

1. `pg_dump -Fc nodehive > /var/backups/nodehive/nodehive-<UTC timestamp>.dump`
2. Integrity gate: `pg_restore --list <dump>` exits 0, else alert and abort.
3. Encrypt: `age -r <founder age public key>` (private key NEVER on this VPS — password manager + one printed copy).
4. `rclone copyto` → `r2:nodehive-backups/pg/hourly/`; the 00:07 run also copies to `pg/daily/`.
5. Success ping to a healthchecks.io check; a missed ping = founder email within the hour (dead-cron detection — the classic silent failure).
6. Prune: local >48 h; R2 lifecycle rules: hourly 48 h, daily 30 d, first-of-month 12 mo.

DB is tiny (metadata only; events dominate — maybe tens of MB at V1 scale). **RPO = 1 h, RTO target = 1 h.** WAL archiving/PITR deferred: a 1-hour metadata loss window is recoverable from agent journals (below); streaming replication is a second server we don't run.

### Restore runbook — ORDER IS LOAD-BEARING

The danger: agents reconcile against `expected_instances`. Restoring a stale DB and starting the API means any instance created after the dump looks like an orphan — **the agent would destroy a paying customer's VM**. Therefore agents must not talk to a restored control plane until expectations match reality.

1. Provision Postgres 16 (same VPS or fresh); fetch newest dump from R2; decrypt with the offline age key; `pg_restore -d nodehive`. **Do NOT start the API monolith.**
2. Measure the loss window: `SELECT max(occurred_at) FROM events;` vs now.
3. For each host (break-glass SSH over WG): collect `virsh list --all --name` and `/var/lib/nodehive/journal/*.json` entries newer than the dump timestamp. The journal holds full CREATE_VM payloads (vm_name, ssh_port, gpu, shape, image_version, ssh key) — everything needed to reconstruct an instance row.
4. Replay the window into the DB: insert missing instances as RUNNING (with host/gpu/port/key/image from journal; account mapped by ssh key fingerprint — manual at this scale), mark journal-deleted ones DESTROYED, fix `gpus.status` accordingly. Mark interrupted commands FAILED.
5. Verify: for every host, journal-derived live set == restored non-terminal instance set. Only then start the API.
6. Watch the first reconcile cycle: expected drift = zero `orphan-cleaned`. Any orphan-clean referencing an unknown ID → stop the API, return to step 4.
7. Anything unreconstructible (e.g. account created in the window): email affected customers, credit hours, full honesty per locked posture.

### Drill (calendared, non-negotiable)

- **Monthly, 30 min**: pull latest dump → local scratch Postgres (Docker) → restore. Pass criteria: `pg_restore` exit 0; `max(events.occurred_at)` ≥ dump time − 65 min; row counts within ±10% of production `SELECT count(*)`; one known test account's password hash present and `argon2id`-prefixed; decryption worked from the password-manager key (proves key custody). Log duration + pass/fail in the ops journal.
- **Quarterly game-day, 2 h**: full restore runbook rehearsal against the dev host — create an instance AFTER taking a dump, restore the dump to a scratch control plane, execute steps 3–6, prove the post-dump instance survives reconcile. This drill is the only proof the journal-replay path actually works; a backup that hasn't been restored is a hope, not a backup.

---

## Customer data honesty

Canonical durability statement (docs page `/docs/durability`; the pricing-page short form already exists in product-manager.md and is consistent):

> **Your instance disk is ephemeral scratch space.** It lives as a single copy-on-write file on one consumer NVMe drive inside one prosumer machine. There is no replication, no RAID we control, no snapshots, and no backups — not optional, not hidden, none. If the host's disk dies, your data is permanently gone. If the host loses power, your disk usually survives (we configure crash-consistent caching) but we do not guarantee it. When you delete an instance, we immediately and irreversibly remove its disk; "removed" means unlinked from the host's filesystem, not forensically shredded — consistent with our standing disclosure that a skilled host could inspect a running VM, do not put data on NodeHive you cannot tolerate exposed. Treat every instance like a rented workbench: keep code in git, push checkpoints and artifacts to object storage you control, assume the machine can vanish. Interrupted hours are credited; lost work is not recoverable.

Semantics table (rendered in docs):

| Event | Your disk |
|---|---|
| You delete the instance | Destroyed immediately. No undo, no backup. |
| `sudo reboot` in-guest / Force reboot button | Survives (equivalent to a power cycle; journaled fs recovers). |
| Host power/ISP outage | Usually survives; corruption possible; no guarantee. Hours credited. |
| Host hardware failure (disk/GPU/board) | Permanently lost. Hours credited. |
| Host offboarding | 7-day notice by email, then destroyed. |
| NodeHive control-plane outage | Unaffected — your VM keeps running; SSH path doesn't touch our DB. |

Internal honesty floor (support macro): we never say "backed up", "durable", "snapshot", or "recoverable" about instance disks, in any channel, ever. The word for what we sell is **ephemeral**.

---

## DEFERRED

- **Snapshots / volume export as product** — locked out of V1 scope; `scp`/rclone out of the guest covers the need honestly.
- **Secure wipe on DELETE** — defends nothing in the disclosed threat model; NVMe wear + hours of I/O for theater.
- **Automated image rollout via command channel (SYNC_IMAGE)** — founder SSH config-edit is fine at <10 hosts; seam = `images_ok` heartbeat field already designed.
- **Image CDN / P2P distribution** — R2 direct HTTPS at single-digit hosts; matches vm-infra deferral.
- **WAL archiving / PITR / streaming replica** — 1 h RPO on a metadata-only DB + journal replay is enough; a standby is a second server to operate.
- **Automated host-disk rebalancing / overlay migration** — no live migration (locked); disk is placed once, dies with the instance.
- **qcow2 compaction (virt-sparsify on live overlays)** — reserve-as-full makes reclaimed space cosmetic; `discard=unmap` already returns guest TRIMs.
- **Per-instance disk-usage metering** — billing automation out of scope; flat shape pricing needs no byte counts.
- **Encryption at rest on hosts** — vm-infra deferral ratified: key management burden, zero threat-model change.
- **Backup of host-side journals to control plane** — journals are the restore safety net precisely because they are independent of the DB; copying them into the thing they back up inverts the dependency.

## Dependencies

- **Control Plane**: adopt the `images` table + one-CURRENT partial index; stamp `instances.image_version` from CURRENT at scheduling; add `hosts.disk_budget_gb` (admin host-create field) + the two-clause scheduler disk filter; watermark evaluation + `host.disk_warn` events from heartbeat fields; confirm founder-SQL (no endpoint) for image status flips.
- **Host Agent**: additive heartbeat fields `disk_total_gb`, `images_ok[]`; imagesync `.partial`+fsync+rename+Range-resume download contract; 24 h `.partial` GC; 90-day journal retention; confirm journal entries retain full CREATE payloads (restore runbook depends on it).
- **VM Infra**: add `error_policy='enospc'` to the root-disk driver element in domain.xml; confirm 3-image host retention; image build runbook + naming adopted verbatim — you build, I publish.
- **Networking**: DNS `images.nodehive.io` → R2 custom domain; confirm hosts may fetch images over public HTTPS outside the WG tunnel (consistent with agent control traffic).
- **PM / Founder**: ratify the durability docs copy (extends your pricing-page copy, no contradiction); ratify the amended per-GPU disk qualification formula (Conflicts #2); create R2 account; generate the age keypair and custody the private key offline; calendar the monthly/quarterly drills.
- **Ops**: orphan-image monthly runbook and drill logs live in the ops journal.

## Conflicts

1. **None with PROJECT_STATE.md.** Clarification, not a conflict: PROJECT_STATE bans "distributed/durable block storage" as a product; R2 here stores only NodeHive's own ops assets (images, DB dumps), never customer instance data — compliant.
2. **vm-infra qualification check #3 ("NVMe, ≥1 TB free") under-provisions multi-GPU hosts** given reserve-as-if-full: a 2-GPU class-c host needs 100 GB + 2×500 GB = 1.1 TB. Proposed amendment: "free disk ≥ 100 GB + (shape_disk_gb × rentable GPUs)". Single-GPU hosts are unaffected. PM to arbitrate.
3. **Ownership overlap with vm-infra** on image distribution (their build runbook steps 9–10): vm-infra itself notes "control-plane role owns where" the origin lives — resolved here by adoption: their steps are kept verbatim; this document supplies the origin (R2), registry, and rollout/rollback they left open. No contradiction; PM should record the ownership split.
4. **Additive-field pattern**: my heartbeat asks (`disk_total_gb`, `images_ok`) extend host-agent's already-flagged delta against control-plane's minimal heartbeat. Same arbitration bucket the host-agent deliverable opened; PM resolves once for all additive fields.
