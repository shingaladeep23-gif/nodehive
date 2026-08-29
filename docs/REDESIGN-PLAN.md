# NodeHive Frontend — Award Uplift Plan (v2 "Living Hive, Rendered")

> **STATUS: SUPERSEDED (2026-07-31). Kept for history — do not plan from it.**
>
> The v2 workstreams below shipped, and three founder rulings then changed the
> shape of the work. The spec of record is `docs/DESIGN-SYSTEM.md`; where this
> file disagrees with it, the design system wins.
>
> What changed after v2:
>
> 1. **The craft ceiling is raised on the landing page only.** v2 assumed a
>    uniform uplift across all three surfaces. The consoles stay clinical — an
>    operator reading money and machine state is not an audience for spectacle.
> 2. **The landing signature is `hiveMap`** (`@nodehive/ui/scene`, three.js) —
>    the world map of sleeping GPUs — not the generic particle field v2
>    described. In-app surfaces use `GLField` (raw WebGL2) or `SwarmField`
>    (Canvas 2D) and never load the scene library.
> 3. **Hosting has its own front door at `/host/*`**, with a mode switch in the
>    shell. v2 predates that split entirely.
>
> Also shipped since: the landing is a six-chapter story page cut from
> `design/BRAND_STORY.md` with two dark bands, and Lenis drives scroll via the
> GSAP ticker (`autoRaf: false`) — note that this overrides native `#anchor`
> jumps, which matters when scripting or testing the page.

Goal: a decisive, award-caliber jump in **design and graphics** across all three surfaces,
without regressing a single contract (CI copy/verbatim/links/gates, CSP, go:embed, API shape).
We keep v1's information architecture, copy, and wiring; we replace the visual + motion layer.

Grounding skills (read before touching a surface): **nh-webgl-graphics**, **nh-scroll-motion**,
**nh-award-craft**. Spec of record: `docs/DESIGN-SYSTEM.md`. Constraints unchanged: strict CSP
(`script-src 'self'; style-src 'self'`), no inline styles, no motion/shader libraries,
self-hosted fonts, Clinical-Light + amber.

## Why v1 fell short (diagnosis)

- The only "graphic" is a low-contrast Canvas-2D dot swarm — quiet to the point of invisible.
  No GPU signature, no depth, no memorable moment.
- Motion is one-shot IntersectionObserver fades — no scroll choreography, no kinetic type, no
  progress, no cross-element orchestration.
- Dashboard reads as an admin panel: flat tiles, no "wow" live-data moment, thin data-viz.
- Craft gaps: uniform section rhythm, under-used whitespace, no reading progress, weak empty/
  error states, headline hierarchy relies on size alone with no motion or variable-weight play.

## The uplift thesis

Marry **technical ambition** (a real WebGL2 shader field + native scroll-driven choreography)
to **restraint** (one signature moment per surface, hairlines, rationed amber, aggressive air).
That is precisely the 2025–2026 award formula.

---

## Workstream 0 — Foundation (shared, do first)

**0.1 WebGL2 shader field in `@nodehive/ui`** (per nh-webgl-graphics)
- New files: `src/gl/glField.ts` (WebGL2 scaffold, fullscreen triangle, DPR cap, ResizeObserver,
  IntersectionObserver pause, reduced-motion single-frame, `WEBGL_lose_context` teardown) and
  `src/gl/glField.frag.ts` (flowfield + gradientField GLSL, Bayer-8 dither, optional ripple).
- New React wrapper `src/components/GLField.tsx` (mounts a `<canvas class="nh-gl-canvas">`,
  `aria-hidden`, calls `createGLField`, cleans up on unmount). Vanilla landing uses
  `createGLField` directly.
- Export `createGLField` at `@nodehive/ui/gl` (package.json `exports`), `GLField` in the barrel.
- Fallback: if `webgl2` is null, component renders nothing over its container; callers keep a
  CSS `bg-canvas` + optional existing `SwarmField` behind it. Never a blank box.
