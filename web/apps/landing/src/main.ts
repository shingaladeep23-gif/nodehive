// NodeHive landing - bundled interaction module (vanilla TS, CSP-safe).
//
// One entry for all five pages. What it mounts:
//   · the hive map on the hero canvas (index only; the Canvas-2D swarm is the
//     no-WebGL fallback, so the hero is never a blank box)
//   · one scroll-scrubbed focal sequence, the chapter four training run
//   · the globe-to-flat-map unroll across the hero stage
//   · the two live chapter instruments (quota wall, idle card)
//   · IntersectionObserver reveals as the no-scroll-timeline fallback
//   · the mobile nav toggle and the copy-command button
//
// Deliberately NOT here any more: the blanket `every section h2 gets a parallax
// nudge` pass from v2. A single identical entrance repeated across every heading
// on every page is animation debt, not choreography, and it was competing with
// the one moment that actually earns scrubbing.
//
// Motion libs mutate inline style= only, which is CSP-legal under style-src
// 'unsafe-inline' (Phase 0, 2026-07-29); script-src 'self' stays locked, so
// there is no inline <script> anywhere.

import "@nodehive/ui/fonts";
import "./styles.css";
import { createSwarm } from "@nodehive/ui/swarm";
import type { HiveMapHandle } from "@nodehive/ui/scene";
import type { Lenis } from "@nodehive/ui/motion";
import { wireIdle, wireQuota, wireRun } from "./chapters";

const prefersReduced =
  typeof window.matchMedia === "function" &&
  window.matchMedia("(prefers-reduced-motion: reduce)").matches;

let heroMap: HiveMapHandle | null = null;

// ---- Signature moment: the hive map on the hero canvas (index only) ------
// three.js is dynamically imported and only reached when a hero canvas exists,
// so pricing/hosts/start-hosting/terms never pay for the scene library.
async function mountHeroField(): Promise<void> {
  const canvas = document.getElementById("hero-field");
  if (!(canvas instanceof HTMLCanvasElement)) return;
  const { createHiveMap } = await import("@nodehive/ui/scene");
  const map = createHiveMap(canvas, { intensity: 0.95 });
  if (map.supported) {
    heroMap = map;
    return;
  }
  createSwarm(canvas);
}

// ---- Reveal on scroll (fallback path) ----
// Scroll-driven CSS ([data-reveal] timelines in the stylesheet) is the primary
// path. This IntersectionObserver is the @supports-not fallback for browsers
// without animation-timeline; it adds .is-revealed for the CSS transition.
function wireReveals(): void {
  const targets = Array.from(document.querySelectorAll<HTMLElement>("[data-reveal]"));
  if (targets.length === 0) return;

  // Reduced motion (or no IO support): reveal everything immediately.
  if (prefersReduced || typeof IntersectionObserver === "undefined") {
    for (const el of targets) el.classList.add("is-revealed");
    return;
  }

  const io = new IntersectionObserver(
    (entries, obs) => {
      for (const entry of entries) {
        if (entry.isIntersecting) {
          entry.target.classList.add("is-revealed");
          obs.unobserve(entry.target);
        }
      }
    },
    { rootMargin: "0px 0px -10% 0px", threshold: 0.05 },
  );
  for (const el of targets) io.observe(el);
}

// ---- The hero stage: globe unrolls into a flat world map ----
// Scrubbed across the hero stage (hero copy + proof strip) rather than the whole
// document, so the unroll finishes while the map is still on screen instead of
// completing somewhere in chapter three where nobody can see it.
function wireHeroStage(gsap: typeof import("gsap").gsap): void {
  const map = heroMap;
  const stage = document.getElementById("hero-stage");
  if (!map || !stage) return;
  gsap.to(
    {},
    {
      scrollTrigger: {
        trigger: stage,
        start: "top top",
        end: "bottom center",
        scrub: 0.4,
        onUpdate: (self) => map.setScroll(self.progress),
      },
    },
  );
}

// ---- In-page anchors, routed through Lenis ----
// Lenis owns scroll position once mounted, so a native anchor jump (chapter
// rail, any #href) fights it and lands in the wrong place. Every in-page
// anchor must go through lenis.scrollTo instead of the browser default.
function wireAnchors(lenis: Lenis): void {
  document.addEventListener("click", (e) => {
    const target = (e.target as HTMLElement | null)?.closest<HTMLAnchorElement>('a[href^="#"]');
    if (!target) return;
    const id = target.getAttribute("href");
    if (!id || id === "#") return;
    const dest = document.querySelector(id);
    if (!dest) return;
    e.preventDefault();
    lenis.scrollTo(dest as HTMLElement);
  });
}

// ---- GSAP ScrollTrigger + Lenis: the two scrubbed moments ----
// CSS animation-timeline stays the default and the reduced-motion fallback for
// every entrance on the site. GSAP is reserved for the two things CSS cannot
// express: driving the WebGL scene from scroll, and scrubbing the training run's
// data. Skipped entirely under reduced motion — reduced-motion visitors keep
// native anchor jumps too, since Lenis's own eased scroll is a motion effect.
async function mountScrollChoreography(): Promise<void> {
  if (prefersReduced) return;
  const { ensureGsapScrollTrigger, createSmoothScroll } = await import("@nodehive/ui/motion");
  const gsap = ensureGsapScrollTrigger();
  const { lenis } = createSmoothScroll();
  wireAnchors(lenis);
  wireHeroStage(gsap);
  wireRun(gsap);
}

// ---- Mobile nav toggle ----
function wireNav(): void {
  const toggle = document.getElementById("nav-toggle");
  const menu = document.getElementById("nav-menu");
  if (!toggle || !menu) return;
  toggle.addEventListener("click", () => {
    const open = menu.classList.toggle("is-open");
    toggle.setAttribute("aria-expanded", open ? "true" : "false");
  });
}

// ---- Copy-command buttons ([data-copy="#selector"]) ----
function wireCopy(): void {
  const buttons = document.querySelectorAll<HTMLElement>("[data-copy]");
  for (const btn of Array.from(buttons)) {
    btn.addEventListener("click", () => {
      const sel = btn.getAttribute("data-copy");
      if (!sel) return;
      const src = document.querySelector(sel);
      const text = src?.textContent?.trim();
      if (!text || !navigator.clipboard) return;
      void navigator.clipboard.writeText(text).then(() => {
        const prev = btn.textContent;
        btn.textContent = "copied";
        window.setTimeout(() => {
          btn.textContent = prev;
        }, 1400);
      });
    });
  }
}

function main(): void {
  const heroReady = mountHeroField();
  wireReveals();
  wireNav();
  wireCopy();
  // The chapter instruments are truthful without motion, so they run even under
  // reduced motion: a live clock is information, not an animation.
  wireQuota();
  wireIdle();
  void heroReady.then(mountScrollChoreography);
}

if (document.readyState === "loading") {
  document.addEventListener("DOMContentLoaded", main, { once: true });
} else {
  main();
}
