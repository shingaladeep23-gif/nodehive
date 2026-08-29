---
name: nh-award-craft
description: The master craft checklist for NodeHive's award-target frontend — Clinical-Light + amber, strict CSP, three surfaces (landing / customer dashboard / host app). Encodes the layout, typographic, color, spacing, data-viz, microstate, accessibility, and anti-slop discipline that separates award-winning execution from vibecoded output. Use before and during any visual work on these surfaces, alongside nh-webgl-graphics and nh-scroll-motion.
metadata:
  author: nodehive
  version: "1.0.0"
  surfaces: [landing, dashboard, hostapp]
---

# NodeHive Award Craft

Award juries score on execution, not just spectacle: semantics, responsive behavior,
accessibility, WPO, plus the *feeling* that one obsessive author made every pixel. The winning
formula is **technical ambition married to restraint and clarity**. This skill is the discipline
layer that makes the graphics ([nh-webgl-graphics]) and motion ([nh-scroll-motion]) read as
premium instead of busy. Authoritative spec: `docs/DESIGN-SYSTEM.md`.

## The 10 craft laws (apply to every surface)

1. **One signature moment per surface.** A single GPU hero (landing), a single hero verdict
   (hostapp), a single "wow" data moment (dashboard). Everything else recedes. Density of
   effects is the #1 vibecoded tell.
2. **Aggressive whitespace.** Always more air than feels necessary. Section rhythm on the
   `--spacing-24 / -32` scale. Whitespace is structure, not emptiness.
3. **Hairlines, not shadows.** Structure comes from `--color-line` / `--color-line-strong`
   borders and tone shifts (`panel` vs `panel-2`). Zero drop-shadows, zero glow. The only
   allowed "glow" is the amber `:focus-visible` ring.
4. **One accent, rationed.** Amber (`#ffb300`) marks live/primary/hot only. Amber is never body
   text (use `amber-ink #8a5300` if amber-colored text is unavoidable). Amber fills carry
   `on-amber` ink. If everything is amber, nothing is.
5. **Hierarchy from scale + tracking, not weight soup.** Big display sizes with tight negative
   tracking (`-0.02em`+); body at 400; eyebrows are mono-uppercase with wide tracking, rationed.
   Whisper weight; let size and space do the work.
6. **Numbers are typographic.** Tabular figures (`tnum`) everywhere data aligns. Pair every KPI
   with a trend (arrow + %) and a sparkline. Never a naked number.
7. **Crafted microstates.** Every interactive element has intentional hover / focus / active /
   disabled / loading / empty / error states. Empty and error states are designed, not default.
8. **Motion is choreography, not decoration.** Entrances via scroll-driven CSS finishing early
   so content is settled while read; sub-200ms microstates; consistent `--ease-expo`. Honor
   reduced motion. (See [nh-scroll-motion].)
9. **Content legibility outranks graphics.** Any shader/section sits behind a readable mask; run
   real copy at final opacity and verify WCAG AA against the brightest pixel under text.
10. **Zero AI-slop.** No em-dashes in authored copy (locked legal/registry blocks keep theirs);
    no gradient text; no generic hero-blob; no lorem; no three-identical-feature-card row without
    a reason. Specificity over abstraction — real product nouns, real numbers.

## Typography system (locked)

- Display/body: **Schibsted Grotesk Variable**. Data/eyebrow: **JetBrains Mono Variable**. Both
  self-hosted (CSP `font-src 'self'`). No Fraunces, no third family.
- Scale is in `docs/DESIGN-SYSTEM.md` (`hero → display → h1..h3 → body → small → eyebrow`).
  Use the tokens; do not hand-pick sizes.
- Measure: body copy caps at ~66ch. Headlines can go wider but never full-bleed text blocks.

## Color & surface (locked tokens — never hardcode hex in components)

