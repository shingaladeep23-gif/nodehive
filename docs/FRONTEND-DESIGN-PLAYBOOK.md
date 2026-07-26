# Front-End Design Playbook — How The Wall of Prompts Got Its Look

> **Purpose.** This document is a complete, self-contained handoff for a Claude agent building a NEW website whose front end should be *at least as good* as thewallofprompts.com. It captures: the design journey (including what failed and why), the exact working method, the inspiration pipeline, the final design system, the component and page patterns, the tech stack, the mobile/perf/accessibility playbook, and a ready-to-use prompt template. It was distilled from every Claude Code session transcript of this project (July 2026) plus the live codebase.
>
> **Do not copy the brand.** Copy the *method*, the *quality bar*, and the *system architecture*. The new site should pick its own concept, palette, and signature interaction using the same process.

---

## 1. The single most important lesson

The premium front end was NOT achieved in one prompt. It took **four full iterations**, and the breakthroughs came from two things:

1. **A "Designs Inspiration" folder** — the owner collected 5 reference websites, each in a subfolder whose *name states what to steal from it* (e.g. "Grok Inspiration colors and the dark mode"). Each folder contains machine-extracted style references (`DESIGN.md`, `tokens.json`, `theme.css`, `variables.css` — produced by the DesignSync tool). Claude was told to *read all of them and visit the live sites* before designing.
2. **Committing to ONE art-directed concept** instead of improving a generic dark-SaaS template. The winning plan literally diagnosed the earlier failures: *"Both attempts improved a conventional dark-SaaS template rather than committing to a bold, art-directed concept. A global, premium product needs a single defended idea carried hero-to-footer, one signature interaction, and scroll-as-film choreography."*

### The iteration history (learn from the failures)

| # | Attempt | User verdict | Why it failed / worked |
|---|---------|-------------|------------------------|
| 1 | Purple-neon "game" look (initial build) | "looks like a game, I want it professional" | Neon glow everywhere, gradient text, rainbow accents = "AI-generated game" tells |
| 2 | "Ledger" — neutral near-black + one blue accent, Linear/Vercel idiom | "not even good… feels basic" | Correct restraint, but still a template recolor; no concept, no signature moment |
| 3 | Geist fonts + 3D pixel-field hero + framer-motion | "not impressed at all… looks like a local website" | Better ingredients, still no defended idea; sections didn't tell one story |
| 4 | **"LIVING WALL / Observatory"** — 5-scene scroll-film landing, pinned WebGL stage, live telemetry bento, numbered pillars | **"ok it looks great really good work claude"** | One concept hero-to-footer + signature interaction + proof-driven storytelling |
| 5 | **"Neo-Terminal"** evolution — lime signal accent, glass surfaces, mono display voice | Shipped to production | Amplified the winning DNA rather than tearing it down |

**Rule derived:** when a design is rejected, don't recolor — rediagnose. Ask "what is the one idea this site defends?" If there isn't one, start from concept, not CSS.

---

## 2. The user's actual prompts (the ones that produced the breakthrough)

These are near-verbatim from the sessions. They work because they demand *research → concept → plan → review-the-plan → execute*, give permission to take time, and provide references.

1. > "The frontend feels really dodgy vibecoded and not at all trustworthy. Build the front end from scratch. Behave as a frontend designer / graphics designer. Take inspirations from webpages like Grok, X, Apple etc. Choose colors and vibe for yourself and make the frontend feel not like a game — like a real serious business, money is involved, so people should feel the trust from the website."

2. > "I have made a folder named design inspirations. In this folder there are multiple subfolders with the name of the website and what I want you to take inspiration from. In the particular folders there are some documents — you read all of them and give me a frontend finish as good as these websites."

3. > "I am not impressed at all… don't try and improve, try and build from scratch. Think out of the box. Think how a premium website should feel and look. I want to go global. Use different skills and connectors if needed, use web to find inspirations. **First design the whole website, then plan, and then execute.** I have all the time but I need results."

4. > "I want you to research more. Visit the 5 websites in my design inspirations folder. **Take notes: how do they look, why do they look this premium, why do they feel trustworthy and appealing** — and then implement these notes along with your current knowledge."

5. For sub-features: > "First plan a solution. Then review the plan and improve it until satisfaction. Repeat, and then start implementing."

