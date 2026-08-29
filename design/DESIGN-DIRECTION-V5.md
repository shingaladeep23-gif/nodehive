# NodeHive v5 — "Night Hive" Design Direction

**Status:** founder-approved 2026-08-28 (palette decision made in session).
**Supersedes:** v4 "Clinical Light" as the *surface palette*. Does **not** supersede the
type scale, spacing system, hairline discipline, or the no-shadow rule — those survive.

---

## 0. What the research actually found

Recorded honestly, because two of these are corrections to the brief:

- **Lambda has no published DESIGN.md.** The getdesign.md collection returns *"DESIGN NOT
  FOUND"* for it. Verified, not assumed.
- **xAI has an entry**, but the public page is a teaser; the spec itself only arrives by
  running `npx getdesign@latest add x.ai`. That is executing an unvetted third-party
  package into this repo, so it was **not** run. The page also states it is an independent
  analysis, *not* official xAI documentation — so it would have been someone's reading of
  the site, not a primary source.
- **What is directly observable** from lambda.ai: dark canvas, white type, generous vertical
  rhythm, numbered value blocks (01–04), hardware imagery as the hero object, sparing
  high-contrast CTAs, and near-zero ornament. The authority comes from *restraint*, not
  decoration.
- **xAI/Grok's character**, as described by that analysis: "stark monochrome, futuristic
  minimalism" — high contrast, geometric precision, minimal expression over decoration.

**The lesson both share, and the one thing to actually copy:** they are *quiet* pages that
feel expensive. The drama is in contrast, scale and motion — never in clutter. An
animation-heavy page that is also busy will read as cheap. Ours must be heavy in *motion*
and austere in *content*.

---

## 1. Palette — dark, one accent

Change these in **`web/packages/ui/src/theme.css`** only. It is the single source of truth
and all three apps inherit it.

```
--color-canvas    #08090a   near-black page ground
--color-panel     #101113   raised surface
--color-panel-2   #16181b   secondary surface / hover
--color-ink       #f4f5f6   primary text
--color-muted     #9aa0a6   secondary text
--color-faint     #82878e   tertiary / captions
                            CORRECTED 2026-08-28. This doc originally said #6b7076, which
                            measures 3.99:1 on canvas and 3.56:1 on panel-2 — it FAILED the
                            4.5:1 gate set later in this same document. Caught by
                            frontend-eng during FE-V5-1. `faint` is caption/eyebrow sized,
                            so the small-text 4.5:1 floor applies, not the 3:1 large-text
                            one. #82878e measures 5.51:1 / 4.92:1 and clears it.
--color-line      rgba(255,255,255,0.10)
--color-line-strong rgba(255,255,255,0.16)
--color-amber     #ffb300   THE accent, unchanged
--color-amber-2   #ff9500
--color-on-amber  #1a1200   text on amber fills, unchanged
```

**Token that will break and must be reworked, not just re-valued:** `--color-amber-ink`
(`#8a5300`) is a *darkened* amber for legibility on a light canvas. On near-black it is
nearly invisible. On dark it must become a *lightened* amber — start `#ffc94d` — and every
current usage must be re-checked, not blind-replaced.

**Semantic states** need the same treatment: `--color-ok/warn/danger` were picked against
white. Re-pick against `#08090a` and keep the `-dim` variants as low-alpha washes of the new
values.

**Contrast floor:** every text/background pair ships at **≥ 4.5:1**, large display type
≥ 3:1. `#f4f5f6` on `#08090a` ≈ 18:1 and `#9aa0a6` ≈ 8:1, so the defaults are safe — the
risk is amber-on-dark for *small* text and the semantic colors. Measure, don't eyeball.

---

## 2. Motion — heavy, but principled

The founder asked for animation-heavy. That is granted for the **landing page**. It is
*not* granted for the dashboard (§4).

**Hard constraint that shapes everything:** CSP is `script-src 'self'`. **No CDN.** No
GSAP-from-a-script-tag. Everything bundles through `@nodehive/ui/motion`. `style-src`
permits `'unsafe-inline'` specifically so GSAP/Lenis/three.js can mutate inline styles.

Layers, in order of preference:

1. **Native CSS scroll-driven animation** (`animation-timeline: view()/scroll()`) for
   entrances, reveals and staggers. Free, interruptible, no JS on the main thread.
