# Landing Page Team — Code Plan (T16–T18, T45 publish slice)

Status: execution plan against the FROZEN architecture. Sources: UNIFIED_DESIGN §2.9 (lines 381–396), IMPLEMENTATION_PLAN T16/T17/T18 (+§3 critical path, §4 Lanes B/C), EXECUTION_CONTEXT audit corrections 6–7, PM_DECISIONS R-04/R-05/R-25/R-26/R-28/R-39, deliverables/landing-page.md (copy of record — already written; this plan builds, it does not re-author copy).

Directories owned: `/site` `/docs`. Stack locks honored: marketing = static on Cloudflare Pages; docs = MkDocs Material; no SPA framework. Implementation discretion exercised (not architecture): the marketing site is zero-build hand-authored HTML/CSS — no generator, no JS dependency — so Cloudflare Pages needs no build command and the banned-claims grep runs over source = output.

## 1. File tree

```
/site
  index.html              homepage: hero nh-<short8> terminal, 3 features, how-it-works,
                          pricing summary, trust box (verbatim), FAQ ×8   [§2.9, landing-page.md]
  pricing/index.html      R-05 shape card (28 vCPU/48 GB/500 GB), $0.60 gated marker,
                          PM interruption block verbatim, trust box        [R-04, R-05]
  hosts/index.html        recruiting pitch, requirements table (50 Mbps, disk formula),
                          65%/$0.39 earnings framing — gated               [R-26, R-04]
  terms/index.html        ToS/AUP stub, B5-gated                           [T16 row]
  assets/site.css         single stylesheet; terminal styling included
  assets/favicon.svg      favicon
  _headers                CF Pages headers: HSTS, nosniff, frame-deny, static-safe CSP
  robots.txt              allow all (marketing is indexable)
  sitemap.xml             /, /pricing, /hosts, /terms
  GATES.md                B1/B5 publish-gate ledger (OPEN/CLEARED rows)
  tools/check-gates.sh    blocks production deploy while any gate is OPEN
  tools/check-links.sh    internal + external link resolution (launch checklist #10)

/docs
  mkdocs.yml              Material theme, site_url docs.nodehive.io, nav = D1–D6 only
  requirements.txt        mkdocs-material, pinned
  docs/index.md           docs landing
  docs/quickstart.md      D1 — zero to SSH; prints rtx4090.1x + R-05 shape  [§2.9]
  docs/ssh.md             D2 — fingerprints (R-28 field), keepalive, host-key-changed
  docs/lifecycle.md       D3 — states/badges/force-reboot/delete semantics (§4.1 rows)
  docs/durability.md      D4 — storage.md canonical statement, verbatim
  docs/api.md             D5 — customer /v1 ONLY (R-39); "matches spec rev" line
  docs/faq.md             D6 — FAQ/troubleshooting
  docs/host/runbook.md    D9 — host runbook; unindexed, reachable by direct URL only
  docs/_held/ssh-degraded.md  pre-written degraded fingerprint copy, UNPUBLISHED  [R-28 slip case]
  hooks/unindex.py        mkdocs hook: D9 out of sitemap, noindex meta, fail-if-in-nav
  registry/copy-registry.md  locked-copy registry of record: every locked block + source cite
  registry/banned.txt     banned-claims patterns (id<TAB>regex, # comments)
  registry/allowlist.txt  declared copy-ok ids (one per line, # rationale)
  registry/check-copy.sh  THE forbidden-words scanner (T18) — all public surfaces
  registry/testdata/      seeded violations + allowlisted-negation fixtures (CI self-test)
```

CI job snippets (site-build, docs-build, copy-grep) are authored by us and submitted by PR to Infrastructure, who owns `.github/` (EXECUTION_CONTEXT shared-surface rules). Per audit correction 6, D11–D20 internal runbooks live in `/ops` ONLY — nothing in `/docs` references or indexes them; D11 (`ops/README.md`) is their index, in Infrastructure's directory.

## 2. Module specs