**Rule derived:** the winning prompt shape is *role + emotional target ("trust", "premium", "serious business") + references + explicit permission to research and take time + design-then-plan-then-execute ordering + a demanded checkpoint before full rollout.*

---

## 3. The inspiration pipeline (reproduce this exactly)

### 3.1 Collect references with intent
Create a `Designs Inspiration/` folder. One subfolder per reference site, **named for what to extract**:

- `Grok Inspiration colors and the dark mode` (xAI/Grok)
- `Aaru for first look session opener` (aaru.com — hero/first-impression)
- `Animations inspiration` (dylanbrouwer.design — motion & chrome display type)
- `Home the way it tells about its business` (editorial business storytelling)
- `Factory.ai the way they have integrated screens graphs and other stats or images` (product telemetry/bento)

Each folder holds a DesignSync-style extraction: `DESIGN.md` (tokens — colors, full type scale with *why* each face is used, spacing, radii, per-component specs, Do's and Don'ts), `tokens.json`, `theme.css`, `variables.css`. If DesignSync isn't available, have the agent visit each site with WebFetch and write an equivalent DESIGN.md itself.

### 3.2 The distilled study notes (what makes sites premium/trustworthy/appealing)
Claude visited the live sites and wrote these notes — they became the backbone of the final design. Reuse them as evaluation criteria for ANY new site:

**Why they feel premium**
1. **Ruthless restraint + one accent** — monochrome base; a single color used surgically, never as decoration.
2. **Type IS the hero** — massive display type vs tiny mono labels; extreme scale contrast; weight-light display; tight negative tracking.
3. **One idea per section, huge negative space** — slow, confident rhythm.
4. **Motion = liveness, not decoration** — kinetic split headlines, live clocks/counters, scroll reveals; never gratuitous effects.

**Why they feel trustworthy**
5. **Live product telemetry** (the Factory.ai move) — real metrics as UI: metric triads, sparklines, deltas framed as wins, status tags ("MONITORING ACTIVE"), live activity feeds. *The* credibility move.
6. **Third-party validation at hero scale** (the Aaru move) — a concrete proof claim in the hero; enterprise logo marquees.
7. **Numbered pillar arguments (01–04)** — reads as a built, authoritative case, not marketing fluff.
8. **Dual CTA** (product-led + enterprise) and **real numbers everywhere**.
9. **An operator trust strip** — payment providers, tax invoice promise, registered company name and city. For any money product this is the single biggest trust signal.

**Why they feel appealing**
10. **"Show, don't tell"** — a live rotating example of the product doing its thing (here: prompt → real AI output → token count).
11. **Storytelling order that builds**: hook → problem → solution → proof → validation → CTA.

### 3.3 Per-reference translation table (how notes became UI)

| Reference | Implemented as |
|---|---|
| Factory.ai | live telemetry bento — metric triad, sparkline with "▲18%/wk" delta, live claim feed ("pixel 42,17 · just now"), leaderboard with consistent metric schema |
| Aaru | numbered 01–04 pillars, rotating "show don't tell" proof card, hero-scale claims, weight-light display, particle field |
| Dylan Brouwer | kinetic split-text headline, cinematic scale, chrome-gradient display words, mono metadata chrome |
| xAI/Grok | near-black void, luminous type, `[ BRACKET ]` mono eyebrow labels, one accent, ghost pill buttons, footer horizon glow |
| Home/NewForm | editorial build-order, restraint, negative space, whisper-weight display moments |

---

## 4. The winning concept pattern ("LIVING WALL", then "Neo-Terminal")

### 4.1 Concept requirements (apply to the new site)
- **One defended idea, hero to footer.** Here: *"you are looking into a living, cosmic wall of prompts — an observatory of human + AI thought."* The product itself (a wall of pixels) IS the hero visual, rendered as a real-time WebGL object — never a decorative stock 3D prop.
- **One signature interaction.** Here: the pixel field ripples/lights toward the cursor. ONE hero moment — not an effect on every section.
- **Scroll-as-film choreography** for the landing (the Awwwards immersive pattern: Lenis + scroll-driven timeline + pinned WebGL scene, split-text reveals, ruthless restraint).

### 4.2 Landing page anatomy (the 5-scene scroll film)
A single **pinned WebGL stage** persists while scroll scrubs a timeline; SSR DOM text "acts" are overlaid with split-text reveals:

