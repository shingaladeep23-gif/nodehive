# Technical Review Board — Core Engineering
Reviewer: TRB — Core Engineering. Date: 2026-06-10.
Scope: control-plane.md, host-agent.md, vm-infra.md, networking.md, storage.md.
Lens: interlock (ports, state machines, protocol fields, failure semantics), over-engineering for a 1-founder team, gaps on the create→SSH→delete (+reboot) path.
Inputs read in full: PROJECT_STATE.md (source of truth), the five deliverables, product-manager.md (needed to verify wave-1 rulings).

## Summary verdicts

| Deliverable | Verdict |
|---|---|
| control-plane.md | **approve-with-changes** |
| host-agent.md | **approve-with-changes** |
| vm-infra.md | **approve-with-changes** |
| networking.md | **approve-with-changes** |
| storage.md | **approve-with-changes** |

No blocks. The five designs are individually strong and converge on the load-bearing decisions (port blocks, WG addressing derived from `port_block_start`, deterministic MAC→IP DHCP reservation, SSH-banner readiness, idempotency via `vm_name`=instance UUID, one-in-flight command per instance). The remaining problems are: (1) the REBOOT ruling did not reach control-plane.md; (2) the heartbeat protocol has forked four ways; (3) networking.md and host-agent.md each cite a stale revision of the other; (4) the launch shape numbers contradict each other; (5) a real schedulability gap exists for freshly registered hosts.

## Wave-1 conflict status (checked against the documents as written)

