# Technical Review Board — Product & Frontend
Reviewer: TRB — Product & Frontend. Date: 2026-06-10.
Scope: product-manager.md, ux-designer.md, landing-page.md, dashboard.md, docs-lead.md — reviewed against PROJECT_STATE.md (single source of truth) and against each other.
Lens: product flows vs engineering constraints; copy overpromise (confidentiality / durability / SLA); dashboard data needs vs planned API (API-GAP lists); onboarding completeness and consistency across PM, UX, and docs.

## Status of the four known wave-1 conflicts

| # | Conflict | Status after this document set |
|---|---|---|
| 1 | Auth mechanism (magic-link vs email+password) | **Resolved in substance, stale on paper.** product-manager.md rev 2 formally withdraws magic-link and adopts control-plane's email+password (cut-list row 1; Conflicts #3). ux-designer.md Conflicts #1 still describes PM as shipping magic-link — written against PM rev 1. All wireframes, dashboard S1, and docs quickstart already implement email+password. Needs: one Coordinator ratification line + a one-paragraph edit to ux-designer.md Conflicts #1. No screen changes. |
| 2 | D5 reboot ruling propagation | **Consistent inside this review set; still unpropagated outside it.** All five documents implement the PM ruling (hard reboot SHIPS, stop/start DEFERRED). control-plane.md and host-agent.md (outside this set) still say DEFERRED. Dashboard mitigates correctly by building the Force-reboot button behind a flag (G1). Needs: Coordinator amends control-plane.md (+`POST /v1/instances/:id/reboot`, `REBOOT` command type) and host-agent.md (`virsh reset` handler, SSH-banner readiness recheck, no state change). |
| 3 | Class-selection API gap | **Converged by Dashboard and Docs, not yet by PM and UX.** Three names exist for one read: PM `GET /v1/capacity`, UX `GET /v1/classes` (+ `host_class` on POST), control-plane `GET /v1/instance-types` (with `available_count`). dashboard.md G7 and docs-lead.md Conflicts #1 both ratify `GET /v1/instance-types` as canonical and `instance_type` as the POST field. This is the right call (control plane owns the API; the shape works for one class today and two tomorrow). Needs: formal ruling adopting `GET /v1/instance-types` + `instance_type` on `POST /v1/instances`; PM withdraws `/v1/capacity`, UX withdraws `/v1/classes`/`host_class`. Note the residual contradiction: PM's cut-list rationale claims single-class launch "removes class-picker from create API entirely," while dashboard S4 sends `instance_type` always — PM must explicitly bless the always-send field. |
| 4 | Pricing placeholders ($0.60/hr, 65% split) | **External blocker, correctly handled.** Every document marks the numbers as placeholders pending founder sign-off; landing-page.md gates publication on it (checklist #1); the hosts-page derives $0.39/billed-hour from the same two numbers. NOT a design conflict. One exception: ux-designer.md introduces a third unsigned number — $0.35/hr for the RTX 3090 — that no PM document sets (see UX findings). |

---

## 1. Product Manager — product-manager.md
**Verdict: APPROVE WITH CHANGES**

The strongest PM artifact in the set: the D5 ruling is well-argued and engineering-cheap (one command type, `virsh reset`, no new states, existing SSH-banner readiness probe — fully consistent with PROJECT_STATE D3/D5 and the commands-queue shape); every endpoint addition is individually justified per the "extend minimally" allowance; the honesty copy matches the locked posture word-for-word; the cut-list is genuinely minimal.

Findings (all must-fix before freeze, none blocking):

1. **Capacity endpoint name must be withdrawn** (§Customer journey step 5, §Cut-list row 5, §Dependencies). PM ships `GET /v1/capacity` (single count); Dashboard G7 and Docs Conflicts #1 ratified control-plane's `GET /v1/instance-types` as the one availability source. Replace `/v1/capacity` with `/v1/instance-types` and bless `instance_type` on `POST /v1/instances` (dashboard S4 sends it always; PM's deferral rationale "avoids class param in POST" currently contradicts that).
2. **Shape-numbers conflict unacknowledged by its own arbiter.** Landing (Conflicts #2), Dashboard (C2), and Docs (Conflicts #4) all flag RTX 4090 = 8 vCPU/32 GB/200 GB (PM/UX) vs vm-infra `gpu.c1` = 28 vCPU/48 GB/500 GB — and all three route resolution to PM. product-manager.md does not mention the conflict at all (§Wireframe — Create instance prints 8/32/200 as fact). This blocks the pricing card, the disclosure copy, the hosts page, and docs D1/D7. PM must rule.
3. **Contact-address drift** (§Customer onboarding step 7): failure copy says `support@nodehive.io`; landing-page.md Conflicts #3 ruled `hello@nodehive.io` is the single public address and UX/Dashboard already use it everywhere. Amend the in-app failure copy.
4. **"Uptime: 3h 12m" in the instance-detail wireframe** (§Wireframe — Instance detail) has no API source, and in-guest `sudo reboot` / `virsh reset` would falsify any derived figure. Dashboard C4 substituted "Created … (Nd Nh ago)". Ratify the substitution and update the wireframe.
5. **Billing-seam gap (design risk, see cross-cutting #2):** §Customer onboarding states "usage derives from instance timestamps," but PM's own locked interruption copy promises "interrupted hours are credited" and UX/Landing/Dashboard promise non-billing of unreachable hours. Instance start/stop timestamps alone cannot compute unreachable hours — the manual invoicing procedure needs a stated data source (e.g., heartbeat-gap log from the control plane / events table, founder-read via psql). One paragraph defining the manual credit procedure closes this; otherwise the customer-facing promise is unimplementable as specced.
6. Minor: `GET /v1/capacity` is described as carrying "no auth-sensitive data," implying it may be unauthenticated — `GET /v1/instance-types` presumably sits behind session auth. Resolve when adopting the canonical endpoint.

No contradictions with PROJECT_STATE. D5 delegation properly exercised. Onboarding flows (customer 7 steps, host 8 steps) are complete and match UX and Docs.

---

## 2. UX/UI Designer — ux-designer.md
**Verdict: APPROVE WITH CHANGES**

Excellent craft: the state-machine→badge mapping table is exactly right (REQUESTED/SCHEDULED collapsed to QUEUED is a good call), empty/error/loading states are complete per screen, honesty copy is lifted verbatim, the SSH-keys deletion semantics ("deleting a key does NOT remove it from running instances") honestly reflects cloud-init one-shot injection (D2), and the server-rendered no-SPA posture fits the 1-founder team reality.

Findings:

1. **Stale auth conflict (Conflicts #1).** The document still reports PM as shipping magic-link. PM rev 2 adopted email+password. The wireframes already follow the control plane, so no screen changes — but the conflict text must be updated so the Coordinator's formal ruling has a clean paper trail.
2. **Two-class wireframes contradict the single-class launch.** Both the landing wireframe (§Landing page: RTX 4090 + RTX 3090 cards) and the create form (§VM creation Step 1: two radio rows) show two classes; PM's cut-list ships ONE class with the 3090 as fast-follow, and landing-page.md (Conflicts #1) and its checklist #12 already wait on the one-card revision. Revise both wireframes to a single class (keep the two-class layout in an appendix as the fast-follow design if desired).
3. **Invented price: $0.35/hr for the RTX 3090** appears in two wireframes with no PM or founder provenance. Remove it or mark it explicitly as an illustrative non-number; under the pricing sign-off blocker, every printed dollar figure must trace to PM's placeholder table.
4. **Withdraw the `GET /v1/classes` + `host_class` API ask** (§Dependencies — Control Plane) in favor of the converged `GET /v1/instance-types` + `instance_type` (dashboard G7, docs Conflicts #1). The create form is then designable today; UX's own Blockers section currently gates the build on a gap that the sibling teams have already closed.
5. **Admin wizard copy contradicts owning specs** (§Host onboarding wizard Step 2), as flagged by docs-lead Conflicts #2–3: enrollment token "valid 24h" vs security's 72 h; token prefix `nhe_` vs specced `nh_enroll_`; pre-install checklist "25 Mbps+ upload" vs vm-infra's ≥50 Mbps floor (which the hosts page and host runbook both print). Three one-word fixes — but this copy renders on a founder-attended call and the hosts page promises 50, so the drift is customer/host-visible.
6. **Footer "status" link** (§Landing page wireframe) — landing-page.md cut the status page (DEFERRED, Conflicts #4). Remove from the wireframe footer.
7. Minor: the instance-detail fingerprint block consumes a field that does not exist yet (Dashboard G2). UX lists it as a dependency, but the wireframe shows it unconditionally while dashboard.md hides the section behind a build flag — align on the flagged behavior so launch without G2 doesn't ship an empty box.

No contradictions with PROJECT_STATE (no stop/start UI, one shape per class, honesty copy printed, justified endpoint asks only).

---

## 3. Landing Page Team — landing-page.md
**Verdict: APPROVE WITH CHANGES**

The honesty engineering here is the best in the set: a banned-claims table that is binding on future edits, a grep gate in the launch checklist, verbatim-only rules for locked copy, and an earnings section that explicitly refuses to fabricate projected host income. FAQ 1–3 and the trust box are exactly the locked posture — no confidentiality theater, no durability language, no SLA. The launch checklist correctly gates every number on founder sign-off and the shape-conflict resolution.

Findings:

1. **One word overpromises: "credited automatically"** (§FAQ 7: "Unreachable hours are credited automatically"). Billing automation is locked OUT of V1; credits are computed manually by the founder (and per PM finding #5, the data source for them isn't even specced yet). "Automatically" is precisely the kind of claim the team's own honesty table exists to catch. Change to "Unreachable hours are credited on your weekly statement." Also re-check the homepage pricing card's "billed for hours your instance is reachable. Unreachable hours are credited." — acceptable as a promise, but it commits the manual process to reachability-based crediting; confirm PM/Ops can actually produce it (cross-cutting #2).
2. **Nav claim is inaccurate** (§Site map): "Nav (matches UX wireframe): NodeHive · Pricing · Docs · Hosts · [Sign in]" — the UX wireframe nav has no "Hosts" entry. Adding Hosts is correct (the recruiting page needs discovery); fix the "matches UX" attribution and have UX add it, so the two wireframes don't diverge silently.
3. **`/docs` ownership row contradicts docs-lead.md** (§Site map): owner listed as "Storage/Networking/UX," but docs-lead.md owns D1/D2/D3/D5/D6 (quickstart, SSH, lifecycle, API ref, FAQ) and mirrors Storage's durability page. Update the row to "Docs Lead (+ owning roles per doc tree)."
4. Minor: hero terminal hostname (`ubuntu@nh-3f2a91c4`) differs from the UX wireframe it claims to adopt (`ubuntu@train-01`). Trivial, but the verbatim-adoption claim should be accurate — pick one.
5. Confirmed good handling (no action): pricing/payout gated on checklist #1 (external blocker); shape numbers gated on checklist #2; single-class launch followed with the 3090 card explicitly DEFERRED; status page cut and flagged to UX; hello@nodehive.io ruled as the single address with PM amendment requested. Recruiting RTX 3090 hosts while only the 4090 class sells is intentional per PM's fast-follow note — acceptable, but the founder should sequence 3090 acceptances accordingly.

No contradictions with PROJECT_STATE. Interruption semantics printed on the pricing page verbatim (locked requirement met).

---

## 4. Dashboard Team — dashboard.md
**Verdict: APPROVE WITH CHANGES**

The most valuable reconciliation document in the wave. Every displayed value is traced to an endpoint+field; everything the API doesn't return is an explicit API-GAP (G1–G7) rather than silent invention; G5 (earnings) and G6 (admin instance list) are correctly *accepted* rather than turned into scope; G7 dissolves the three-name availability mess; the uptime→created-age substitution (C4) and the dropped token prefix are honest, flagged deviations. The host "dashboard" scoping decision (founder-facing admin surface honoring PM's self-serve deferral, with self-serve as a documented seam) is the right reading of the charter — Program Manager should confirm it as requested (C5).

Findings:

1. **Acceptance test 3 math is wrong** (§Customer acceptance test cases): "badge flips UNREACHABLE within 75 s (60 s heartbeat threshold + 60 s poll)." Worst case is ~120 s (host dies just after a heartbeat: up to 60 s to OFFLINE, plus up to 60 s to the next dashboard poll). As written this test will fail intermittently. Change the bound to 120 s or tighten the RUNNING poll.
2. **Test case 7 contradicts the deferral list**: "Force reboot … success toast," while §DEFERRED cuts the toast system ("inline banners suffice; one async pattern only"). Use an inline confirmation banner in the test case.
3. **`instance_type` sent always on `POST /v1/instances`** (S4) needs explicit PM ratification — PM's cut-list rationale claims the single-class launch removes the class param from the create API entirely. Dashboard's choice is the more forward-compatible one and should win, but it currently contradicts the PM document of record (folded into the class-selection ruling, cross-cutting #4).
4. **G2 (fingerprints) is launch-significant, not just a gap** — quickstart D1 step 5, doc D2, UX's connect block, and security checklist #17 all depend on it. The build-flag mitigation is right; recommend the consolidated gaps list mark G2 as "must land before first paying customer or all dependent copy changes," not merely "flagged."
5. Minor: S2 fetches `GET /v1/instance-types` "once per page load" for the CLASS column — fine at V1 scale; note it as the cache rule so the API-GAP list stays the single source.

No contradictions with PROJECT_STATE: screens map to the locked 7-endpoint surface plus justified additions; no billing UI; no stop/start; events table correctly left unexposed.

---

## 5. Documentation Lead — docs-lead.md
**Verdict: APPROVE**

A complete documentation system, not an essay: 20 documents with zone, owner, source-of-truth, and audience; a binding mirror-don't-rewrite rule; a same-PR sync rule for the API reference; a CI grep enforcing the forbidden-words honesty floor; internal docs isolated by repo construction rather than by flag. Conflict handling is exemplary — all four of its flagged conflicts (availability-endpoint naming, enrollment-token TTL/prefix, uplink floor, shape table) pick the owning role's value and route the fix to the right document, and D1/D7 carry an explicit `<!-- BLOCKED: shape table -->` marker rather than printing unratified numbers.

Findings (advisory, none gating approval):

1. **Quickstart step 5 / D2 depend on Dashboard G2** (fingerprint surfacing on `GET /v1/instances/:id`). If G2 doesn't land by launch, "compare the fingerprint with the one on your dashboard" documents a UI that's behind a build flag. Add a `<!-- BLOCKED: G2 -->` marker mirroring the shape-table treatment.
2. **Forbidden-words grep will false-positive on legitimate negations** outside the durability page: D1 step 7 / D3 will need "no backups / not backed up" phrasing, and the locked disclosure copy contains "Instance disks are NOT backed up." The rule as written ("must return only the durability page's explicit negations") needs an allowlist mechanism (e.g., a `<!-- honesty-negation -->` marker) or it will be disabled the first week.
3. Minor ownership echo: D7 row says "Landing role publishes" while landing-page.md's site map owns `/pricing` jointly with PM — consistent in spirit; also flag landing's `/docs` owner row back to them (see Landing finding #3) since docs-lead owns most of that tree.
4. The 72 h enrollment TTL and `nh_enroll_` prefix decisions (Conflicts #2) are correct (Security owns token lifecycle) — ensure the UX wizard fix actually lands; D9/D13 print these values for hosts and founder.

No contradictions with PROJECT_STATE. The API reference's customer-surface-only scope (agent/admin endpoints internal) is the right honesty-compatible cut and needs only the PM ratification it already requests.

---

## Cross-cutting risks

1. **Billing-promise vs billing-data gap (highest product risk).** Four surfaces promise reachability-based billing/credits (UX UNREACHABLE tooltip and banner, landing pricing card, FAQ 2/7, dashboard banner copy: "you are not billed for unreachable hours"), but PM's manual invoicing seam derives usage from instance start/stop timestamps only — which cannot compute unreachable hours — and the events/heartbeat history has no specced founder-readable extraction. Either Ops/PM define the manual credit procedure (psql query over heartbeat gaps) or all credit copy must soften to "credited on request." Landing's "credited automatically" is the worst instance and must change regardless.
2. **Shape-numbers conflict has no arbiter engaged.** Three documents block on PM resolving 8 vCPU/32 GB/200 GB vs vm-infra's 28/48/500, and the PM document doesn't acknowledge the conflict. Everything customer-visible that prints a spec (pricing card, disclosure copy, docs D1/D7, hosts page) is gated. Single highest-leverage ruling the Program Manager can force this week. (Dashboard screens are immune by rendering the API verbatim — good pattern.)
3. **Reboot ruling not yet in the API of record.** All five frontend/product documents ship Force-reboot against `POST /v1/instances/:id/reboot`, which control-plane.md and host-agent.md still mark DEFERRED. The dashboard's build-flag is the only mitigation. Until the Coordinator amends both backend specs, the wave-2 build will integrate against an endpoint that formally doesn't exist.
4. **Availability endpoint needs one formal ruling.** Dashboard G7 + Docs Conflicts #1 converged on `GET /v1/instance-types` (+ `instance_type` on POST); PM and UX documents still carry `/v1/capacity` and `/v1/classes`. Without a ruling, three teams will build three names for one read. Also resolve whether the endpoint is authenticated (PM implies public, control plane presumably session-scoped).
5. **Auth ruling is converged but unratified.** Substance is settled (email+password, no verification, founder-manual reset); UX's stale conflict flag is the only remaining artifact. One Coordinator line closes wave-1 conflict #1 permanently — leaving it open invites re-litigation in wave 2.
6. **Verbatim-copy drift is already happening.** Five documents lift each other's copy "verbatim," and the set already contains four drifts: token TTL 24 h vs 72 h, prefix `nhe_` vs `nh_enroll_`, uplink 25 vs 50 Mbps, support@ vs hello@. Docs-lead's `<!-- source: file#section -->` convention + CI grep is the right machinery — extend it beyond docs/ to the dashboard and UX copy tables, or designate docs-lead as the copy registry of record.
7. **Pricing sign-off is the external long pole.** $0.60/hr, 65% split, and the derived $0.39/billed-hour gate the pricing page, hosts page, host agreement, earnings panel copy, and create-button labels. Correctly flagged everywhere as a founder blocker, not a design conflict — but UX's unsourced $0.35 3090 price must be purged so sign-off covers a closed set of numbers.
8. **Fingerprint surfacing (G2) is a silent launch dependency.** Security checklist #17, networking's MITM mitigation, dashboard S3, UX connect block, quickstart step 5, and doc D2 all assume `host_key_fingerprints` lands on `GET /v1/instances/:id`. It is "flagged" in four places but owned for delivery in none. Assign it explicitly in wave 2 or pre-write the degraded copy.

## Summary verdict table

| Deliverable | Verdict |
|---|---|
| product-manager.md | approve-with-changes |
| ux-designer.md | approve-with-changes |
| landing-page.md | approve-with-changes |
| dashboard.md | approve-with-changes |
| docs-lead.md | approve |