1. **VOID** — float before a vast breathing field, most elements dark, a few glowing. Kinetic headline. Cursor ripples the field.
2. **STRUCTURE** — dissolve to a wireframe grid (engineering depth); a permanence/ownership claim.
3. **CORE LOOP** — camera pushes into one unit; the product's core action plays out cinematically.
4. **PROOF** — pull back; a Factory-style **telemetry bento** crystallizes (live stats, sparkline, activity feed, leaderboard) + trust strip (payments, invoice, registered operator).
5. **CTA** — return to the void; one luminous accent CTA + pricing.

Plus below the film: rotating "show don't tell" proof card, numbered 01–04 pillars, pricing ladder, final CTA band, editorial footer with horizon glow. **Mobile gets a lightened scene** (fewer instances, no pin/scrub — static hero + standard reveals).

### 4.3 Section grammar used everywhere
- Eyebrow: `[ MONO BRACKET LABEL ]`, tracked +0.16em, faint.
- Huge tight display headline (one accent word may glow via `.lume-text` or metallic `.chrome-text`).
- One short muted paragraph. Generous vertical space. Optional numbered rows (`01`, `02`, …) in mono.

---

## 5. The final design system (production values — use as a template, re-tune per brand)

### 5.1 Token architecture (critical)
Tokens live in **three mirrored places that must stay in sync**: `tailwind.config.ts`, `src/styles/globals.css` (`:root` CSS vars), and `src/config/tokens.ts` (a TS export for non-CSS surfaces: canvas renderers, WebGL, inline styles). A test spec-locks the token values. **This is what made every restyle a one-place change that cascades across ~40 pages** — the "Neo-Terminal" reinvention re-skinned ~80% of surfaces via a single token edit phase (P0) before touching any page.

### 5.2 Palette ("Neo-Terminal", dark-first; `darkMode: 'class'`)
```
bg        #08090B   near-black void canvas
panel     #0F1013   flat panel
panel-2   #16181C   raised panel
line      #212329   hairline border (1px everywhere)
line-2    #30333B   hover hairline
ink       #FFFFFF   primary text
muted     #B0B2BB   secondary text
faint     #7C7F88   metadata text
signal    #B6FF3C   THE accent (lime) — CTAs, active states, "● live", focus
signal-2  #C9FF6E   accent hover
signal-ink #0A0E03  dark ink used ON solid lime fills (never white-on-lime)
cyan      #5CC8E8   secondary accent — links, sparklines
brand     #2563EB   demoted legacy blue (logo history)
gold #E0A63C · success #3FB984 · warn #D98A3D · danger #E5575C · like #E06B9A (all desaturated)
```
Body background is not flat: two faint radial gradients bleed from the top (one accent-tinted at 82%/-8%, one white at 50%/-24%) over the void, `background-attachment: fixed` — "a live system emerging from the dark," never a flat screen.

**Accent discipline:** exactly ONE chromatic accent; content (user pixels/imagery) stays colorful, chrome stays monochrome. WCAG note: bright accents are for accents/CTAs, never long text.

### 5.3 Typography
- **Geist** (self-hosted via `next/font`, `--font-geist`) for UI/body; **Geist Mono** (`--font-geist-mono`) for display headlines, eyebrows, coordinates, data, code. Never a bare system stack — a self-hosted distinctive face is a big chunk of "premium".
- Scale (Tailwind `fontSize`):
  - `hero`: `clamp(2.5rem, 7.5vw, 5.5rem)` / lh 1.0 / tracking −0.03em / 600
  - `display`: `clamp(2.1rem, 5vw, 3.35rem)` / lh 1.04 / −0.024em / 600
  - `h1` 2rem · `h2` 1.5rem · `h3` 1.125rem (tracking tightens as size grows)
  - `body` 0.9375rem/1.6 · `small` 0.8125rem · `tiny` 0.6875rem with +0.02em
- `.text-hero`/`.text-display` are forced to the mono face globally (unlayered CSS so it beats utilities) — the "terminal display voice".
- `font-feature-settings: 'ss01','cv01','tnum'`; antialiased; `optimizeLegibility`. Tabular numerals on all data.
- Signature flourish: blinking terminal caret `_` after the headline (`.caret::after`, `blink 1.1s step-end infinite`).