- Add export `"./gl": "./src/gl/glField.ts"` to `web/packages/ui/package.json`.

**0.2 Scroll-driven motion utilities in `theme.css`** (per nh-scroll-motion)
- Add, wrapped in `@media (prefers-reduced-motion: no-preference)` + `@supports
  (animation-timeline: view())`: `.nh-reveal`, `.nh-stagger > *` (+ nth-child negative delays),
  `.nh-kinetic`, `.nh-progress`, and named-timeline helpers. Add keyframes `nh-reveal-up`,
  `nh-weight-in`, `nh-grow`, `nh-dot-active`.
- Keep the existing `.reveal/.is-revealed` utility + JS `Reveal`/IO path as the `@supports not`
  fallback — dual-path, same visual.
- Canvas sizing utility `.nh-gl-canvas { display:block; width:100%; height:100%; }`.

**0.3 Verify foundation**: `tsc -b` on ui via a consuming app; `grep 'style=' packages/ui/src`
= 0; no new runtime deps in any `package.json`.

---

## Workstream A — Landing (marketing, highest award leverage)

Keep: all five pages, every chapter's copy, locked blocks, `copy-ok` markers, nav literals,
meta, `nh-[0-9a-f]{8}` hero hostname, gate contracts. Upgrade the shell + graphics + motion.

**A.1 Hero (the signature moment)**
- Replace the Canvas-2D swarm layer with `createGLField(canvas, { kind:'flowfield', ripple:true,
  intensity:0.9 })`. Keep `#hero-swarm` canvas element id or rename to `#hero-field`; update
  `main.ts`. Keep `SwarmField`/swarm.ts in the repo as the documented fallback (mount swarm only
  if `getContext('webgl2')` is null).
- Kinetic headline: wrap hero `<h1>` lines in `.nh-kinetic`; add ONE word-rotator span
  (e.g. rotating the GPU noun / use-case) built as a CSS clip-mask keyframe cycle, reduced-motion
  freezes on first word. No copy contract touches the rotator's default (first) word.
- Add a scroll cue + a thin top reading-progress bar (`.nh-progress`, `scroll(root block)`).

**A.2 Chapter choreography**
- Convert `[data-reveal]` sections to `.nh-reveal` / `.nh-stagger` scroll-driven reveals (JS IO
  stays as fallback). Reveals finish early (`entry 0% entry 32%`) so text is settled while read.
- Left/edge chapter-nav rail (6 dots) driven by **named view timelines** (`view-timeline:
  --chapter-N`) so the active chapter lights amber as it enters — pure CSS, no scroll JS.
- One "pinned stat" moment: the 02:47 a.m. chapter becomes a sticky panel with an animated
  figure + sparkline (a genuinely-earned data beat, not decoration).
- A thin `gradientField` divider band between two chapters (intensity 0.3, no ripple).

**A.3 Editorial craft pass** (per nh-award-craft)
- Rework section rhythm to the `--spacing-24/-32` scale; widen hero measure discipline; upgrade
  the appendix "One shape. One price." into a crafted spec panel; redesign FAQ as hairline
  disclosure rows; the ink-band footer gets a refined multi-column layout.
- Same header/footer system across all five pages; ensure `pricing/hosts/start-hosting/terms`
  inherit the new shell + type rhythm (they carry the locked blocks — verbatim untouched).

**A.4 Landing build + sync**
- `npm run build --workspace landing`; sync `dist` → `/site` preserving `_headers`, `robots.txt`,
  `sitemap.xml`, `GATES.md`, `tools/`. Re-run all four gates.

---

## Workstream B — Customer dashboard (SPA → webdist)

Keep the recovered API contract verbatim (`lib/api.ts`, auth, poll cadence, all routes/fields).
Design goes into shell, pages, and a real data-viz moment.

