# NodeHive Design System — "The Living Hive" (Clinical Light)

> **This is the single source of truth for the frontend rebuild.** Every surface
> (landing, customer dashboard, host desktop app) is built from these tokens and
> primitives. Token *names* are stable across all three apps; values live once in
> `web/packages/ui/src/theme.css`. Do not invent per-app styles. Do not deviate
> from the palette, type, radii, or motion rules below without updating this file.

---

## 1. Concept (defended hero-to-footer)

**The Living Hive.** NodeHive's product *is* the hero: a worldwide swarm of idle
consumer GPUs that wake when their owners sleep. Every surface is a clean,
instrument-grade window onto that living swarm.

- **One defended idea**, hero to footer.
- **One signature interaction**: the *swarm field* (Section 6) — a live map of
  hosts as points + hairline links, amber only on live nodes, rippling toward the
  cursor. On the light canvas it reads as a precise instrument, never a game.
- **Telemetry as proof** (the Factory move): real metrics rendered as UI —
  metric triads, sparklines, deltas, status tags, activity feeds.
- **Ruthless restraint** (the Augen move): whisper type, one accent, hairline
  borders, zero shadows, huge negative space.

**Direction: clinical light + honey amber.** Rare in GPU/infra (the category is
uniformly dark), so it differentiates on the shelf and dodges the saturated
"dark dev-tool" default.

---

## 2. Palette (light-first). Values are the source of truth.

All colors live in `theme.css` under `@theme`. Never hardcode hex in components —
use the Tailwind token (`bg-canvas`, `text-ink`, `text-amber`, etc.).

| Token | Hex | Role / rules |
|---|---|---|
| `canvas` | `#f2f2f3` | Page background. Neutral-cool off-white (NOT warm cream — warmth comes only from amber). |
| `panel` | `#ffffff` | Elevated cards, nav, inputs. Lifts from canvas by tone alone. |
| `panel-2` | `#fbfbfc` | Secondary raised surface (nested cells). |
| `ink-band` | `#0f1012` | Rare full-bleed dark band (footer, one contrast moment). White text on it. |
| `ink` | `#0f1012` | Primary text (~19:1 on white). |
| `muted` | `#5b5f66` | Secondary text (~6.4:1 on white). |
| `faint` | `#8b9096` | Tertiary/metadata only, never small body (~3.3:1). |
| `line` | `rgba(15,16,18,0.08)` | Hairline borders (the structural element — NOT shadows). |
| `line-strong` | `rgba(15,16,18,0.14)` | Hover/active hairline. |
| `amber` | `#ffb300` | THE accent. Fills, live marks, data strokes, active states. |
| `amber-2` | `#ff9500` | Ember (gradient depth only, used sparingly). |
| `amber-ink` | `#8a5300` | "Burnt honey" — the ONLY amber allowed as text on light (~5.6:1). |
| `on-amber` | `#1a1200` | Dark ink placed ON amber fills. Never white-on-amber. |
| `ok` | `#1f8a54` | Positive state / metric-up. |
| `warn` | `#b5641e` | Caution state. |
| `danger` | `#c0392b` | Error/destructive (~4.9:1 on white). |
| `ok-dim`/`warn-dim`/`danger-dim` | tinted 8% washes | Badge/inline backgrounds for the above. |

**Accent discipline (hard rules):**
- Exactly ONE chromatic accent: amber. Locked across every section of every page.
- Amber is **never body/link text** (fails contrast). Amber = fills (with
  `on-amber`), small marks, live dots, data strokes. For amber-flavored text use
  `amber-ink`.
- Primary CTA = amber fill + `on-amber` text. Links = `ink` with an amber
  underline on hover, or `amber-ink`.
- `ok/warn/danger` are semantic states, not chrome. Do not use them decoratively.

---

## 3. Typography

- **Display + UI/body:** **Schibsted Grotesk Variable** (self-hosted via
  `@fontsource-variable/schibsted-grotesk`). Font-family name:
  `"Schibsted Grotesk Variable"`. Hierarchy comes from **scale + tight negative
  tracking**, not bold. Base weight 400; 500 for emphasis; 300 for whisper display.
- **Mono (instrument voice):** **JetBrains Mono Variable** (already vendored).
  Used ONLY for eyebrows, data values, code, coordinates. Rationed (see anti-slop).
- **Fraunces and Inter are dropped from usage.** (Inter stays in the stack as a
  fallback only.)
- `font-feature-settings` on data: `"tnum"` (tabular numerals) everywhere numbers
  align. `antialiased`, `optimizeLegibility`.

**Scale** (Tailwind `fontSize` tokens; tracking tightens as size grows):

