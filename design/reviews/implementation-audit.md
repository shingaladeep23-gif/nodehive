# NodeHive V1 — Implementation Plan Audit (pre-build)

Reviewer: Code Review Lead. Date: 2026-06-10.
Inputs: `design/IMPLEMENTATION_PLAN.md` (45 tasks, M0–M4), `design/UNIFIED_DESIGN.md` (binding).
Verdict: **APPROVE WITH CHANGES.** The plan is unusually disciplined — exit tests per task,
an explicit critical path, lane-safe parallelization rules. None of the findings below
require re-planning a milestone. They require splitting five iceberg tasks, fixing eight
dependency/ordering defects (one of which — T41 missing T34 — would stall host #1 onboarding
on the calendar-critical launch path), and adding five missing work items the unified design
or the plan's own Definition of Done demands but no task owns.

---

## 1. Complexity icebergs (tasks hiding multi-day work) — with splits

**T29 — CREATE_VM pipeline. The largest iceberg in the plan.** The task line reads as "11
steps," but the exit test is the real scope: *"injected failure at each step leaves zero
residue (no domain, dir, rule, reservation)."* That is 11 distinct failure injections, each
requiring a verified full-DELETE-body cleanup, plus building the libvirt integration-test
harness the exit test presupposes ("on any libvirt box"). The happy path is 2–3 days; the
failure/cleanup matrix and harness are another 3–5. Split:
- **T29a** — pipeline happy path (steps 1–11) + the libvirt non-GPU test rig itself.
- **T29b** — failure-cleanup contract: per-step injection, zero-residue assertions,
  error+step+stderr-tail reporting. T29b is what M3's `pkill -9 nodehived` demo actually
  exercises; giving it its own exit row prevents it being rushed as "tests for T29."

**T31 — netshim + reconciler + wgwatch.** Three modules with three different risk profiles
in one row. The reconciler carries the **R1 mass-orphan cap** — the unified design calls it
"the single technical backstop against a stale DB restore mass-deleting customer VMs"
(§2.3). Burying the most safety-critical code in V1 as one clause of a three-module task is
how it gets a shallow review. Split:
- **T31a** netshim (atomic `nft -f` rebuild, PORT_CONFLICT, 5-min audit incl. `nodehive_base`
  assertion / F-HA-2).
- **T31b** reconciler (R1 cap, journal-timestamp guard, vm-shut-off/vm-missing drift) —
  reviewed against §2.3 and §3.5 step 4 specifically; its seeded-state tests are the exit.
- **T31c** wgwatch (small; can ride with T31a).