**B.1 App shell**
- Refine to the 256px sidebar standard: crisper active rail, section grouping, quiet iconography
  (lucide already a dep), a top bar with breadcrumb + environment/live indicator. Command-k-style
  quick nav is out of scope (no new dep); keep it CSS/React only.

**B.2 The "wow" moment — live telemetry panel**
- On the instances/overview surface, add a live usage panel: `AnimatedNumber` for active
  spend/hours, a `Sparkline` trend, an amber `soft-pulse` live dot, and a `Gauge` for the
  monthly cap. Animate only on first paint / meaningful change (not every 5s poll).
- KPI row: 4–6 tiles, each value (`tnum`) + trend chip + sparkline, uniform height, 12-col grid.

**B.3 Page-by-page craft**
- `auth`: quiet `flowfield` backdrop (intensity 0.5, aria-hidden), centered card, crafted
  error/loading. `instances`/`instanceDetail`/`instanceNew`: status choreography, designed empty
  states, stepper for launch. `keys`/`billing`/`hosts`/`admin`: hairline tables, tabular numbers,
  sparklines on earnings/usage, designed empty + error + skeleton states throughout.
- Entrances via `.nh-reveal`/`.nh-stagger` (subtle — dashboards move less than marketing).

**B.4 Build**: `npm run build --workspace dashboard` → regenerates
`controlplane/internal/server/webdist`; `go build ./controlplane/...` green.

---

## Workstream C — Host app (Electron-embedded checker → ui/dist)

Keep the `hostreport.View` contract and the `__NH_TOKEN__` → `X-NH-Token` security model.

- `flowfield` (intensity 0.6, aria-hidden) behind a redesigned verdict hero (large StatusTag +
  amber badge on READY). Capability fact rows (Hyper-V, virtualization, IOMMU tri-state) as a
  clean hairline matrix. GPU adapter cards upgraded (model, VRAM, driver, CUDA, assignable tag).
- Blockers as a guided `Stepper` with crafted copy; quiet re-check + quit. Skeleton on load,
  `Banner` on error. Reveals subtle; reduced-motion + no-webgl2 fallbacks verified.
- Build: `npm run build --workspace hostapp` → regenerates `agent/cmd/nodehive-hostapp/ui/dist`
  (token placeholder preserved); `go build ./agent/...` green.

---

## Workstream D — Verification & delivery (gate before "done")

Per nh-award-craft "definition of done", for each surface:
1. `tsc -b` + `vite build` exit 0; embed dirs regenerate; `go build ./...` + `go test
   ./controlplane/... ./agent/...` green.
2. Landing gates: check-links, check-copy, check-verbatim, check-gates — all green.
3. Anti-slop + CSP sweep: `style=` 0, motion-lib imports 0, hardcoded hex 0, em-dashes in new
   copy 0, locked blocks intact.
4. Fallback matrix verified: reduced-motion (static), no-WebGL2 (graceful), no scroll-timeline
   (JS reveal). Responsive: no horizontal body scroll; graphics degrade on mobile/low-power.
5. Legibility: real copy over every graphic at final opacity meets WCAG AA.
6. Live review: dev servers up on 5173/5174/5175 for user sign-off; then commit per workstream
   on `hive-frontend`.

## Execution model

Orchestrator (me) + delegated subagents per workstream, briefs self-contained and pointing at
the three skills + this plan. Order: **0 → (A ∥ B ∥ C) → D**. Foundation (0) is a hard
dependency for all three surfaces and is done first, by me, so the shared `@nodehive/ui`
additions are stable before the surface agents build on them.

## Explicit non-goals / guardrails

- No new runtime dependencies (no Three.js, Framer, GSAP, shader libs). Raw WebGL2 + native CSS.
- No copy rewrites beyond de-slopping new authored strings; locked/registry copy is untouchable.
- No API/contract/security changes. No CI workflow changes.
- One signature moment per surface — resist piling effects (the primary vibecoded tell).