### 5.4 Space, shape, elevation
- Spacing scale: 4/8/12/16/24/32/48/64.
- Radii: control 8px · card 14px · panel 16px · pill 999px (buttons are pills).
- Breakpoints: mobile 0 / tablet 640 / desktop 1024 / wide 1440.
- Shadows: layered *neutral* depth only — `xs`, `card` (1px + 30px soft), `pop`; a lime `glow` reserved for the PRIMARY CTA only; `focus` ring 3px lime @35%.
- **Hairline rule:** structure comes from 1px `line` borders, not from heavy shadows or fills.

### 5.5 Component-layer utilities (globals.css `@layer components`)
- `.card` = rounded-card + hairline + panel + shadow-card; `.card-hover` = translateY(−2px) + brighter hairline + shadow-pop.
- `.eyebrow` = mono, tiny, uppercase, tracking .16em, faint; `.bracket` adds `[ ` / ` ]` via pseudo-elements.
- `.glass` = `color-mix(panel 72%, transparent)` + `backdrop-filter: blur(14px) saturate(1.2)` + hairline — used for headers, bento cells, modals, hovercards.
- `.grid-bg` = faint accent-tinted 44px grid, masked by a radial ellipse fading downward (terminal substrate behind heroes).
- `.chrome-text` = metallic vertical gradient clipped to text (white→silver→graphite) for hero words.
- `.lume-text` = glowing accent word (`text-shadow` 24px + 60px accent).
- `.hero-fit` = never clip the hero on short/scaled viewports (top padding clearing the fixed header + clamped h1 under 760px height + hidden scrollbars). This fixed real Opera/ultrawide clipping bugs.
- `.skeleton` shimmer · `.scroll-thin` custom scrollbars · `.skip-link` a11y · lime `::selection` · offset lime `:focus-visible` ring (2px bg + 4px accent).

### 5.6 Motion language
- Easing: expo-out `[0.16, 1, 0.3, 1]`; durations 0.6–0.9s for reveals; stagger 0.08s; UI transitions fast/base/slow = 120/200/320ms.
- Keyframes: `shimmer`, `pulse-glow`, `fade-in`, `blink`.
- Primitives: `Reveal` (IntersectionObserver fade/slide), `SplitReveal` (per-word/char split-text), `MagneticButton`, cursor-glow layer, `AnimatedNumber` count-up, sparkline draw-in.
- **Everything respects `prefers-reduced-motion`** (global kill-switch in CSS + logic checks: no auto-rotate, no pin/scrub, static poster).

### 5.7 UI primitive components (`src/components/ui/`)
`Button` (ghost/solid pill variants; solid accent uses dark `signal-ink` text; real focus-visible ring), `AnimatedNumber` (tabular-nums count-up), `Sparkline` (tiny inline SVG trend), `StatusTag` (`● live` / `permanent` pill), `Bento`/`BentoCell` (glass grid with size spans), `Badge`, `TagChip`, `Avatar` (muted palette — no neon rings), `Input` (44px tall, 16px font on mobile), `IconButton` (≥44px touch), `Skeleton`, `Spinner`, `Toaster`, `Tooltip`, plus `Drawer` (side panel on desktop → bottom sheet on mobile — one primitive powers auth modal, checkout, detail views, editors).

**Anti-duplication rule:** when the same CTA/pill markup shows up inline twice, extract to the primitive. Build primitives once, sweep them everywhere.

---

## 6. Tech stack & architecture rules

- **Next.js 15 (App Router) + React 19 + TypeScript strict + Tailwind + Zustand.** Marketing/discovery pages are SSR (SEO, JSON-LD, sitemaps); interactive canvases are client-only.
- **3D/WebGL:** three.js via `@react-three/fiber` + `@react-three/drei` + `@react-three/postprocessing` (Bloom, Vignette, SMAA; ACES tonemapping). Custom GLSL where libraries fall short (the pixel-globe shader: UV-quantized sampling + analytic `fwidth` grid lines that fade in with zoom — "zooming sharpens instead of blurring").
- **Motion:** `framer-motion` for scroll choreography + `lenis` smooth scroll (synced to the ticker; disabled under reduced-motion and on immersive routes). GSAP ScrollTrigger/SplitText is the alternative (now free).
- **Fonts:** Geist + Geist Mono via `next/font` (build needs network).
- **Performance discipline:** heavy 3D loads as a **lazy client chunk** (`dynamic(..., { ssr: false })` with an SSR poster/splash) so First Load JS stays ~100–200 kB and text/SEO render first. Every `*Lazy.tsx` wrapper exists for this.
- **Presentation/logic separation (sacred):** all data flows through a service seam (`src/lib/services` — mock + real implementations with identical signatures, switched by env flag). **Every redesign touched only presentation**; plans explicitly listed "No service/auth/data logic changes" and verification included checking the git diff stayed presentation-scoped. This is what made four full visual rebuilds safe.
- Canvas/WebGL surfaces read colors from `src/config/tokens.ts` — the same source as Tailwind — so 3D matches DOM.

