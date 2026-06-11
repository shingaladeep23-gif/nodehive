# Technical Review Board — Quality, Security & Ops
Reviewer: TRB — Quality, Security & Ops. Date: 2026-06-10.
Scope: security.md, qa-lead.md, integration-testing.md, failure-injection.md, devops.md.
Lens: test plans vs failure matrix; failure matrix vs state machines; deployment realism for the budget; threat-model coverage of gateway and agent-update paths; the single missing test that would let a broken V1 ship.
Inputs read in full: PROJECT_STATE.md, the five deliverables, plus control-plane.md, host-agent.md, networking.md, storage.md, ux-designer.md, vm-infra.md (spot-verified), product-manager.md (spot-verified), and reviews/trb-core-engineering.md.

## Summary verdicts

| Deliverable | Verdict |
|---|---|
| security.md | **approve-with-changes** |
| qa-lead.md | **approve-with-changes** |
| integration-testing.md | **approve-with-changes** |
| failure-injection.md | **approve-with-changes** |
| devops.md | **approve-with-changes** |

No blocks. This is an unusually coherent quality wave: the three test documents independently caught the same wave-1 contradictions (reboot, capacity endpoint, shape, enrollment TTL), the failure matrix is genuinely keyed to the real transition tables, and the deployment design is honest about a one-founder budget. The deltas below are: (1) the failure matrix has no rows for REBOOT_VM even though all three test docs treat reboot as shipping; (2) the catastrophic-failure defenses (R1 mass-orphan cap, alert path) have no repeatable QA tests; (3) the threat model skips the build/deploy supply chain — the agent-update path in particular; (4) one named missing test (neighbor-survives-churn) that every current plan would pass while broken; (5) fixture and gate triplication that a one-founder team cannot afford.

## Wave-1 conflict status (checked against these five documents)