| Conflict | Status |
|---|---|
| Auth mechanism (magic-link vs email+password) | **Converged, not formally ruled.** control-plane.md specs email+password; product-manager.md cut-list adopts it and withdraws magic-link ("Resolved by convergence", PM Conflicts #3). Core engineering is consistent. One formal ruling line in PROJECT_STATE is still needed to close the UX flag. |
| D5 reboot ruling propagation | **Half-propagated.** product-manager.md "RULING (D5)" ships hard reboot; host-agent.md fully implements it (REBOOT pipeline, REBOOT_VM, max_attempts=3). **control-plane.md still defers it** (DEFERRED bullet 1; `commands.type` CHECK lists only CREATE_VM/DELETE_VM; no `POST /v1/instances/:id/reboot`). vm-infra.md's DEFERRED line ("D5 default stands") is also stale, though reboot needs nothing new from vm-infra. |
| Class-selection API gap | **Still open, now three-way.** control-plane.md ships `GET /v1/instance-types` (+`instance_type` on POST, "req if >1 class exists"); product-manager.md ships `GET /v1/capacity` (single count); UX designed against `GET /v1/classes` + `host_class`. Must collapse to one shape (recommendation below). |
| Pricing placeholders | **External blocker confirmed.** $0.60/hr + 65% split appear in product-manager.md (placeholder, founder sign-off explicitly required) and feed `instance_types.price_usd_hour`, the pricing page, and the host agreement. Not a design conflict; flagged as a launch blocker. |

---

## 1. control-plane.md — approve-with-changes

The strongest single artifact in the set: the allocation transaction, the one-in-flight-command partial unique index, and the partial unique `(host_id, ssh_port)` turn the classic double-allocation races into constraint violations. The V1 endpoint additions are each justified and the DEFERRED list is disciplined. Required changes:

1. **[REQUIRED] Propagate the D5 REBOOT ruling.** product-manager.md (RULING, cut-list "Hard reboot SHIPS") supersedes this doc's DEFERRED bullet 1. Add: `POST /v1/instances/:id/reboot` (customer, owner; legal only in RUNNING); `REBOOT_VM` to the `commands.type` CHECK; `max_attempts=3` (host-agent.md already specs this); payload `{vm_name}`. Spec the interplay with the one-in-flight constraint explicitly: a reboot request while another command is PENDING/ACKED → `409`; a DELETE during an in-flight REBOOT_VM waits for the reboot to reach a terminal status (worst case ~30 min with 10-min sweeps — state this); REBOOT_VM terminal failure leaves the instance RUNNING, emits a founder event, and surfaces an error to the customer (host-agent.md REBOOT step 2 already defines the agent side: error, no cleanup).
2. **[REQUIRED] Heartbeat contract gap — `expected_instances`.** The heartbeat response is `{}`, yet the locked system shape requires the agent to "compare libvirt reality vs control-plane expectation," and this doc's own host-state-machine note delegates correction to "the agent's reconcile-on-start." There is no channel carrying expectation to the agent. Adopt host-agent.md's heartbeat response field `expected_instances[] {instance_id, state, ssh_port, gpu_pci_address}` and the additive request fields (`wg_handshake_age_s`, `disk_free_gb`, `preflight_errors`, `drift`, plus storage.md's `disk_total_gb`, `images_ok[]`). Zero new endpoints; this is the single arbitration the host-agent and storage docs both queued.
3. **[REQUIRED] New-host activation gap (create→SSH path hole).** Host state machine: ENROLLING → ONLINE on `/agent/register`, and ONLINE hosts are immediately placement-eligible. But the gateway WG peer + DNAT block are added manually *after* register (the doc itself emits an event "reminding" the founder), and PM's burn-in (host journey step 5) happens after that. A customer instance can therefore be placed on a freshly registered host, pass the host-local SSH-banner probe (the probe targets `vm_ip:22` from the host, not the public path), and go RUNNING with **no working customer SSH path**. Fix is one line: register lands the host in DRAINING (or a new PENDING_VERIFY), and the founder PATCHes it ONLINE only after the gateway peer is live and burn-in passes. This also gives PM the "host goes live only after burn-in pass" gate that currently exists nowhere in the schema.
4. **[REQUIRED] Admin pin mechanism is missing.** PM host journey step 5 ("POST /instances pinned to host (admin-only pin)") and storage.md rollout step 3 (canary instance "pinned to that host… `image_version` forced") both depend on an admin pin that this doc neither provides nor defers. Add the smallest version (e.g., admin-only `host_id`/`image_version` overrides on POST /v1/instances) or explicitly defer and force PM/storage to redesign burn-in and canary.
5. **[REQUIRED] Resolve the capacity-API triplication.** Recommendation: keep `GET /v1/instance-types` (its `available_count` already subsumes PM's `GET /v1/capacity` when one class exists, and it survives the second-class fast-follow). PM and UX adopt it; UX renames `host_class` → `instance_type`; PM drops `GET /v1/capacity`. Any choice is fine — but exactly one must be in the spec before the dashboard is built.
6. **[REQUIRED] Image-version source of truth is duplicated.** This doc pins `instances.image_version` from `instance_types.image_version`; storage.md introduces an `images` table with a one-CURRENT-fleet-wide partial index and says the scheduler stamps from CURRENT. Two mechanisms, one job. Adopt storage's `images` table (it also carries sha256/status, which agents and rollback need) and either drop `instance_types.image_version` or make it a reference into `images`.
7. **[SHOULD] Field-table hygiene on the agent protocol.** (a) CREATE_VM payload carries `hostname`, which host-agent.md omits (it derives `nh-<short8>` from `vm_name`, per vm-infra's template); drop `hostname` from the payload or make host-agent carry it — "verbatim contract" must actually match. (b) Register response carries `vm_shape` and `image_version`, which the agent never consumes (shapes arrive in every CREATE_VM per D6; images come from `agent.yaml` + storage's rollout flow, and a register-time `image_version` contradicts that flow). Drop both fields.
8. **[SHOULD] Port selection: rule on cursor vs lowest-free.** networking.md's per-host cursor argument (avoids immediate port recycling → `REMOTE HOST IDENTIFICATION HAS CHANGED` for returning customers) is correct and is a one-line change inside the existing allocation transaction. Adopt it, and add networking's asked-for `CHECK (port_block_start <= 59000)` to match the gateway accept range.
9. **[SHOULD] Adopt storage's scheduler disk clause** (`hosts.disk_budget_gb` + the two-clause filter: reserve-as-full sum + `disk_free_gb > 75`). Without it, nothing stops placement onto a disk-critical host except the agent's last-line bounce.
10. **[MINOR]** PM specs max 5 SSH keys/account; this doc has no cap. (Cheap to add, prevents a junk-key table.) Also note: ACK-on-fetch increments `attempts`, so two *lost long-poll HTTP responses* exhaust CREATE's `max_attempts=2` and fail the instance without the agent ever executing anything. Consider max_attempts=3 for CREATE or incrementing attempts only on an error result.

Over-engineering check: passes. 14 V1 endpoints is near the floor for the locked CX; the deliberate omissions (pagination, password reset, admin UI) are right for one founder.

---

## 2. host-agent.md — approve-with-changes

The most build-ready document. The journal/resultq idempotency story, the full-DELETE-body cleanup invariant, the deterministic naming contract (`nh-<uuid>`, MAC from UUID, IP from gpu_slot), and the reconcile design are exactly what the locked shape demands, and it is the only core doc that fully consumed the PM reboot ruling. Required changes:

1. **[REQUIRED] Stale vm-infra reference in Conflicts (a).** It justifies define-from-XML by citing "vm-infra's domain contract (kvm-hidden, vendor_id, rom bar off, video none)" — vm-infra.md explicitly *rejects* `<kvm hidden>` and vendor-id spoofing ("cut the cargo cult"). The define-from-XML conclusion still stands (rom bar off / video none / multifunction hostdev are the real reasons), but the cited contract elements must be corrected before someone "fixes" the domain template to match the stale citation.
2. **[REQUIRED] CREATE_VM payload claims "control-plane contract, verbatim" but omits `hostname`** (present in control-plane.md's payload). Resolve jointly with control-plane finding #7a — recommend control-plane drops the field and this doc states the derivation (`nh-<first 8 hex of vm_name>`) as the contract.
3. **[REQUIRED] rules.nft persistence contradicts networking.md.** netshim "persists /etc/nodehive/rules.nft" while networking's DNAT-lifecycle table specifies host rules are deliberately **not** persisted ("no stale rule file to fight"; reconcile is the persistence mechanism). Reconcile step 6's atomic rebuild-from-expected makes the file redundant at best and a stale-rule hazard at worst (if anything loads it at boot before reconcile runs). Pick one story with networking; if the file stays, spec exactly when it is loaded and that reconcile always overwrites it.
4. **[SHOULD] Adopt storage.md's additive contract explicitly:** heartbeat `disk_total_gb` + `images_ok[]`; imagesync `.partial` + fsync + atomic rename + HTTP Range resume + 24 h `.partial` GC; 90-day journal retention; and a stated guarantee that journal entries retain **full CREATE_VM payloads** — storage's DB-restore runbook (journal replay) silently depends on this and it is not currently promised anywhere in this doc.
5. **[MINOR]** Enrollment step 4's register response omits `vm_shape`/`image_version` that control-plane.md returns — correct behavior, wrong-looking mismatch; resolves with control-plane #7b. Also surface in UX copy that REBOOT of a shut-off domain does `virsh start` (Force reboot doubles as power-on after in-guest poweroff).

Over-engineering check: passes. Fourteen modules reads heavy but each is a small, named responsibility; the 5-min nft audit + journal are justified by the no-persistence networking contract and storage's restore runbook respectively. Serial executor is the right call at 1–2 GPUs/host.

---

## 3. vm-infra.md — approve-with-changes

The domain XML table (with one-line rationales), the golden-image runbook, and the disqualify-don't-ACS-override stance are excellent and squarely inside the honesty posture. Required changes:

1. **[REQUIRED] Launch shape contradiction.** This doc's class-c (RTX 4090) shape is **28 vCPU / 48 GB RAM / 500 GB disk**; product-manager.md's create-screen wireframe sells "RTX 4090 24GB · **8 vCPU · 32 GB RAM · 200 GB** · $0.60/hr". These cannot both be the launch `instance_types` row, and storage.md's disk-budget math (600 GB single-GPU class-c qualification) keys off the 500 GB figure. PM and vm-infra must converge on one set of numbers before the pricing page, instance_types seed row, or qualification formula are real. (TRB note: 8 vCPU/32 GB on a 16c/32t-64GB host strands sellable capacity; the PM wireframe numbers look like placeholders — but that is PM's call, not ours.)
2. **[REQUIRED] Mark the catalog against PM's single-class launch.** PM ruled ONE host class at launch (cut-list). Keep class-a/b as *qualification reference classes*, but state that only class-c ships as an `instance_types` row at launch, so nobody builds three classes' worth of capacity plumbing.
3. **[SHOULD] Adopt networking's sshd ask** in build step 6: add `ClientAliveInterval 60` + `ClientAliveCountMax 10` to the golden image's sshd drop-in (networking.md keepalive layer 2 depends on it; currently only PasswordAuthentication/PermitRootLogin are set).
4. **[SHOULD] Adopt storage's `error_policy='enospc'`** on the root-disk `<driver>` element (pause-on-ENOSPC instead of corrupting customer filesystems; storage watermark design assumes it).
5. **[SHOULD] Adopt storage's amended disk qualification formula** (their Conflicts #2): "free disk ≥ 100 GB + shape_disk_gb × rentable GPUs" — checklist #3's flat "≥1 TB" under-provisions a 2-GPU class-c host (needs 1.1 TB).
6. **[MINOR]** DEFERRED bullet 1 ("Stop/start/reboot — D5 default stands") is stale vs the PM ruling; reboot costs vm-infra nothing (`on_reboot=restart` + `virsh reset` already work) but the line should reflect the ruling. Checklist #1 cites "verified in runbook step 6" for VT-x/SVM — step 6 verifies IOMMU/DMAR, not CPU virt; fix the cite (kvm-ok in step 9 is the actual check).

Over-engineering check: passes. Three classes is mild over-spec (finding #2); everything else (no qemu-guest-agent, no CPU pinning, no VNC) is correctly cut.

---

## 4. networking.md — approve-with-changes

The topology, the derived-WG-IP-from-port_block_start trick (one allocator, no drift), the SNAT decision with its asymmetric-routing rationale, the MTU/MSS engineering with a named regression signature, and the failure-mode table are first-rate. The problem is that the document argues with a host-agent.md that no longer exists. Required changes:

1. **[REQUIRED] Conflicts #1, #2, #4, #5 and Host-Agent dependency items (a)–(c) reference a stale host-agent revision.** Current host-agent.md uses a native nftables table `inet nodehive` with the forward chain at priority filter−1 (so invariant 2 — evaluate before libvirt's reject — is satisfied structurally, no `-I FORWARD 1` involved), DNATs to the deterministic DHCP-reserved IP ("no lease sniffing, ever", CREATE step 6), and reports `wg_handshake_age_s` (not `wg_up`). All four "conflicts" are already resolved in the artifact; conflict #5 even "accepts" an iptables-nft choice host-agent no longer makes, while host-agent simultaneously asks networking to confirm the nftables contract networking says it withdrew. Rewrite the conflicts section and re-state the three invariants as the binding contract against the nft-table design — otherwise the PM re-arbitrates solved issues or a builder implements the stale iptables version.
2. **[REQUIRED] Host-rule persistence story conflicts with host-agent.md** (mirror of host-agent finding #3): this doc mandates "None on disk — deliberate"; host-agent persists `/etc/nodehive/rules.nft`. Agree on one mechanism and write it down in both docs.
3. **[SHOULD] Port cursor (Conflicts #3) is the one genuinely open item** — push it to a control-plane/PM ruling (TRB recommends the cursor; see control-plane finding #8), along with the `port_block_start <= 59000` CHECK.
4. **[SHOULD] The onboarding-ordering hole this doc implies should be closed control-plane-side.** Gateway peer + DNAT are founder-manual after register (correctly preserving "no runtime gateway calls"), but nothing prevents placement before they exist — see control-plane finding #3; networking should add one line to its onboarding runbook: "host is PATCHed ONLINE only after the smoke test passes."
5. **[MINOR]** Gateway as accepted SPOF + bandwidth ceiling is honestly stated and right for V1 (cattle-rebuild in 30 min). First-connection MITM caveat + fingerprint mitigation is exactly the no-theater posture. No changes.

Over-engineering check: passes; arguably the most minimal of the five while still engineering the two things that actually kill residential SSH (MTU blackholes, NAT timeout).

---

## 5. storage.md — approve-with-changes

Reserve-as-if-full is the correct simplicity move (makes scheduler disk safety near-vacuous by construction), the rollout/rollback runbook with flip-is-last is sound, the restore runbook's "do NOT start the API before journal replay" insight is the single most important operational sentence in the whole design set, and the durability copy is the honesty posture done right. Required changes:

1. **[REQUIRED] Mis-stated claim about control-plane's image column.** This doc says the `images` table "answers control-plane's currently-unspecified source" for `instances.image_version` — control-plane.md *does* specify a source (`instance_types.image_version`). There are now two competing sources of image truth; the finding is real but the framing hides it. Drive the explicit reconciliation (TRB recommends this doc's `images` table wins; see control-plane finding #6).
2. **[SHOULD] One-CURRENT-fleet-wide partial unique** is correct under today's single class + single image line (D2/D6), but it structurally blocks PM's stated class-b fast-follow if classes ever need different images. Add one sentence: "becomes per-class CURRENT when a second class ships" so the index isn't treated as load-bearing forever.
3. **[SHOULD] Specify who measures `disk_budget_gb`.** "Recorded at enrollment" as an admin host-create field, but free disk on `/var/lib/nodehive` is only knowable after OS install — at admin host-create time the founder is guessing from the curation call. Either the installer reports it (then it can't be an admin-create field) or the founder enters the curation-call figure and the agent's heartbeat `disk_total_gb` corrects it. One line, but it's a number the scheduler trusts.
4. **[SHOULD] The journal-replay restore path depends on host-agent promises not yet in host-agent.md** (journal retains full CREATE payloads; 90-day retention). Get them adopted (host-agent finding #4) or the quarterly game-day will discover the journal doesn't contain what the runbook needs.
5. **[MINOR]** Account-mapping by SSH-key fingerprint during restore is fine at V1 scale; note it fails for an account created inside the loss window (the doc's step 7 already covers the customer-comms side — good).

Over-engineering check: passes — barely. Hourly encrypted backups + healthchecks dead-cron detection + monthly restore drill is the right floor; the quarterly 2-hour game-day is ambitious for one founder but is correctly identified as the only proof the journal-replay path works. Keep it.

---

## Cross-cutting risks

1. **Heartbeat protocol forked four ways.** control-plane.md (minimal: 2 request fields, `{}` response), host-agent.md (+4 request fields, `expected_instances[]` response), networking.md (requires `wg_handshake_age_s`), storage.md (+`disk_total_gb`, `images_ok[]`). Everyone flagged it; nobody owns the merge. One arbitration must freeze a single heartbeat field table — it blocks both the agent and the control plane from being built. Recommended outcome: control-plane adopts all additive fields + `expected_instances[]` (zero new endpoints, and the locked reconcile semantics are impossible without it).
2. **REBOOT ruling propagation is incomplete.** PM ruled, host-agent shipped it, control-plane.md still defers it and no document anywhere specs the reboot-vs-delete interaction under the one-in-flight constraint or the customer-visible behavior of a terminally failed reboot. Until control-plane.md is amended, the create→SSH→delete(+reboot) path is unbuildable as specced.
3. **Launch shape numbers contradict** (PM wireframe 8 vCPU/32 GB/200 GB vs vm-infra class-c 28/48/500), and the pricing on the same wireframe ($0.60/hr, 65% split) lacks founder sign-off (external blocker). The instance_types seed row, pricing page, host agreement, and storage's disk-budget formula all key off these two unresolved numbers.
4. **Capacity/class API triplication** (`GET /v1/instance-types` vs `GET /v1/capacity` vs UX's `GET /v1/classes` + `host_class`). Pick one before any dashboard code exists. TRB recommendation: `GET /v1/instance-types` subsumes the others and survives the second-class fast-follow.
5. **Document drift between networking.md and host-agent.md** — each cites a superseded revision of the other (iptables `-A` vs nftables priority filter−1; lease-polled IP vs DHCP reservation; `wg_up` vs `wg_handshake_age_s`; withdrawn-vs-requested nft table contract; plus host-agent citing vm-infra's deleted kvm-hidden elements). The *designs* converged; the *conflict registers* did not. Risk: PM re-arbitrates solved issues, or a builder implements the stale variant. A wave-3 cross-reference sweep should be mandatory before any code.
6. **New-host activation gap**: `/agent/register` → ONLINE makes a host schedulable before its gateway WG peer/DNAT exist and before burn-in — and instance readiness is probed host-locally, so an instance can reach RUNNING with no working public SSH path. One-line state-machine fix (register → DRAINING; founder PATCHes ONLINE after smoke test + burn-in) closes it and gives PM's "live only after burn-in" gate a real mechanism.
7. **Auth needs one formal ruling.** Engineering is fully converged on control-plane.md's email+password (PM withdrew magic-link), but UX still flags it unresolved; a single line in PROJECT_STATE ("D7-V1: email+password per control-plane.md §Auth") closes it fleet-wide.
8. **No owner among the five for control-plane hosting, TLS, and DNS beyond `gw.nodehive.io`.** control-plane.md asks networking for `api.nodehive.io` DNS/TLS; networking's charter excludes it; storage asks networking only for `images.nodehive.io` DNS. Verify the devops deliverable owns the control-plane VPS, certificates, and these two DNS names — otherwise the API has no place to run.
9. **ACK-on-fetch attempt accounting**: marking ACKED + incrementing `attempts` on delivery means lost HTTP responses consume attempts; with CREATE `max_attempts=2`, two lost long-poll responses fail an instance the agent never saw. Low probability, but cheap to fix (CREATE max_attempts=3, or increment on error result only).
10. **Restore-path dependency chain**: storage's DB restore assumes journal entries retain full CREATE payloads and survive 90 days — currently an un-adopted ask on host-agent. If wave-3 doesn't land it, the backup story silently loses its recovery half.