| Token | size / line-height / tracking / weight |
|---|---|
| `hero` | `clamp(2.75rem, 6vw, 5rem)` / 1.02 / -0.03em / 400 |
| `display` | `clamp(2rem, 4vw, 3rem)` / 1.05 / -0.022em / 400 |
| `h1` | 1.75rem / 1.1 / -0.02em / 500 |
| `h2` | 1.375rem / 1.2 / -0.015em / 500 |
| `h3` | 1.125rem / 1.3 / -0.01em / 500 |
| `body` | 1rem (16px) / 1.55 / 400 |
| `small` | 0.875rem / 1.5 / 400 |
| `eyebrow` | 0.6875rem / mono / uppercase / tracking 0.18em / 500 |

Body base is 16px (mobile inputs MUST be 16px to kill iOS zoom).

---

## 4. Space, shape, elevation

- **Spacing scale:** 4 / 8 / 12 / 16 / 24 / 40 / 64 / 96 / 128. Section gap
  96–128 on marketing; 24–40 in app.
- **Radii (ONE locked scale):** control 10px · input 12px · card 20px · panel 28px
  · pill 9999px (buttons are pills). Never mix other radii.
- **Elevation: ZERO shadows.** Depth = tone shift (`panel` on `canvas`) +
  1px hairline. The only allowed "glow" is a subtle amber **focus ring**
  (2px, `amber` at 45%) and nothing else.
- **Hairline rule:** structure comes from 1px `line` borders, never heavy fills.

---

## 5. Motion — and the CSP rule that governs it

**Hard CSP constraint:** production CSP is `script-src 'self'; style-src 'self'`
with **no `'unsafe-inline'`**. Therefore:

- **NO inline `style` attributes anywhere.** They are CSP-blocked. This means
  **NO `framer-motion` / `motion` library** (they inject inline styles). It also
  means no `style={{ '--x': v }}` dynamic CSS vars.
- **Motion = CSS only:** keyframes + transitions defined in the bundled
  stylesheet, toggled by adding/removing **classes**. Reveals use
  `IntersectionObserver` to add a class. This is CSP-safe.
- **Dynamic dataviz = SVG geometry attributes** (`points`, `d`, `x`, `height`,
  `stroke-dashoffset`) or **Canvas** — never inline style. Count-ups animate
  `textContent`.
- Fonts self-hosted (no font CDN). Images: `img-src 'self' data:` (data-URI SVG
  noise/icons allowed).

**Motion language:** ease-expo `cubic-bezier(0.16, 1, 0.3, 1)`; reveal 0.6–0.8s;
UI transitions fast/base/slow = 140/220/320ms; stagger 0.06s via
`animation-delay` cascades. **Everything honors `prefers-reduced-motion`**
(global CSS kill-switch + logic checks). No gradient-text, no aurora, no glow
decoration, no ring-sweeps. Restraint.

---

## 6. Signature: the Swarm Field (`SwarmField`, Canvas 2D)

A full-bleed Canvas 2D layer behind the landing hero (and a quiet reduced variant
as an app accent). **Canvas 2D, no three.js** — lighter, CSP-trivial, fully
controlled.

- **Nodes:** small dots. Most are graphite `rgba(15,16,18,0.30)`; a few (~8%) are
  "live" amber `#ffb300` with a soft halo. Count is **tier-scaled**: desktop ~90,
  tablet ~55, mobile ~36, low-power ~24.
- **Links:** hairline segments between near neighbors (distance-thresholded),
  `rgba(15,16,18,0.08)`, opacity by proximity. Keep total light.
- **Interaction:** slow ambient drift; the pointer attracts nearby nodes slightly
  and raises an amber glow radius near the cursor (the "ignition"). One signature
  moment — not on every section.
- **Performance:** DPR cap `Math.min(devicePixelRatio, 2)` (1.5 low-power);
  size the canvas via width/height attributes + a CSS class (no inline style);
  pause the rAF loop on `visibilitychange` and when scrolled offscreen; dispose
  listeners on unmount.
- **Reduced motion:** render exactly ONE static frame (no rAF), still amber-dotted.
- **Device profile:** a `useDeviceProfile`-style check (`pointer: coarse` + width +
  `hardwareConcurrency`) chooses the tier once.

---

## 7. Component inventory (`web/packages/ui/src/`)

Build these as the shared primitives. APIs mirror the old set where sensible so
the app pages port cleanly. All CSP-safe (no inline styles).

- `theme.css` — `@theme` tokens + `@layer base` + `@utility` helpers + keyframes.
- `fonts.ts` — imports `@fontsource-variable/schibsted-grotesk` +
  `@fontsource-variable/jetbrains-mono`.
