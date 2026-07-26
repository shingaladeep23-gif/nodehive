# Frontend v3 — "NIGHT HIVE" (the world at night, waking one warm window at a time)

Date: 2026-07-25. Owner: founder + frontend. Status: PLANNED → EXECUTING Phase A.
Method: `docs/FRONTEND-DESIGN-PLAYBOOK.md` (research → one named concept → plan →
review → Phase A → checkpoint). Story canon: `design/BRAND_STORY.md`.

## Context

- Current look ("living hive" v2) is a competent dark-SaaS: **blue-cast surfaces**
  (#0a0a0f/#12121a/#26263a) + blue→violet→cyan triad. Founder verdict: too basic,
  too blue; wants true black + neon, first impression at Awwwards level.
- Research basis:
  - **Dragonfly Redux** (Studio Freight, SOTD 7/2026): pure #000 + ONE hot accent
    (#FA4C14), hero-scroll, ASCII hover signature, GSAP+WebGL, restraint.
  - **21 Hours on the Moon** (Studio 28K + Set Snail, SOTD): #060B0B + warm cream
    #FFF3EA two-color world; chaptered WebGL storytelling; hover-driven reveals;
    documentary typography; sound-level polish.
  - **x.ai/Grok** (extraction already in the founder's playbook §3.3): near-black
    void, luminous type, `[ BRACKET ]` mono eyebrows, one accent, ghost pills,
    horizon glow, a persistent visual that stays with you.
  - **Lambda GPU cloud** (ClusterMAX review): their win = fast, simple on-demand
    instance flow; their loss = console sprawl. Lesson for our dashboard: ONE
    obvious primary action per page + Factory-style live telemetry, no sprawl.
  - **Playbook failure table**: neon-everywhere reads "AI game"; template recolors
    read "basic". Neon must be ONE surgical signal on a monochrome base.

## The concept (one defended idea, hero to footer)

**NIGHT HIVE.** Every surface is the world at night: a true-black field of dark
rooms. A GPU coming online is a **warm amber window lighting up**. The story
(Asha/Rohan, 2:47 a.m.) already lives in dark rooms — the visual system now IS the
story. Honey = amber = vintage phosphor terminals: the hive metaphor, the terminal
brand, and the night-city metaphor collapse into one color.

**Signature interaction (exactly one):** *your cursor is the introduction* — on the
landing's persistent hive field, sleeping nodes ignite warm as the cursor passes.
The product introduces rooms to each other; so does your mouse.

**Persistent stage (the x.ai move):** ONE fixed WebGL hive field behind the entire
landing. Scroll doesn't swap scenes; it changes the field's *state of wakefulness*
per chapter (asleep → stirring → introduced → 2:47 a.m. fully alight → dimmed for
honesty → split glow at the fork). DOM chapters scroll over it like film titles.

## Palette (token values only — token NAMES unchanged, so all 3 apps re-skin)

```
bg #050505 · bg-2 #000000 · panel #0D0D0C · panel-2 #131312 · panel-3 #1A1A18
line #222220 · line-strong #31312E            (pure warm-neutral grays, zero blue)
fg #F5F2EC (warm cream — the 21hrs move) · muted #A8A49A · faint #6E6A62
accent   #FFB300  hive amber — THE signal (CTAs, live states, ignition, focus)
accent-2 #FF7A00  ember (gradient depth only)
accent-3 #FFD75E  honeylight (gradient end, sparks)
accent-fg #1A1200 dark ink ON amber fills (never white-on-amber)
ok #3FB984 · warn #E0763C (pushed red-ward, clear of accent) · danger #E5575C
```
Accent discipline: chrome monochrome; amber appears surgically. No third hue in
marketing chrome (cyan demoted out of the triad; terminals may keep one accent tok).

## Type & voice

- **Display voice = JetBrains Mono** (hero, chapter titles, pull-lines, stats) —
  tight tracking, the terminal-native "documentary" voice (21hrs vintage-type move,
  playbook "mono display voice"). Body stays Inter. Both already self-hosted.
- Eyebrows become true `[ bracket ]` mono labels (playbook/Grok).
- Blinking caret `_` after the hero headline.

## Motion language

- **Lenis** smooth scroll (Studio Freight feel), landing only, killed under
  reduced-motion. GSAP stays for hero intro; IO reveals stay.
- Cursor ignition on the field; scramble-decode hover on fork-door titles and
  primary CTAs (the Dragonfly ASCII-hover, translated to terminal glyphs).
- Grain overlay (existing nh-noise) at ~3% fixed over the landing; footer horizon
  glow (amber). Everything else = restraint.

## Implementation phases

- **P0 tokens**: rewrite `web/packages/ui/src/theme.css` values (names stable);
  hive canvas reads colors from CSS custom properties (single source of truth).
- **P1 chrome**: buttons → pill (solid amber + dark ink / ghost), section-label
  brackets, trust-box restyle (white-hairline sincerity, not warn-amber), logo
  gradient → amber family across all landing pages + shared Logo component.
- **P2 landing**: fixed hive stage + chapter wakefulness driver + cursor
  ignition + caret + lenis + grain + horizon; hero re-set in display mono.
- **P3 story chapters**: reskin to Night Hive (amber pull-line accents, plainest
  ch5, ghost-pill fork doors + scramble hover).
- **P4 other landing pages**: token inheritance + logo/gradient sweeps + visual
  QA of pricing/hosts/start-hosting/terms.
- **P5 dashboard + hostapp**: rebuild on new tokens (shared theme.css does the
  reskin); verify bundle must-say tests still pass; Lambda/Factory telemetry
  deep-work is **Phase B, after founder checkpoint** (playbook §9.4).
- **P6 verification**: vite builds green ×3 · sync outputs (site/, webdist,
  hostapp ui/dist) · check-copy + self-test · check-links · check-verbatim ·
  check-gates preview · dashboard must-say grep · reduced-motion + no-JS sanity.

## Files

Edit: `web/packages/ui/src/theme.css` (tokens) · `web/packages/ui/src/components/Logo.tsx`
· `web/apps/landing/src/styles.css` · `web/apps/landing/src/main.ts` ·
`web/apps/landing/src/hive/hive.ts` · `web/apps/landing/index.html` (+ hex sweeps in
`pricing/hosts/start-hosting/terms` index.html) · `web/apps/landing/package.json` (lenis).
Reuse: all locked copy, FAQ, pricing markup, nav/footer contract, story structure.

## Verification

Builds green; all four site gates green; `qa/e2e` dashboard bundle must-says
present in new webdist; no banned words introduced; nav contract + nh-<short8> +
verbatim trust box intact; reduced-motion static; content readable no-JS.

## Out of scope / risks

- Presentation only — zero logic/API/`/v1` changes; dashboard IA rework = Phase B.
- Risk: amber vs warn confusion → warn pushed to #E0763C and trust box de-ambered.
- Risk: mono display at 7xl on tiny phones → clamp + tracking tuned at sm.
- Playbook checkpoint honored: Phase B (dashboard deep telemetry, sound design,
  ASCII-image effects beyond CTAs) awaits founder verdict on Phase A.

## Plan self-review (against founder's asks)

✓ black not blue-coded · ✓ neon, but surgical (playbook failure #1 avoided)
✓ Dragonfly first impression (black+one-hot-accent, hero scroll, hover signature)
✓ 21hrs (chaptered persistent-canvas storytelling, warm cream on black, hover)
✓ x.ai/Grok (void, luminous type, brackets, ghost pills, horizon, persistent stage)
✓ story smartly merged (the field's wakefulness IS the story's arc)
✓ Lambda lesson queued for dashboards without breaking contracts now
Improved during review: single persistent canvas replaces two per-section canvases
(perf + the "stays constant" ask); cyan removed from triad (was still "blue-coded");
trust box de-ambered so the signal color never cries wolf.
