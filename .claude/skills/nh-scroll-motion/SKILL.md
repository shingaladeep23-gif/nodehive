---
name: nh-scroll-motion
description: NodeHive scroll/motion system — native CSS scroll-driven animations (animation-timeline scroll()/view(), named timelines, staggering) as the default/fallback layer, PLUS GSAP ScrollTrigger + Lenis (via `@nodehive/ui/motion`) for cinematic scroll-scrubbed choreography on the landing flagship (Phase 0, 2026-07-29 — `style-src` now permits `unsafe-inline` for this). Use when adding entrances, scroll choreography, hover/press microstates, or headline motion.
metadata:
  author: nodehive
  version: "1.0.0"
  surfaces: [landing, dashboard, hostapp]
---

# NodeHive Scroll & Motion

Award juries reward motion that is **choreographed and restrained** — "transitions that never
call attention to themselves yet make the whole thing feel like a single continuous surface."
We get there with the 2025 native platform: **CSS scroll-driven animations run on the compositor
thread, ship 0 KB of JS, and are pure CSS** — so they satisfy `style-src 'self'` with no inline
styles and no libraries. This replaces the old IntersectionObserver reveal approach with smooth,
scroll-linked motion.

## Rules (updated for the GSAP/Lenis stack, Phase 0)

- **CSS scroll-driven animations stay the default and the fallback.** Most entrances/microstates
  across all three surfaces should still be `animation-timeline` CSS — 0 KB JS, compositor-only,
  and correct for dashboard/hostapp's restrained motion budget.