---

## 7. Mobile & performance playbook (research-backed, all shipped)

1. `viewport-fit=cover` + safe-area helpers (`.pb-safe`, `.pt-safe`, `.bottom-safe`) — tab bar/chrome clear the notch and home indicator.
2. **iOS input-zoom kill:** phones force `input/textarea/select { font-size: 16px !important }` (must be unlayered to beat Tailwind utilities — a bare `input{}` rule loses to `.text-small`).
3. `touch-action: manipulation` on all interactives (kills 300ms delay); `overflow-x: hidden` guard on phones; touch targets ≥44px.
4. **`useDeviceProfile` hook** (matchMedia `(pointer: coarse)` + width + `hardwareConcurrency`/`deviceMemory`; SSR-safe) returns `{ isMobile, isLowPower, dprCap }` — the single lever every 3D surface reads.
5. **WebGL mobile tuning:** DPR capped at 1.5 (1.0 low-power) — the #1 lever against thermal throttling (60fps collapsing to ~20fps after 30s); post-processing drops to Bloom-only or off; geometry segments reduced; render loop pauses on `visibilitychange`; autorotate stops when zoomed.
6. Use `svh`/`dvh` not `100vh` (URL-bar jump); shorten pinned scroll sections on mobile; tables get `overflow-x-auto`; drawers bottom-sheet with safe-area padding.
7. Desktop stays visually identical — every change is mobile-gated.
8. Honest caveat that recurred: emulation verifies layout, not GPU thermals — final check is a real phone on the deployed URL.

---

## 8. Accessibility & trust checklist

- `prefers-reduced-motion` respected everywhere (CSS global + per-component logic + static posters for WebGL).
- Always-visible offset focus ring; skip-link; keyboard fallback for the 3D view (a "Flat view" 2D toggle).
- Contrast: accent-on-dark for chrome only; dark ink on solid accent fills (found via a real bug: white text on lime buttons).
- Trust surface for money products: payment-provider names, tax-invoice promise, registered operator + city in the footer/landing trust strip; Sign in / Sign up visible when signed out; serious editorial copy (no hype gradients).

---

## 9. The working process (this is the real secret — give this to the new agent)

1. **Research first.** Visit the inspiration sites (WebFetch), read the `Designs Inspiration` docs, search the web for the current award-level pattern (Awwwards SOTD, Codrops). Write explicit notes: *why* each reference feels premium/trustworthy/appealing.
2. **Design the whole site before coding.** Pick ONE concept with a name ("Living Wall", "Neo-Terminal"), one signature interaction, a palette, a type system, a motion language. Write it down as a design-system spec.
3. **Plan in plan mode; review the plan against the user's goals; improve until satisfactory.** Every major feature in this project shipped through an explicit written plan with Context / Approach / Files / Verification / Out-of-scope sections (several are excellent templates — see §10).
4. **Phase A — lock the language:** tokens + primitives + landing + app shell only. **Stop at a review checkpoint** and ask the owner "is this the level?" before scaling.
5. **Phase B — fan out in parallel** (subagents, one per page cluster: wall/detail · pricing/checkout/dashboard · settings/billing/auth · discovery/leaderboards/profiles · legal/about/static), each given: the locked design-system spec, the landing as the exemplar, an exact file list, and the "preserve all logic" constraint.
6. **Phase C — integration pass:** consistency sweep, mobile-lighten, reduced-motion, full verification.
7. **Verification gates on every turn:** `tsc --noEmit` clean · full test suite green · `next build` exit 0 · dev-server route walk (list the exact URLs to eyeball) · mobile emulation at 390×844 and 820×1180 · reduced-motion toggle. Commit per phase; big visual changes go to a **branch**, not straight to production.
8. **Honesty norm:** Claude cannot screenshot WebGL in most environments — always say so, name the exact routes for the human to eyeball, and name the tuning knobs (`tailwind.config.ts` + `globals.css` + `tokens.ts`).
9. **Iterate on verdicts, not defensiveness.** Rejections ("basic", "local", "vibecoded") triggered *diagnosis of why* + deeper research, never a recolor.