| Conflict | Status in this wave |
|---|---|
| Auth mechanism | **Converged, ruling still owed.** security.md §Auth ratifies control-plane's email+password with hardening deltas (◆) — the security ruling now exists. The formal one-line PROJECT_STATE ruling to close UX's flag is still missing; security.md should have cited the open UX flag rather than ratifying silently. |
| D5 reboot ruling | **Consumed, not propagated.** qa-lead (AC-9/AC-10, HA-7/HA-8), integration-testing (J05, Conflict #2 "test-blocking"), and failure-injection (pipeline citations) all build on reboot shipping. control-plane.md still defers it (confirmed: its DEFERRED list + commands CHECK lacks REBOOT_VM), so AC-10/J05 are unrunnable. New gap found this wave: the failure matrix has no REBOOT_VM rows at all (see failure-injection finding 1). |
| Class-selection API | **Open; handled defensively.** qa-lead C2/C3 and integration-testing Conflicts #1/#7 target `GET /v1/instance-types` and parameterize shape from the API — tests survive any ruling. Core-engineering's recommendation (keep `instance-types`, UX renames `host_class`) stands; rule it. |
| Pricing placeholders | **Correctly untouched.** None of these five embed $0.60/65%. Note: AC-12 and J03 assert "not billed" dashboard copy, which presumes signed-off pricing-page copy exists at launch — the external blocker gates the test fixtures' copy assertions too. |

---

## 1. security.md — approve-with-changes

The strongest security artifact a V1 of this shape could ask for: every isolation requirement has a pass test, the token lifecycle is complete, the launch checklist is executable, and the DEFERRED list refuses theater (VRAM scrub, Vault, image signing) with correct reasoning. The gateway is well covered (threats #12/#17/#18/#19 + checklist #6/#7 + the `iif <pub-if>` fix to networking.md's unqualified `tcp dport 20000-59999` input accept — verified real at networking.md §gateway nftables, line "input: … tcp dport 20000-59999"). Required changes:

1. **[REQUIRED] Threat model gap: software supply chain / agent-update path.** The model covers all five runtime boundaries but not the build pipeline. Missing rows: (a) compromised GitHub repo / Actions → malicious `nodehive-api` deployed to prod (devops.md puts a prod-capable deploy SSH key in GitHub Actions secrets — a standing path to the crown jewel that threat #21 does not cover); (b) compromised CI artifact → malicious `nodehived`, which runs **as root on every host** and is installed by founder hand from CI builds (devops.md §CI: "Agent rollout is NOT CI: founder installs artifacts by hand"). Golden images get sha256 pins in `agent.yaml`; the agent binary — strictly more powerful — has no integrity story anywhere. Minimal V1 mitigations to spec: GitHub 2FA + branch protection on `main`; prod deploy key in a GitHub *environment* with required-reviewer protection; CI publishes artifact sha256 in the release record and the founder verifies it before installing `nodehived`; record installed-agent sha per host alongside `agent_version`. Add the CI deploy key and the GitHub account itself to the secrets inventory.
2. **[REQUIRED] Add REBOOT_VM to H8's input-surface claim.** H8 asserts "only guest-influenced input is the SSH public key." With reboot shipping, the customer can now trigger REBOOT_VM at will — payload is `{vm_name}` (server-generated, safe), but the claim should be re-verified and restated against the post-D5-ruling command set so nobody cites a stale invariant.
3. **[SHOULD] One threat row for the dashboard web surface.** Single origin + SameSite=Lax (devops.md decision, control-plane auth) handles CSRF; nothing anywhere mandates template auto-escaping or a CSP for the server-rendered dashboard. One row + one checklist line ("CSP header present; reflected-input check on instance `name`") is proportionate — instance `name` is customer-controlled and rendered.
4. **[SHOULD] Own the enrollment-token copy fix.** ux-designer.md shows `nhe_…` / "valid 24h" (verified, ux-designer.md wizard step + error-state table) vs your 72 h / `nh_enroll_`. QA C5 and integration-testing #5 both route around it; you own the lifecycle — issue the one-line instruction to UX rather than leaving it in two test docs' conflict lists.
5. **[MINOR] Checklist #18 dependency note.** "Disclosure checkbox blocks create; copy items 1–8 present" — items 2–7 are *your* must-say list folded into PM copy that does not yet exist with founder sign-off (pricing blocker adjacent). Mark #18 as blocked-on-PM so the checklist's "all PASS" claim is honest about its external dependency.

Gateway/agent-update lens verdict: gateway covered well; agent-update path **not covered** — finding 1 is the substantive hole.

---

## 2. qa-lead.md — approve-with-changes

The environment-tier decision (TE-0 fake agent / TE-1 laptop / TE-2 burn-in) is exactly right for the hardware reality, the AC table is binary and budgeted, and the conflicts list (C1–C7) is the best cross-document audit in the wave — C7's stale-cross-reference catch is Coordinator-grade. Required changes:

1. **[REQUIRED] Adopt the failure matrix explicitly.** The plan covers F2 (HA-9, J12-adjacent), F3 (NET-4), F4 (NET-5), F5 (CP-6 adopted), F6 (HA-16), F9 (NET-6) — but F1a/F1b/F1c (host power loss, the failure mode most characteristic of prosumer hosts) and F7 (control-plane outage / data-path independence) appear nowhere in the regression checklist; they live only in failure-injection's manual runbook, whose cadence runs CP-1b/c and CP-7 **once before launch** and then only "on relevant code change." Add a regression row: "failure-injection matrix rows F1a–F9 pass per chaos runbook cadence; F1a/F2/F3/F6 re-run at every new-host burn-in" so the matrix is owned by the release gate, not by a parallel document.
2. **[REQUIRED] R1 (mass-orphan cap) needs a repeatable QA test.** Failure-injection R1 is "the only technical defense" against a stale DB restore deleting every customer VM, and its only test is the quarterly CP-8 game-day. This is a TE-1-able test (point an agent at a seeded stale DB missing 2 of its live VMs → assert `mass-orphan-blocked`, zero deletions) and belongs in your HA series + regression checklist. Note HA-10 (single-orphan cleanup) and R1 (refuse >1) must be asserted as a *pair* or someone will "fix" one against the other.
3. **[REQUIRED] Add the neighbor-survives-churn test (see cross-cutting: the single missing test).** Two RUNNING instances on one host; CREATE/DELETE/REBOOT churn on one; assert the other's established SSH session and fresh connections survive throughout — including across reconcile's atomic `nft -f` flush+rebuild of `inet nodehive` (host-agent reconcile step 6) and per-rule add/remove during the pipelines. Every existing test churns on an otherwise-empty host; H6 tests isolation, not continuity. Runs on TE-1 with `gpu.dev0` + a stub second instance.
4. **[SHOULD] Test the alert path.** The failure matrix's entire detection column and devops alerts #3/4/6/7 flow through an in-monolith alerter that no test exercises. Add one TE-0 case: inject a `host.disk_warn` event / drift heartbeat via the fake agent → assert alerter emits (SMTP capture or log assertion). Pairs with devops finding 3.
5. **[SHOULD] AC-8 is currently unfalsifiable** — "matches the shape sold" has two answers until C1 is ruled (correctly flagged). State that AC-8, like the IT suite, parameterizes from `GET /v1/instance-types` rather than the marketing copy, and add a separate copy-vs-API consistency check item so the marketing number gets caught at release time.
6. **[MINOR] TE-1 realism note.** `gpu.dev0` (2 vCPU/3 GB) on the 6 GB FX705DD leaves <3 GB for host + libvirt + agent + Postgres-adjacent tooling; state that TE-1 runs control plane on a separate machine (devops dev env) or accept swap-induced timing noise in AC budget reruns on TE-1.

Failure-matrix lens verdict: good coverage of F2–F6/F9 at component level; F1 and F7 ownership must be pulled into the regression gate (finding 1).

---

## 3. integration-testing.md — approve-with-changes

The mock/real boundary ("what must be real" enumerates exactly the layers with named traps — forward precedence, MTU, GPU reset, cloud-init timing) is the best methodological decision in the wave, and the global-cleanup-sweep-fails-the-journey rule plus the FLAKY policy are exactly how residential-link reality should be handled. J10's named FORWARD-precedence assertion and J08's keyscan-vs-API fingerprint proof are launch-grade. Required changes:

1. **[REQUIRED] Merge the duplicated mock agent.** Your `mockhived` and qa-lead's "fake agent" are the same fixture specced twice with different failure-mode vocabularies (`ack-then-die`/`duplicate-result`/`slow-create` vs `ack-then-vanish`/`duplicate result`/`delayed result`). One founder cannot maintain two protocol stubs conformance-pinned to host-agent.md. One fixture, one owner (QA builds, you and host-agent review), one control-file vocabulary — both documents amend to cite it.
2. **[REQUIRED] Merge the triplicated go-live gate.** Gate-2 "subsumes and replaces ad-hoc burn-in checks," while qa-lead ships a 24 h burn-in script (TE-2 gate) and failure-injection adds CP-1a/2/3/6 to "every new host's burn-in." Three documents define new-host go-live with overlapping, non-identical content. Produce one merged host-go-live checklist (J09 + J01/J05/J08/J10 + QA 24 h burn-in + FI chaos rows + security checklist host rows) and have PM ratify it as *the* gate — also the enforcement point for core-engineering's new-host-activation finding (hosts are placement-eligible at register, before the gateway peer exists; until control-plane fixes that, this gate is the only thing standing between a registered host and a customer placement with no SSH path).
3. **[SHOULD] J05 exercises only one of the two reboot branches.** `sudo poweroff` tests the shut-off→`virsh start` path (HA-7). The wedged-guest path (HA-8: domain running, no banner, `virsh reset`, error-no-cleanup on probe failure) has no E2E coverage. Add a variant: in-guest `sysctl kernel.panic=0` + `echo c > /proc/sysrq-trigger` → hung kernel, then reboot endpoint → assert recovery via reset, and the terminal-failure semantics (instance stays RUNNING, founder event) if the probe deadline trips.
4. **[SHOULD] Add the F3 split-brain probe to a journey.** No journey covers WG-down-heartbeats-up (failure matrix F3, the case where the dashboard lies). One step appended to J10's family: inject the `inet chaos` UDP-51820 drop, assert API still shows `host_reachable:true` (documenting today's dishonest behavior), and flip the assertion when failure-injection Conflict #3's `host_reachable` redefinition is ruled. A journey that pins current behavior forces the arbitration to land.
5. **[SHOULD] Control-plane outage (F7) has no journey.** Data-path-independence during a monolith restart is the core deploy-safety claim devops relies on for every release ("agents retry, VMs unaffected"). Adopt chaos CP-7 as a Tier-B journey step or cite it as a Gate-launch row, so it is re-run when the deploy machinery changes, not only once pre-launch.
6. **[MINOR] Tier-B serialization risk is stated but should be loud:** Gate-launch requires all 12 journeys; 7 are Tier B; Tier B is blocked until the first curated host exists. The launch critical path runs through one not-yet-existing machine — surface this to PM as a schedule risk line, not just an environment note.

Dependencies are correctly enumerated and match host-agent/QA asks verbatim (pin mechanism, REBOOT_VM, `expected_instances[]`, fingerprints) — good convergence discipline.

---

## 4. failure-injection.md — approve-with-changes

The best document in this wave. The matrix is keyed to the actual I/H/C transition tables (citations verified accurate, including control-plane's `200 {}` heartbeat response and missing PROVISIONING/DELETING dead-host exits), R1 is the single most valuable catch across both waves (the only technical backstop against a restore-driven mass deletion), and R2/R3 convert two silent dead ends into specced sweeper rows. Injection methods are practical and respect the locked shape (smart plug, PATH shim exploiting D3's shell-outs, separate `inet chaos` table honoring the two-owner nft contract). Required changes:

1. **[REQUIRED] The matrix does not cover REBOOT_VM — the state machine grew and the matrix didn't.** All three test documents (and host-agent.md's shipped pipeline) treat hard reboot as in-scope, but F-rows cover only CREATE/DELETE/infrastructure. Missing rows: (a) host power loss / agent crash mid-REBOOT (journal `started`, no result → reconcile step 3 re-probe; verify no cleanup is run against a healthy disk); (b) REBOOT_VM terminal failure at max_attempts=3 — what is the I-table outcome? Instance must stay RUNNING (PM ruling: no state transition) with a founder event; today no document states the terminal-failure side effects, so the chaos spec can't assert them. Add F10a/F10b and route the side-effect question to control-plane via your existing R-mechanism.
2. **[REQUIRED] Matrix-vs-state-machine residual gaps to close or explicitly accept:** (a) host dies while DRAINING with RUNNING instances — DRAINING has no heartbeat-silence row in the H-table beyond OFFLINE; confirm DRAINING→OFFLINE→(return)→DRAINING round-trips and that R2's timeouts apply equally to draining hosts; (b) host dies in the SCHEDULED→ACK window — covered at TE-0 by QA CP-9; cite it so the matrix's coverage map is complete rather than silently delegated.
3. **[SHOULD] F1a's "≤5 min to all VMs SSH-reachable" assumes libvirt autostart is set per domain.** host-agent reconcile step 6 only `virsh start`s shut-off domains "when the host just rebooted (autostart should have done it)" — the word *should* is doing load-bearing work. Add a pass criterion: CREATE pipeline marks `virsh autostart` (or reconcile is ruled the sole restart mechanism), verified during CP-1a.
4. **[SHOULD] Detection column is circular until R3 lands.** Half the matrix's detection signals route through alert consumers that don't exist (your own F3 note: "today nothing fires"). Mark detection cells that depend on R3 explicitly, and add "R3 implemented + one alert observed end-to-end" as a pass criterion of the pre-launch full-suite run — otherwise the suite can pass with a dead detection layer (pairs with devops finding 3 and QA finding 4).
5. **[MINOR] Cadence asymmetry:** burn-in re-runs CP-1a but not CP-1b/c (mid-CREATE/mid-DELETE power loss), which are the rows most likely to regress with agent changes. Cheap fix: add CP-1b to the "on relevant code change" trigger list explicitly keyed to host-agent pipeline/journal edits.

State-machine lens verdict: I/H/C coverage is strong and honestly cited; the REBOOT omission (finding 1) is the one real hole.

---

## 5. devops.md — approve-with-changes

Deployment realism verdict: **realistic, with margin.** ~€18.30/mo against a <$35 ceiling on Hetzner CX32/CX22 is correct sizing for a monolith + Postgres at tens of instances (prices spot-checked: CX32 ≈ €7.6, CX22 ≈ €3.8, Hetzner backup ≈ 20% of server, R2 ≈ $0.45/30 GB). Additive-only migrations → symlink rollback is the right one-founder deploy story; the single-origin dashboard decision kills CORS/cookie complexity; the secrets table maps 1:1 onto security's inventory; the PrivateKey-placeholder resolution of the networking-vs-security git conflict preserves both intents. Required changes:

1. **[REQUIRED] UptimeRobot free tier polls at 5-minute intervals, not 1.** Alert #1's "fails 2 consecutive probes" is therefore ~10 min worst-case detection of a dead API, not ~2 min. Either restate the detection budget honestly or pay for 1-min checks (~$8/mo — still inside the ceiling). The doc currently claims a free tier feature that doesn't exist; fix before someone builds runbooks around 2-min detection.
2. **[REQUIRED] The alerter needs a dead-man.** Alerts #3/4/6/7 (host offline, instance FAILED, disk, WG stale) all depend on the in-monolith alerter loop + SES creds. If the loop wedges or SES sandbox/credentials break, every email alert disappears silently — and the failure matrix's detection column dies with it. One more healthchecks.io check pinged by the alerter loop each cycle (you already own the pattern) closes it. Also add the SES production-access (sandbox exit) + domain verification step to the founder account-setup dependency — alert email is load-bearing and SES sandboxes by default.
3. **[REQUIRED] Bound the CI deploy key's blast radius.** A prod-capable SSH key in GitHub Actions secrets makes a GitHub account/Actions compromise equal prod code execution on the crown-jewel box (threat #21's vector list misses it — see security finding 1). Cheap containment: prod key in a GitHub *environment* with required-reviewer protection on `workflow_dispatch`; key restricted in `authorized_keys` to a forced rsync-target command; pubkey rotation noted in the secrets table. Coordinate the threat-model row with Security.
4. **[SHOULD] Prod smoke never proves an instance can reach RUNNING.** Smoke = healthz + login + list; staging S4 stops at REQUESTED; the nightly full path runs only "when the staging host heartbeats" (laptop). A release that breaks the scheduler/command queue against real Postgres passes every deploy gate. Partially mitigated by Tier-A CI (mockhived reaches RUNNING per merge) — state that explicitly as the compensating control, and make the staging nightly's silence (laptop off for N days) itself an alert, otherwise the full-path check can quietly not run for weeks.
5. **[MINOR]** (a) Staging co-residency (CP + gateway on one CX22) is fine pre-customer; add one line that promoting staging to any customer-facing duty requires splitting, so it isn't forgotten. (b) Conflict #4 (dashboard origin) needs UX/Control-Plane concurrence — track it to closure, it gates cookie scope and CSP (security finding 3).