- **GSAP `ScrollTrigger` + Lenis are now approved, scoped to landing's flagship scroll-scrubbed
  choreography** (pinned per-chapter camera moves through `hiveScene`, cinematic transitions CSS
  `animation-timeline` can't express). Import via `@nodehive/ui/motion`
  (`ensureGsapScrollTrigger()`, `createSmoothScroll()`) — that module is the one place
  `ScrollTrigger` gets registered and Lenis gets wired to GSAP's ticker, so it's done once,
  consistently. Do not hand-roll a second GSAP/Lenis init elsewhere.
- **Every GSAP-driven scroll effect keeps a CSS-only fallback path** for `@supports not
  (animation-timeline: view())` browsers or when GSAP fails to initialize — the CSS version below
  is that fallback, not a discarded first draft.
- **Progressive enhancement + reduced motion are mandatory**, wrapped so nothing moves by
  default until motion is both supported and accepted. This applies identically to GSAP timelines
  — gate `createSmoothScroll()`/ScrollTrigger pins behind a `prefers-reduced-motion` check.
- **Compositor-only properties.** Animate `opacity` and `transform` (translate/scale/rotate).
  Never animate layout (width/height/top/left) in scroll-linked motion, CSS or GSAP.

## Entrance reveals (replaces IntersectionObserver reveals)

Define once in `theme.css` (or the app stylesheet). Wrap in the motion + support queries.

```css
@media (prefers-reduced-motion: no-preference) {
  @supports (animation-timeline: view()) {
    .nh-reveal {
      animation: nh-reveal-up linear both;
      animation-timeline: view();
      animation-range: entry 0% entry 32%;   /* finishes early → content settled while reading */
    }
    /* Stagger children by shifting each child's animation-range later.
       NOTE: `animation-delay` takes <time>, NOT %, and time delays are meaningless
       on a scroll timeline — so stagger via per-child animation-range offsets. */
    .nh-stagger > *          { animation: nh-reveal-up linear both;
                               animation-timeline: view(); }
    .nh-stagger > :nth-child(1){ animation-range: entry 0%  entry 30%; }
    .nh-stagger > :nth-child(2){ animation-range: entry 5%  entry 35%; }
    .nh-stagger > :nth-child(3){ animation-range: entry 10% entry 40%; }
    .nh-stagger > :nth-child(4){ animation-range: entry 15% entry 45%; }
    .nh-stagger > :nth-child(5){ animation-range: entry 20% entry 50%; }
    .nh-stagger > :nth-child(6){ animation-range: entry 25% entry 55%; }
  }
}
@keyframes nh-reveal-up { from { opacity:0; transform: translateY(16px); }
                          to   { opacity:1; transform: none; } }
```

`@supports not (animation-timeline: view())` → keep the existing JS `Reveal` component (IO adds
`.is-revealed`). Both share the same keyframe look, so old browsers degrade gracefully.

## Scroll progress + sticky choreography

```css
/* page-top reading progress bar (compositor, no JS) */
.nh-progress {
  transform-origin: left; transform: scaleX(0);
  animation: nh-grow linear both; animation-timeline: scroll(root block);
}
@keyframes nh-grow { to { transform: scaleX(1); } }

/* One section's visibility drives a nav dot elsewhere (named view timeline).
   CRITICAL: a named timeline is only visible to the element that defines it and
   its descendants. To reference it from a sibling (the nav), declare
   `timeline-scope` on a common ancestor so the name resolves. */
.page-root { timeline-scope: --chapter-3; }   /* ancestor of BOTH section and nav */
.chapter-3 { view-timeline: --chapter-3 block; }
.nav-dot-3 {
  animation: nh-dot-active linear both;
  animation-timeline: --chapter-3; animation-range: entry 30% exit 40%;
}
@keyframes nh-dot-active { 50% { opacity:1; transform: scale(1); } }
```

`timeline-scope` support trails `animation-timeline` slightly; treat the nav-dot highlight as a
progressive enhancement (the dots still render and are clickable without it).

Use named timelines for: landing chapter nav highlighting, a "the field wakes as you scroll"
effect (drive the hero canvas opacity class), and pinned stat callouts.

## Kinetic / variable typography (headline motion)

Both display fonts are **variable** (Schibsted Grotesk, JetBrains Mono). Animate `font-variation-
settings 'wght'` and letter-spacing on entrance — no layout thrash, all CSS.

```css
@media (prefers-reduced-motion: no-preference) {
  @supports (animation-timeline: view()) {
    .nh-kinetic {
      animation: nh-weight-in linear both;
      animation-timeline: view(); animation-range: entry 0% cover 20%;
    }
  }
}
@keyframes nh-weight-in {
  from { font-variation-settings: "wght" 300; letter-spacing: 0.04em; opacity: .5; }
  to   { font-variation-settings: "wght" 560; letter-spacing: -0.02em; opacity: 1; }
}
```

Word-swap rotator (Linear-style "for teams / for agents"): stack words in a clip mask and cycle
with a keyframe on a timed loop (`animation` with steps), pausing under reduced motion. Keep it
to ONE per page.

## Micro-interactions (the craft layer)

- **Buttons:** `transition: background-color/border-color var(--dur-base) var(--ease-expo)`,
  `active:translate-y-px`. Never a raw box-shadow glow — amber focus ring only.
- **Cards/rows:** hover lifts `border-line → border-line-strong` and a 1px translate; 140ms.
- **Amber "live" pulse:** the existing `soft-pulse` keyframe; ration to genuinely-live data.
- **Focus:** rely on the global `:focus-visible` amber ring from `theme.css`. Never remove it.
- **Easing:** one shared curve `--ease-expo: cubic-bezier(0.16,1,0.3,1)` for entrances;
  `ease-out` for hovers. Consistency is the point.

## QA gates

- `grep -rIn '<script' src` = 0 (script-src stays locked). Inline `style=` from GSAP/three.js is
  now CSP-legal — the old `grep 'style=' src` = 0 gate no longer applies.
- `gsap`/`lenis` usage is confined to landing's flagship scroll choreography and `@nodehive/ui/
  motion`'s single init point — not sprinkled ad hoc across dashboard/hostapp microstates, which
  stay CSS-first per the restrained motion budget below.
- With reduced motion ON: no entrance animation runs (CSS or GSAP); content is visible and static.
- With `animation-timeline` unsupported (Safari < 18): JS `Reveal` fallback still reveals content.
- Motion budget: no more than one "hero" kinetic moment + one word-rotator per page; everything
  else is sub-200ms microstate. Restraint reads as premium; density reads as vibecoded.

Pair with [nh-webgl-graphics] for the GPU surface and [nh-award-craft] for layout/typographic
discipline.