**Copy scanner — `/docs/registry/check-copy.sh`** (implements §2.9 "banned-claims table enforced by CI grep" + R-26 allowlist/marker; T18).
CLI contract:
```
check-copy.sh [--banned FILE] [--allowlist FILE] [--format ci|plain] PATH...
  exit 0 = clean · 1 = violations found · 2 = config/usage error
  violation line: <file>:<line>:<pattern-id>:<matched-text>
```
Invariants: (a) scans text files under the given paths (`/site /docs /dashboard` in CI) — read-only over `/dashboard`, no per-surface exemptions; (b) a match is suppressed ONLY if the literal token `copy-ok:<id>` appears on the matching line or the immediately preceding line AND `<id>` is declared in `allowlist.txt` — an unknown id is itself a violation; (c) binary files skipped by MIME sniff; (d) no auto-fix, ever. Seed pattern set (Docs Lead extends; ids stable): `automatically` (R-25), `uptime` (R-27), `3090` and `\$0\.35` (R-04), `backed.up|durable|snapshot|recoverable|encrypted at rest` (storage floor — durability page's explicit negations carry markers), `instant`, `unlimited (bandwidth|traffic)`, `SLA|[0-9]{2}(\.[0-9]+)?% (uptime|availability)`, `datacenter|enterprise.grade|tier.(1|2|3|III|IV)`, `zero.logs|never log`, `TEE|confidential computing|attestation`, `as (private|secure) as (AWS|GCP)`.

**Registry — `/docs/registry/copy-registry.md`** (R-26: Docs Lead = copy registry of record). Each locked block (trust box, interruption semantics, disclosure, durability statement) recorded once with its design-source citation; every consuming surface embeds the block wrapped in `<!-- source: <file>#<section> -->` … `<!-- /source -->`. Invariant: a CI check hashes each wrapped block and compares to the registry copy — any byte drift fails (launch checklist #3/#5/#6 mechanized).

**Publish gate — `/site/tools/check-gates.sh`** (implements T16 "publish-gated B1/B5").
```
check-gates.sh --env production|preview     exit 1 if --env production and any GATES.md row is OPEN
```
`GATES.md` format: `| B1 pricing sign-off | OPEN |`, `| B5 ToS/AUP | OPEN |`. Gated numbers in HTML carry `<!-- gated: B1 -->` adjacent markers so the gate-to-copy mapping is greppable. Preview deploys always pass — building is not gated, publishing is (R-04 rationale).

**Docs unindexing — `/docs/hooks/unindex.py`** (implements T17 exit "D9 unreachable from nav/sitemap"; R-39 host-runbook-behind-acceptance-email-link).
```
def on_post_build(config) -> None   # remove host/runbook/* from sitemap.xml;
                                    # assert robots-noindex meta present; raise if D9 in nav
```
Build fails loudly rather than silently publishing an indexed D9.

**D5 sync check — part of docs CI job** (implements T17 exit "D5 endpoints diff clean against T01's tables"; R-39 same-PR docs-sync). `api.md` annotates each documented endpoint with `<!-- endpoint: METHOD /v1/path -->`; the check extracts that list and diffs it against the frozen customer-/v1 endpoint table (T01-amended control-plane tables; conventions — error envelope, UUIDv7 ids, UTC ISO-8601 — cited from UNIFIED_DESIGN §2.1, never restated locally). `api.md` carries a `matches control-plane spec rev <rev>` line; a rev mismatch with the frozen tables fails the job. Invariant: ONLY customer /v1 appears — any `/agent/*` or `/v1/admin/*` path in `api.md` is a hard failure (R-39).

**Site pages** (implement §2.9 + landing-page.md copy verbatim). Invariants: nav is exactly `NodeHive · Pricing · Docs · Hosts · [Sign in]` — status link CUT (R-26); hero hostname uses the real `nh-<short8>` form; single contact `hello@nodehive.io`; pricing card prints the gpu.c1-derived R-05 shape and the name `rtx4090.1x` semantics where a type is named; no 3090 number anywhere (R-04); credit copy says "credited on your weekly statement" (R-25). Error handling: none at runtime (static); all enforcement is build-time CI.

## 3. Interfaces

**Exposed:**
- `nodehive.io` static pages and `docs.nodehive.io` MkDocs site (public; §2.9).
- Copy-registry contract: `banned.txt` / `allowlist.txt` formats, `copy-ok:<id>` marker convention, and `check-copy.sh` CLI — consumed by CI (Infrastructure wires the job) and applied to ALL public surfaces including `/dashboard` strings (R-26). Frontend adds markers/allowlist entries via PR with us as reviewer; arbitration = Docs Lead as registry of record (R-26).
- D9 direct URL for the host acceptance email (consumed by founder onboarding runbook D13 in `/ops`; R-39).
- Docs-sync PR-checklist line for the repo PR template (text from us, `.github` PR via Infrastructure; R-39 binding rule).

**Consumed:**
- Backend: frozen customer-/v1 endpoint/error tables (T01/T05 output) for D5; §4.1 state rows for D3; `host_key_fingerprints` on `GET /v1/instances/:id` (R-28) for D2 copy; §2.1 conventions for envelope/ids/timestamps. Per EXECUTION_CONTEXT, any `/contracts/wire-v1.md` change pays the same-PR tax that includes D5 — we are a mandatory reviewer on that PR class.
- Frontend: exact sign-in/sign-up URLs on `api.nodehive.io` (nav CTA targets); location/format of dashboard user-facing strings so the scanner covers them.
- Infrastructure: Cloudflare Pages projects + DNS for `nodehive.io` / `docs.nodehive.io` (T23, B4); CI YAML wiring of our three job snippets (T06/T24).
- Frozen design docs (read-only sources, lifted verbatim): security.md trust box, PM interruption block, storage durability statement, vm-infra host-qualification table.

## 4. Test plan

| Test | Type | Proves | Maps to |
|---|---|---|---|
| grep-seeded-violations | unit (CI self-test) | "automatically credited", "uptime", a 3090 price in `testdata/` each → exit 1 | T18 exit test |
| grep-allowlist-pass | unit | "NOT backed up" with `copy-ok:durability-negation` → exit 0; unknown id → exit 1 | T18 exit test, R-26 |
| grep-dashboard-surface | integration | seeded violation in a `/dashboard` template fails CI | R-26 "ALL public surfaces" |
| banned-claims-site | unit | zero hits over `/site` + `/docs` real content | T16 exit "zero banned-claims grep hits" |
| no-3090-anywhere | unit | `3090`/`$0.35` absent from both sites | T16 exit, R-04 |
| verbatim-lock-diff | unit | trust box + interruption block byte-identical to registry | launch checklist #3/#5/#6, R-26 |
| nav-contract | unit | nav string exact, no status link, hero matches `nh-[0-9a-f]{8}` | R-26, §2.9 |
| gate-block | unit | `check-gates.sh --env production` fails while B1 or B5 OPEN; preview passes | T16 "publish-gated" |
| site-preview-build | integration | site deploys to CF Pages preview | T16 exit "builds on Cloudflare Pages preview" |
| link-resolve | integration | signup, /docs/durability, host form, mailto all resolve | launch checklist #10 |
| docs-strict-build | unit | `mkdocs build --strict` clean | T17 exit "site builds" |
| d5-diff-clean | integration | endpoint extract == frozen /v1 tables; no agent/admin paths | T17 exit, R-39 |
| d9-unindexed | unit | D9 absent from nav + sitemap; noindex meta present; direct URL 200 | T17 exit "D9 unreachable from nav/sitemap" |
| quickstart-walk | e2e (M4, manual-scripted) | D1–D6 + D9 hold against a real instance | T45 exit test |

## 5. Task board (owner = Landing Page Team)

| Task | Scope + acceptance criteria | Sprint-1 | Deps |
|---|---|---|---|
| **T18a** (audit correction 7 split) | Grep skeleton: `check-copy.sh`, seed `banned.txt`/`allowlist.txt`, `testdata/`, CI job snippet submitted to Infrastructure. AC: T18 exit test passes on fixtures in CI before any real copy exists. | **YES** — stands up immediately after T06 (S1.1) | T06; Infrastructure merges the job |
| **T18b** | Registry of record populated; scanner coverage extended to `/site`, `/docs`, `/dashboard` strings; verbatim-lock-diff live. AC: full T18 exit test on real surfaces; Frontend marker workflow documented. | No | T18a, T16, T17; Frontend (T19 strings exist) |
| **T16** | All four `/site` pages from landing-page.md copy amended per R-04/R-05/R-25/R-26; gates ledger + scripts; CF preview deploy. AC: T16 exit test (preview builds, zero grep hits, no 3090). | No — Lane B starts right after T05, may run during Sprint-1 days, not a Sprint-1 exit item | T05; T23/B4 for the real Pages project (local build until then) |
| **T17** | MkDocs scaffold; D1–D6 authored from frozen tables; D9 unindexed; `_held` degraded R-28 variant stored; docs-sync rule wired into PR template; internal runbooks EXCLUDED per audit correction 6. AC: T17 exit test. | No — Lane C, same timing note as T16 | T05; T23/B4 for docs DNS; Infrastructure for PR-template change |
| **T45** (publish slice) | Un-gate and publish site + docs after B1/B5; quickstart walked against a real instance; first customer onboarding support. AC: T45 exit test. | No (M4) | T16, T17, T18b, T44, B1, B5 |

## 6. Parallel-safety

**Zero coordination (start now):** all `/site` page construction (copy is already written and ruled); `/docs` scaffold and D1–D4/D6/D9 drafting (sources are frozen design docs); the entire registry toolchain T18a (fixtures only — by design it predates real copy); D5 drafting from the frozen T01/T05 tables.
**Waits on another team:** CI wiring and PR-template line (Infrastructure owns `.github`); Pages projects + DNS (Infrastructure T23, founder B4); dashboard-string coverage (Frontend T19 must exist); nav sign-in URL (Frontend); D5 *rev pinning* against the implemented surface (Backend, ongoing same-PR rule); production publish (founder B1/B5).
Nothing of ours sits on the §3 critical path; our only inbound edge to other lanes is the CI grep, which is intentionally early (T18a) so it never blocks late.

## 7. Blockers

- **B4 (founder accounts):** no Cloudflare account → no Pages projects/DNS. Local builds and CI checks proceed; preview-deploy AC for T16 is blocked until B4 clears.
- **Infrastructure CI merge latency:** T18a's acceptance is "fails CI" — it cannot complete until Infrastructure merges our job snippet into the T06 pipeline. Need that PR reviewed within Sprint-1.
- **B1/B5:** publish-only gates (known, external); building is unblocked.

## 8. Questions (for CTO ruling)

1. **T45 ownership.** IMPLEMENTATION_PLAN marks T45 comp=web; the ownership map assigns Landing only T16–T18. We have planned the publish slice as ours (it publishes our surfaces). Confirm or reassign.
2. **D11–D20 stub authorship.** Audit corrections 4+6: owned "Infrastructure/docs", located `/ops` only. Confirm the split: Infrastructure authors in `/ops` with us as reviewer (our preference — preserves one-team-per-directory), or we author via PR to `/ops`.
3. **/terms stub pre-B5 content.** May the stub carry Security must-say items 1–8 with an explicit "full terms pending" marker before B5 lands, or must `/terms` stay an empty gated placeholder? Security checklist #18 wants the items present across `/`, `/pricing`, `/terms`.
4. **Global "uptime"/"automatically" ban breadth.** We ban the bare tokens on all public surfaces with allowlist markers for legitimate technical prose (e.g., D9 describing systemd). Confirm over-broad-plus-marker is the intended R-25/R-27 enforcement, vs context-restricted regexes.
5. **`3090` token scope.** R-04 purges any 3090 *price*. We ban the bare token `3090` everywhere with a marker escape (the /hosts requirements say "RTX 3000/4000 series" and never need it). Confirm.