- `cn.ts` — `clsx` + `tailwind-merge`.
- `index.ts` — barrel export.
- **Primitives:** `Button` (pill; variants: primary=amber fill / ghost / quiet;
  real focus ring; `:active` translate-y), `Card`, `Panel`, `Bento`/`BentoCell`
  (CSS-grid mixed spans), `Stat` (label + big tnum value + optional delta),
  `Sparkline` (inline SVG trend, amber/graphite stroke), `AnimatedNumber`
  (tnum count-up via textContent + IntersectionObserver), `StatusTag`
  (`● live` / state pills), `Badge`, `TagChip`, `Field`/`Input` (label ABOVE,
  helper/error below, 44px tall, 16px font), `Table` (hairline rows, no zebra
  shadows), `Modal`, `Drawer` (side panel desktop → bottom sheet mobile),
  `EmptyState`, `Banner`, `Spinner`, `Skeleton` (shimmer via CSS class),
  `CodeBlock`, `Stepper`, `Gauge` (SVG arc), `Reveal` (IO fade/slide),
  `SplitReveal` (per-word/char via CSS stagger), `Logo`, `Eyebrow`
  (mono bracket label), `SwarmField` (Section 6).

---

## 8. Surface architecture + hard contracts (never break)

**Presentation only.** Do NOT touch Go serving, the `/v1` API, `hostreport`, data
logic, or tests. The API seam (`web/apps/dashboard/src/lib/api.ts` types) mirrors
`/v1`; rebuild the client but preserve endpoints + response shapes exactly.

1. **Landing** (`web/apps/landing`) — static Tailwind **MPA** (no React) + one
   bundled TS module for the swarm. Pages kept: `index`, `pricing`, `hosts`,
   `start-hosting`, `terms`. Builds → **`/site`** (Cloudflare Pages). Keep
   `_headers`, `robots.txt`, `sitemap.xml`. `modulePreload.polyfill:false`. No
   inline scripts.
2. **Customer dashboard** (`web/apps/dashboard`) — React SPA (Vite+react+tailwind).
   Builds → **`controlplane/internal/server/webdist`** (`//go:embed all:webdist`).
   Same-origin `/v1`; client routing; calls `GET /v1/me` and routes to `/signin`
   if unauth. Hashed asset filenames. Routes (parity required): `/signin`,
   `/signup`, `/verify-email`, `/activate`, `/instances`, `/instances/new`,
   `/instances/:id`, `/ssh-keys`, `/api-keys`, `/billing`, `/hosts`, `/hosts/:id`,
   `/admin/{hosts,billing,payouts,roles,gateways}` (admin-gated).
3. **Host desktop app** (`web/apps/hostapp`) — React SPA. Builds →
   **`agent/cmd/nodehive-hostapp/ui/dist`** (`//go:embed all:ui/dist`).
   **Fixed asset names** (`assets/app.js`) — do not change the rollup output
   config. `index.html` MUST keep the `__NH_TOKEN__` placeholder in a `<meta>`
   tag; the app reads that token and sends it as `X-NH-Token` (or `?t=`) to
   `/api/check`, `/api/ping` (heartbeat < 90s), `/api/quit` (sendBeacon on close).
   Consumes the `hostreport.View` JSON shape (verdict / host / adapters / blockers
   / notes). Strictest CSP (`default-src 'none'; script-src 'self'; style-src
   'self'; font-src 'self'; img-src 'self' data:; connect-src 'self'`).

**go:embed hazard:** `webdist/` and `ui/dist/` must never be empty or Go won't
compile. They are regenerated by the app builds; a placeholder `index.html` may
sit there during transition.

---

## 9. Anti-slop rules (enforced — these are the "premium vs vibecoded" line)

- **ZERO em-dashes (`—`) or en-dashes (`–`) in any visible copy.** Use periods,
  commas, or hyphens. (Non-negotiable.)
- No gradient-text headlines, no glow/aurora/neon, no ring-sweeps, no noise on
  scrolling containers, no drop shadows, no pure `#000000` chrome.
- One accent locked (amber). One radius scale. One theme (light) — no section
  inverts except the single intentional dark footer/band.
- **Eyebrows rationed:** max ~1 per 3 sections. Not above every heading.
- No decorative status dots except real live/semantic state. No section-number
  eyebrows (`01 / INDEX`), no version labels in hero, no locale/time strips, no
  "Scroll ↓" cues, no fake div "screenshots" (show real UI or real metrics).
- Hero fits the viewport: ≤ 2-line headline, ≤ 20-word subtext, CTA visible, top
  padding ≤ ~6rem. Max 4 text elements in the hero.
- Buttons: primary CTA text on one line, WCAG AA contrast, `:active` feedback.
- Copy: concrete verbs, real numbers (label sample/mock data as such), one voice.

---

## 10. Verification (every surface)

- `tsc --noEmit` clean.
- The app's `npm run build` exits 0; artifacts land in the correct embed/site dir.
- `go build ./...` and `go test ./...` green (embed dirs repopulated).
- No CSP violations: no inline `<script>`, no inline `style` attributes, fonts
  self-hosted, dataviz via SVG-attr/Canvas.
- Responsive at 390 / 820 / 1280; `prefers-reduced-motion` degrades to static.
- Honesty: Canvas/WebGL cannot be screenshotted in-tool; name the exact routes to
  eyeball and the tuning knobs (`theme.css`, the SwarmField tier constants).