Budget lens verdict: the design is buildable and operable by one founder; nothing here is over-engineered — the DEFERRED list (no Terraform, no Prometheus, no blue-green) is correctly proportioned.

---

## The single missing test (lens question, answered)

**Neighbor-survives-churn.** Two RUNNING instances on one host; run CREATE/DELETE/REBOOT churn on one while asserting the other's established SSH session and new connections stay live — including across the agent's atomic `nft -f` flush+rebuild of the `inet nodehive` table at reconcile (host-agent step 6) and the per-rule DNAT add/remove inside every pipeline.

Why this one: every acceptance criterion (AC-1..14), every journey (J01–J12), and every chaos row (F1–F9) churns instances on an *otherwise-idle* host or asserts isolation (H6), not continuity. The agent's whole-table flush+load sits in the path of every create, delete, reboot recovery, and host-reboot reconcile. A serialization or rebuild bug there — table briefly empty, wrong rule set loaded, survivor's DNAT/forward rule dropped — breaks every co-resident customer on every churn event, on exactly the multi-GPU hosts the business wants most, and would pass the entire current test estate green. Assigned: QA finding 3 (owner), IT to fold a two-instance variant into J01/J05 cleanup phases, FI to add the assertion to CP-1a/CP-2 pass criteria.

Runner-up (detection, not function): no end-to-end test that an alert email actually leaves the building (QA 4 / FI 4 / DevOps 2). A V1 with a dead alerter ships "working" and fails silently at the first real host incident.

