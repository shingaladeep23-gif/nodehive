// NodeHive landing - bundled interaction module (vanilla TS, CSP-safe).
// One entry for all five pages: mounts the signature WebGL2 flowfield on the hero
// canvas (index only, swarm is the no-WebGL2 fallback), a quiet gradientField
// divider band, IntersectionObserver reveals (the no-scroll-timeline fallback),
// the mobile nav toggle, and the copy-command button. No inline scripts/styles.

import "@nodehive/ui/fonts";
import "./styles.css";
import { createGLField } from "@nodehive/ui/gl";
import { createSwarm } from "@nodehive/ui/swarm";

const prefersReduced =
  typeof window.matchMedia === "function" &&
  window.matchMedia("(prefers-reduced-motion: reduce)").matches;

// ---- Signature moment: WebGL2 flowfield on the hero canvas (index only) ----
// If WebGL2 is unavailable the same canvas hosts the Canvas-2D swarm instead, so
// there is never a blank box. A failed getContext('webgl2') leaves the canvas
// context-free, so getContext('2d') for the swarm still succeeds.
function mountHeroField(): void {
  const canvas = document.getElementById("hero-field");
  if (!(canvas instanceof HTMLCanvasElement)) return;
  const field = createGLField(canvas, {
    kind: "flowfield",
    ripple: true,
    intensity: 0.9,
  });
  if (!field.supported) createSwarm(canvas);
}

// ---- Quiet gradientField divider band (ambient, no ripple, low intensity) ----
// No fallback needed: if WebGL2 is unavailable the CSS panel background shows.
function mountDividerField(): void {
  const canvas = document.getElementById("divider-field");
  if (!(canvas instanceof HTMLCanvasElement)) return;
  createGLField(canvas, { kind: "gradientField", ripple: false, intensity: 0.3 });
}

// ---- Reveal on scroll (fallback path) ----
// Scroll-driven CSS (.nh-reveal / [data-reveal] timelines in the stylesheet) is
// the primary path. This IntersectionObserver is the @supports-not fallback for
// browsers without animation-timeline; it adds .is-revealed for the CSS transition.
function wireReveals(): void {
  const targets = Array.from(
    document.querySelectorAll<HTMLElement>("[data-reveal]"),
  );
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
  mountHeroField();
  mountDividerField();
  wireReveals();
  wireNav();
  wireCopy();
}

if (document.readyState === "loading") {
  document.addEventListener("DOMContentLoaded", main, { once: true });
} else {
  main();
}