2. **GSAP ScrollTrigger + Lenis** (bundled) for scroll-*scrubbed* choreography — pinned
   sections, sequences that must track scroll position exactly.
3. **WebGL2 / three.js** for the hero field only. Dark is where this finally pays off:
   an amber flowfield or particle hive on near-black is the single highest-impact element
   on the page, and it was fighting the light canvas before.

**Non-negotiables:**
- `prefers-reduced-motion: reduce` → all scroll-scrubbed and looping motion stops. The page
  must be fully usable and still handsome as a static document.
- Pause WebGL when the tab is hidden or the canvas is off-screen. Never burn a visitor's GPU
  — for *this* product, of all products, that is a credibility issue, not just a perf one.
- Respect a DPR cap. Uncapped DPR on a 4K screen is how a "premium" page drops frames.
- **Lenis breaks in-page anchors** — a known gotcha here. Any `#anchor` must be wired
  through Lenis's own scroll-to, and must be tested, not assumed.

**Taste rule:** motion should explain the product. Idle hardware waking up, work flowing to
a machine, a GPU being sealed off. Decorative motion that says nothing is the exact "slop"
signature we are trying to avoid.

---

## 3. Landing page structure

Keep the honest, story-led spine that already exists. This is a **visual and motion**
rebuild, not a copy rewrite — see §5 for what must not move.

1. **Hero** — WebGL amber field on near-black. One sentence, one CTA. Nothing else.
2. **The offer, in numbers** — borrow Lambda's numbered blocks (01–04). Large numerals,
   hairline rules, enormous whitespace.
3. **How it works** — three steps, scroll-scrubbed. The one place a pinned sequence earns
   its cost.
4. **The two doors** — dedicated Linux rig *first*, Windows self-serve second. **This
   ordering is a founder ruling from 2026-08-27 and must survive the rebuild.**
5. **The honest fine print** — unchanged wording, restyled. On dark it should feel like a
   contract, not a disclaimer.
6. **Final CTA** — one line, one button.

---

## 4. Dashboard — the opposite discipline

The founder's words: *"simple plus aesthetic… really really easy for our users to know how
to use it."* That is a **legibility** brief, not an animation brief.

- **Motion budget: near zero.** Transitions ≤ 150ms on state changes, and nothing that
  delays a click. No scroll choreography. No shader. A dashboard that animates is a
  dashboard that wastes the operator's time.
- **One primary action per screen**, visually obvious. If a user must hunt for "launch an
  instance", the page has failed regardless of how it looks.
- **Data density is a feature.** Dark + hairlines + monospace numerals suit dense tables
  well. Align numerals right, tabular figures, never centre financial data.
- **State must be unmistakable** — running / paused / stopped / error. This is where amber
  and the semantic colors earn their keep. Colour alone is never the only signal: pair with
  text or icon for accessibility.
- **Empty states carry the onboarding.** A new user's first screen is empty; that is the
  most important screen in the product and usually the least designed.

---

## 5. What must not regress (verify, don't trust)

These are gate-locked or founder-ruled. A visual rebuild that breaks them is a failed
rebuild, however good it looks.

- **The four canary strings** in start-hosting: `Know the Windows isolation status`,
  `proven on Linux`, `not yet verified`, `Home edition cannot enable Hyper-V`.
- **Linux-before-Windows ordering** (founder ruling, 2026-08-27).
- **Copy gates**: `docs/registry/check-copy.sh` (banned words), `check-verbatim.py`
  (locked blocks), `tools/check-links.sh`, `tools/check-gates.sh`.
- **`site/` is build output.** Edit `web/apps/landing/`. Never hand-edit `site/` — a
  rebuild deletes it.
- **The honest fine print and isolation disclosure are founder-reviewed.** Restyle freely;
  do not reword.

---

## 6. Anti-slop checklist

Borrowed from what makes Lambda and xAI read as expensive:

- No drop shadows. Structure with hairlines and tone. *(v4 rule, retained.)*
- No gradient-on-everything. The shader field is the one place gradient lives.
- No more than one accent colour. Amber is it.
- Generous, *uneven* whitespace — rhythm, not padding.
- Type does the work: real scale contrast between hero and body, tight tracking on display.
- If a section needs an illustration to be interesting, the section is wrong.