---

## Cross-cutting risks

1. **REBOOT ruling propagation is now test-critical, not just spec hygiene.** AC-10, J05, HA-7/8 are all blocked on control-plane.md's one-line amendment, and the failure matrix has no reboot rows at all. One amendment unblocks three documents; until it lands, "reboot ships" is a ruling with no testable surface.
2. **`expected_instances[]` in the heartbeat response is the single highest-leverage protocol fix.** Host-agent reconcile, FI R1/R4 ("mandatory"), J10/J12 assertions, and every power-loss recovery path consume it; control-plane returns `{}` (verified). Same arbitration core-engineering demanded — now four documents deep.
3. **Detection layer is a single point of failure with no test.** Failure-matrix detection column → R3 alert consumers (unbuilt) → in-monolith alerter (untested, no dead-man) → SES (sandbox by default). Four documents assume it works; none verifies it.
4. **Go-live gate triplication + the activation hole.** QA burn-in, IT Gate-2, and FI burn-in chaos rows define three overlapping new-host gates, while the control-plane schema makes hosts placement-eligible at register — before the gateway peer or any gate runs. Merge to one ratified checklist AND fix the schema (register → not-ONLINE); the gate alone is procedural protection for a structural hole.
5. **Supply-chain blind spot.** Threat model covers every runtime boundary but not the pipeline that produces the root-running agent binary and the crown-jewel monolith; the prod deploy key lives in GitHub Actions. Cheap V1 containment exists (security 1 / devops 3) — it just has to be written down.
6. **Everything real serializes on one not-yet-existing host.** Tier B, TE-2, burn-in, the chaos suite, and Gate-launch all require the first curated host; the FX705DD cannot stand in (6 GB RAM, unverified IOMMU). This is the launch schedule's critical path and belongs on PM's risk register.
7. **Fixture duplication.** Fake agent vs `mockhived` — one protocol stub specced twice; conformance-pinning two stubs to host-agent.md guarantees drift for a team of one.
8. **Split-brain `host_reachable` (F3).** Heartbeats ride public HTTPS, customers ride WireGuard; a host can look perfectly healthy while every VM is unreachable, and the dashboard shows RUNNING. FI Conflict #3's proposed fix (`heartbeat fresh AND wg_handshake_age_s < 300`) is right, costs UX nothing, and should be ruled this wave.
9. **Copy/constant drift between UX and the authoritative owners** — enrollment TTL (24 h vs 72 h), token prefix (`nhe_` vs `nh_enroll_`), uplink floor (25 vs 50 Mbps), shape numbers (C1), class count (C3). Each is trivial; collectively they mean the dashboard would be built against five wrong constants. One PM sweep closes all five.
10. **External blocker re-confirmed:** pricing ($0.60/hr, 65% split) still lacks founder sign-off; these five documents correctly avoid embedding it, but security checklist #18 and AC-12/J03 copy assertions are downstream of signed-off copy.