---

## 10. Plan template (copy this structure for every design feature)

```markdown
# <Feature name — one evocative line>
## Context
What exists, what's wrong (root cause with file:line), what the user decided, research basis with sources.
## Approach / New design language
The concept; token changes (all three mirrored files); new primitives.
## Implementation phases
P0 tokens+primitives → P1 global chrome → P2 hero/landing → P3 marketing pages → P4 app pages → P5 mobile pass.
## Files
New / Edit / Reuse — exact paths.
## Verification
tsc · tests · build · dev-server QA script (exact routes + what to check) · mobile widths · reduced-motion.
## Notes / out of scope / risks
"Presentation only — no logic changes." Reversibility notes.
```

---

## 11. Ready-to-use kickoff prompt for the new website's agent

> You are the front-end designer, graphic designer, and lead engineer for <NEW SITE>. Money/trust is involved — the site must feel like a serious, premium, global product, never template-y or "vibe-coded".
>
> 1. Read `docs/FRONTEND-DESIGN-PLAYBOOK.md` fully (this file). Follow its process, quality bar, and architecture rules — not its brand.
> 2. Read every folder in `Designs Inspiration/` (each folder name says what to take from that site) and visit the live sites. Write notes: why does each feel premium, trustworthy, appealing?
> 3. Design the whole site first: choose ONE named concept defended hero-to-footer, ONE signature interaction, a palette with a single accent, self-hosted distinctive type (display voice + mono metadata voice), a motion language, and a 5-scene landing narrative (hook → structure → core loop → live proof → CTA) with a live-telemetry proof section and a trust strip.
> 4. Then plan (Context/Approach/Phases/Files/Verification), review the plan against these notes and improve it until it's genuinely strong, and only then execute: Phase A = tokens + primitives + landing + shell, then STOP for my review before fanning out subagents across the remaining pages.
> 5. Hard rules: tokens mirrored in tailwind.config + CSS vars + a TS tokens module; hairline borders and one accent; mono `[ bracket ]` eyebrows; glass surfaces; pill buttons; lazy-loaded WebGL with SSR posters; Lenis/framer-motion choreography; prefers-reduced-motion everywhere; mobile DPR cap + safe areas + 16px inputs; tsc/tests/build clean every turn; big visual changes on a branch.
>
> Take as much time as you need. I want results, not speed.

---

## 12. Where everything lives in THIS repo (for reference while building the new one)

| Thing | Path |
|---|---|
| Inspiration extractions | `Designs Inspiration/*/DESIGN.md` (+ tokens.json, theme.css, variables.css) |
| Token sources (3-way sync) | `tailwind.config.ts` · `src/styles/globals.css` · `src/config/tokens.ts` |
| UI primitives | `src/components/ui/` (Button, Bento, AnimatedNumber, Sparkline, StatusTag, …) |
| Landing (scroll-film + heroes) | `src/components/landing/` (Landing, WallStage, PixelFieldHero, GlobeHero + `*Lazy` wrappers) |
| App shell | `src/components/layout/` (Header, Footer, MobileTabBar, SiteShell, Logo, UserMenu) |
| 3D globe + shaders + effects | `src/components/globe/` · `src/lib/globe/` (incl. `pixelGlobeMaterial.ts`) |
| Device/perf hook | `src/hooks/useDeviceProfile.ts` |
| Motion primitives | `src/components/common/` (Reveal/SplitReveal etc.) |
| Frozen Phase-1 architecture + UX spec | `docs/PHASE-1-ARCHITECTURE.md` · `docs/ux/UIUX-SPECIFICATION.html` |
| Original design-decision docs | Session transcripts in `C:\Users\shingala\.claude\projects\D--the-prompt-wall\*.jsonl` (biggest: `6adfc832-…` = the full design journey) |