`canvas #f2f2f3` · `panel #fff` · `panel-2 #fbfbfc` · `ink #0f1012` · `muted #5b5f66` ·
`faint #8b9096` · `line rgba(15,16,18,.08)` · `line-strong .14` · `amber #ffb300` ·
`amber-2 #ff9500` · `amber-ink #8a5300` · `on-amber #1a1200` · `ok #1f8a54` · `warn #b5641e` ·
`danger #c0392b`. Semantics get `-dim` fills for tag backgrounds. Everything via Tailwind theme
classes (`bg-panel`, `text-muted`, `border-line`, `bg-amber`, `text-amber-ink`, …).

## Data-viz discipline (dashboard + hostapp)

Follow the `dataviz` skill's system, mapped onto our tokens:
- Categorical series: ink → muted → faint → amber, in that priority; amber = the "focus" series.
- Every stat tile = value (`tnum`) + trend chip + sparkline; consistent tile height; 4–6 KPIs max
  per row on a 12-col grid.
- Charts: hairline axes, no gridline clutter, direct labels over legends where possible, one
  amber highlight. Skeletons on load; designed empty state when no data.
- Never animate a chart's data on every poll — only on first paint / meaningful change.

## Surface playbooks

**Landing (marketing, `/site`)**
- Hero: `flowfield` GPU field + `ripple`, kinetic headline, one word-rotator, scroll cue.
- Chapters: scroll-driven reveals, named-timeline chapter nav, one pinned stat moment.
- Preserve ALL locked copy blocks, `copy-ok` markers, nav literals, meta, and gate contracts
  verbatim (CI: check-links / check-copy / check-verbatim / check-gates). Locked blocks keep
  their em-dashes; new copy has none.
- Every page: same header/footer system, same type rhythm; feels authored by one hand.

**Customer dashboard (React SPA → webdist)**
- 256px sidebar, 12-col content, 4–6 KPI cards with trend+sparkline, both the data-dense tables
  and the calm auth/empty screens on one system.
- The "wow" moment: a live usage/earnings panel (animated number + sparkline + amber live dot),
  not a decorative hero. Auth screen may carry a quiet `flowfield` backdrop.
- Reproduce the API contract exactly (see recovered `lib/api.ts`); design goes into pages/shell.

**Host app (Electron-embedded checker → ui/dist)**
- Single-screen instrument: hero verdict (StatusTag), capability fact rows, GPU adapter cards,
  blockers as guided fix steps (Stepper), quiet re-check + quit. `flowfield 0.6` behind verdict.
- Strictest CSP; token-in-meta → `X-NH-Token` header contract preserved.

## Responsive & a11y (award gates, not extras)

- Mobile-first; every hero/graphic degrades (lower DPR, fewer nodes, static under reduced
  motion). No horizontal body scroll ever; wide tables/diagrams scroll inside their own
  `overflow-x:auto` container.
- Semantic landmarks, real headings order, labelled controls, visible focus, `aria-hidden` on
  decorative canvases, keyboard paths for every action.
- Test on a constrained device profile, not just the dev machine.

## Definition of done (per surface)

- [ ] One signature moment; effects rationed; whitespace generous.
- [ ] Type/color/spacing use tokens only; `grep '#[0-9a-f]{3,6}' src` clean.
- [ ] `grep '<script' src` = 0 (script-src stays locked). Inline `style=` is CSP-legal as of
      Phase 0 (2026-07-29, `style-src 'unsafe-inline'`) — that old gate no longer applies.
- [ ] Motion libs (gsap/lenis/three via `@nodehive/ui/motion`+`/scene`) scoped to their approved
      surfaces — see [nh-webgl-graphics] and [nh-scroll-motion]; not sprinkled ad hoc. Reduced-
      motion + no-webgl2 + no-scroll-timeline fallbacks all verified regardless of library.
- [ ] KPIs have trend+sparkline; empty/error/loading states designed.
- [ ] Zero em-dashes in new copy; locked blocks intact; landing gates green.
- [ ] `tsc` + `vite build` exit 0; Go embed dirs regenerate; `go build ./...` + tests green.
- [ ] Lighthouse: Performance ≥ 95, Accessibility ≥ 95 on the landing hero.
- [ ] Real copy legible over every graphic at final opacity (AA).