**T08 — Auth + account surface.** Eight features sharing one row: signup + verification
email (SES seam), sessions w/ password-change invalidation, argon2id, API keys, SSH keys w/
cap + H8 regex, rate limiting, log redaction, quota. This is 4–6 days and sits on the
critical path (T08→T09). Split: **T08a** accounts/sessions/verification (unblocks T09's
auth'd endpoints immediately), **T08b** API keys + SSH keys + rate limit + redaction
(can land in parallel with early T09 work).

**T12 — Sweepers + alerter.** Two subsystems: six sweeper behaviors with clock-skew fixture
tests, plus a seven-trigger alerter with SES delivery and the R-36 dead-man ping. The
alerter's output is itself a dependency of T15's alert-path test. Split **T12a sweepers /
T12b alerter** so a slow alerter (email plumbing always is) doesn't hold the sweeper rows
that T11/T09 correctness depends on.

**T19 — Customer dashboard.** Six screens (auth trio, list, detail with five sub-features,
create form with live availability + disclosure gating, keys, tokens). Split into auth
screens vs. instance screens; the instance-detail screen alone (SSH command, copy button,
flagged fingerprint block, flagged reboot, typed-confirm delete) is a day or two.

**T40 — Host Go-Live Gate package.** "Scripted J09 + J01 + J05 + J08 + J10" hides that J09
includes in-guest H4/H5/H6 isolation probes and GPU-reset ×3 automation; the 24 h burn-in
script (AC loop + gpu_burn + hourly SSH probe) is its own tool. Split: **T40a** journey
scripting, **T40b** burn-in tooling, **T40c** chaos-subset + security-row checklist
assembly. T40 gates the entire calendar-blocked M4 chain — discovering in week 5 that it's
a week of work is the worst possible time.

**T17 — Docs scaffold.** Labeled "scaffold," but the exit test ("D5 endpoints diff clean
against T01's tables") forces D5 to be real, complete API reference content, and D1–D6 must
be walkable by T45. Split scaffold/infra from D1–D6 content authoring so the content work is
visible on the M1 board rather than discovered at T45.

(T10 is correctly flagged by the plan itself as highest-leverage; it is large but should NOT
be split — its value is freezing one coherent wire surface in one PR. Staff it accordingly.)

---

## 2. Technical-debt risks that bite within V1

**TD-1 — Signup verification email is never integration-tested before launch.** T08 builds
it against an "SES seam"; T26 obtains SES production access but its forced tests cover
*alert* email only. The first end-to-end exercise of real signup mail is implicitly T45's
quickstart walk — launch day. Email verification gates first-SSH-key and first-instance
(R-01), so a deliverability/domain-verification failure blocks AC-14 (signup-to-SSH ≤10 min)
at the gate. Fix: add a staging signup-verification-email row to T24's smoke suite or T26's
forced tests.

**TD-2 — Exit tests that can't pass at the declared dependencies will be quietly faked.**
T14 (deps: T05 only) has exit "mockhived drives a local monolith REQUESTED→RUNNING" — that
needs T10/T11. T19 (deps: T05 only) has exit "screens render against the local monolith"
(needs T08/T09) and cites T18's grep. Either stage the exit tests (T14: "conforms to frozen
field tables" now, RUNNING proof folded into T15) or declare the real deps. As written,
lanes B/D will either stall silently or mark tasks done on weaker evidence than the row
claims.

**TD-3 — Per-host port cursor has no storage.** §6 `hosts` has no cursor column and §2.1
says "(last allocated port)+1". Deriving it from instance rows (which persist ports after
teardown) vs. adding a column is a real design decision — and the plan's own preamble says
it "adds NO design decisions." Resolve in T01/T07 explicitly, or T11's implementer invents
schema under deadline.

**TD-4 — D17 restore runbook (T25) is written before the journal format exists (T28).**
The restore order is load-bearing and depends on the agent journal's "published stable file
format" (R-35). T25 lists no T28 dependency. T39's CP-8 game-day will eventually catch
drift, but that's M3 — add T28 to T25's deps (or mark D17 draft-until-T28) so the runbook is
written against the real format once, not twice.

**TD-5 — T07 lands every table before any consumer exists, under an additive-only
migration rule.** Each schema misjudgment discovered in T08–T13 becomes a permanent
expand/contract migration in the V1 history. Acceptable cost, but consciously: consider
landing `accounts/sessions/email_verifications/api_keys/ssh_keys` with T08 and the
host/instance/command tables with T09–T10, keeping the constraint-proof exit tests.

---

## 3. Ordering errors

**O-1 (blocking, calendar-critical) — T41 is missing dependency T34.** Host #1's enrollment
runs imagesync before register (§3.4 step 5), and T41's exit test requires `images_ok`
populated — impossible unless the golden image is published to R2 (T34). T41 lists
`T13, T22, T24, T33, B2`. Since T41 is the entry to the B2-calendar-blocked launch chain,
a late T34 silently slips launch. Add T34.

**O-2 — T21 is missing T13 and T14.** Its exit measures the UNREACHABLE flip (≤120 s),
which is T13's `host_reachable` derivation, exercised "vs monolith+mockhived" (T14). T20 is
likewise missing T14 ("health panel renders mockhived heartbeat data").

**O-3 — T18 (forbidden-words CI) is sequenced after the copy it polices.** T18 deps on
T16/T17, so the landing site and docs are written before the grep exists, then retrofitted.
Stand up the grep skeleton + registry seed right after T06 (it needs only the banned-claims
table, which is frozen at T05); extend coverage as surfaces land. Cheap reorder, removes a
whole class of late rework. (T19's exit already assumes the grep exists.)

**O-4 — B3 (FX705DD IOMMU/ACS verification) is deferred to T35, weeks 4–6.** It is a
zero-dependency founder task: boot a live USB, inspect IOMMU groups — an afternoon in week 1.
The plan correctly notes B3 gates only TE-1's GPU rows, but its *outcome* shapes M3 planning
(non-passthrough fallback, what TE-2 must additionally prove). Do it during M0 alongside B4.

**O-5 — Internal contradiction on T33's position.** §3's critical path draws
`T29 ─► T33` serial; §4 Lane E says "T33 (parallel to T29 after T28)," matching the task
table (T33 deps: T28). The §3 chain overstates the serial path by one task — fix the diagram
so nobody serializes installer work behind the CREATE pipeline.

**O-6 — TE-1 gateway identity is ambiguous.** T35 appends the laptop's peer to "the **test
gateway**," but the M3 demo and T36 exit test both use `gw.nodehive.io` — the production
gateway (T22). §2.11 separately defines staging as CP+gateway co-resident on one CX22. Name
which gateway TE-1 rides; if it's the prod gateway, say so and accept TE-1 fixtures touching
prod config (repo-first makes that auditable); if staging's, T36's exit-test hostname is
wrong.

---

## 4. Missing tasks (required by UNIFIED_DESIGN or the plan's own DoD)

**M-1 — Runbook completion (D11–D20) has no task number.** §4's M3 notes mention "D12–D20
runbook completion (docs agent)" as parallel filler, but no task, owner, exit test, or
dependency exists — while DoD #7/#9/#10 and UNIFIED_DESIGN §7 require onboarding,
offboarding, incident, image release, restore, and credit-SQL runbooks, several of which are
*executed* by T41/T42/T44/T45. Add a numbered M3 task: each runbook walked once against
staging/TE-1, including the account-disable/abuse-kill procedure (`disabled_at` exists in §6
and risk #19 invokes "founder kill" — no procedure is tasked anywhere).

**M-2 — The founder credit SQL (R-25) is never written or executed.** T01 amends the *doc*
that says it ships in the ops runbook; DoD #7 requires it shipped. No task authors the query
or proves it against the real `events`/heartbeat schema (per-host unreachable windows ∩
instance lifetimes is a genuinely fiddly query). It bites at the first weekly statement —
inside V1. Fold into M-1 with an exit test: query run against TE-1 data containing a forced
unreachable window, output verified by hand.

**M-3 — Password reset (D7-V1 / F-CP-3 floor) has no task.** The design defines a
founder-manual reset with an identity floor (reply from the verified address, reset
delivered only there). It's manual, but it still needs a mechanism (founder SQL or admin
action) plus a runbook entry, and D7-V1 is a recorded ruling line. Currently the first
locked-out customer becomes an improvised procedure.

**M-4 — Host Agreement text is neither a task nor a blocker.** §3.4's acceptance email
includes the Host Agreement, and risk #19 requires the abuse residual "stated in the Host
Agreement in plain words." B5 covers only ToS/AUP. T41 cannot send the acceptance email
without it. Add it to B5's scope (or a B9) and cite it from T41.

**M-5 — The agent preflight module is unassigned.** §2.3 lists `preflight` as a module;
§3.4 runs it before register; `preflight_errors[]` rides every heartbeat, triggers R3
founder email (T12), renders in T20's panel, and T41's exit demands "clean preflight" — yet
T28's skeleton enumerates config/enroller/heartbeater/poller/executor/resultq/journal and
omits preflight, and no other task claims it. Add it to T28's scope line and exit test
explicitly.

---

## 5. Tasks (or sub-scopes) to DELETE as over-scoped

**D-1 — T17: cut "D11–D20 internal runbook stubs indexed" from the public docs site.**
docs.nodehive.io is public; D9 is deliberately unindexed, yet T17 *indexes* stubs for
internal incident/restore/credit-SQL runbooks. The unified design (§2.9, §7) requires the
runbooks to exist — nowhere does it put internal ops material on the public site, and doing
so leaks operational detail (and later, the credit SQL and restore order). Runbooks live in
the repo (`/ops`); delete the public stubs from T17. (Pairs with M-1, which gives them a
real home.)

**D-2 — T45: remove "first paying customer onboarded" as an exit test.** It is DoD #11 and
a milestone outcome — not falsifiable engineering work, and not under the team's control.
Keeping it as a task exit test means T45 (and thus "the plan") can be indefinitely "not
done" with zero remaining work. T45's exit should end at: site published with signed-off
numbers, quickstart walked and recorded. First-customer stays in §5 where it belongs.

**D-3 (trim, not delete) — T40's "dry-run of the full gate on TE-1."** With GPU rows marked
pending, a *full* end-to-end execution on TE-1 (including a 24 h burn-in variant on a
laptop) buys little beyond what T36–T39 already proved on the same box. Trim the exit to:
gate script executes end-to-end in check mode with every non-GPU row green — keeping the
de-risk, dropping the duplicate wall-clock.

No whole task is gratuitous: T22–T26, T37–T39, and T44 all trace to R-32/R-36 rulings or
DoD lines, and the plan's OUT-list discipline held (no status page, pagination, OpenAPI, or
other locked-out scope leaked into any task).

---

## 6. Required changes, ranked

1. Add T34 to T41's dependencies (O-1) — protects the launch calendar.
2. Split T29 and T31 (icebergs #1–#2); R1 reconciler gets its own reviewed task.
3. Add the M-1 runbook task with M-2 credit SQL and M-3 password reset folded in;
   add Host Agreement to B5 (M-4); assign preflight to T28 (M-5).
4. Fix exit-test/dependency mismatches: T14, T19, T20, T21 (TD-2, O-2).
5. Add a real-SES signup-email row to T24/T26 (TD-1).
6. Move T18's grep skeleton to right after T06 (O-3); pull B3 verification into M0 (O-4).
7. Split T08, T12, T19, T40, T17 (remaining icebergs).
8. Resolve port-cursor storage in T01/T07 (TD-3); add T28 dep to T25's D17 (TD-4).
9. Apply D-1 and D-2 deletions; trim D-3; fix the §3/§4 T33 contradiction (O-5) and the
   TE-1 gateway naming (O-6).

Items 1–5 are blocking for plan sign-off; 6–9 are strongly recommended before M1 starts.
