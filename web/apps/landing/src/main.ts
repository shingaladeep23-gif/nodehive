// NodeHive landing - bundled interaction module (vanilla TS, CSP-safe).
// One entry for all five pages: mounts the signature swarm on the hero canvas
// (index only), wires IntersectionObserver reveals, the mobile nav toggle, and
// the copy-command button. No inline scripts, no inline styles.

import "@nodehive/ui/fonts";
import "./styles.css";
import { createSwarm } from "@nodehive/ui/swarm";

const prefersReduced =
  typeof window.matchMedia === "function" &&
  window.matchMedia("(prefers-reduced-motion: reduce)").matches;

// ---- Signature swarm on the hero canvas (index page carries the canvas) ----
function mountSwarm(): void {
  const canvas = document.getElementById("hero-swarm");
  if (!(canvas instanceof HTMLCanvasElement)) return;
  createSwarm(canvas);
}

// ---- Reveal on scroll: add .is-revealed to [data-reveal] as it enters view ----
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
  mountSwarm();
  wireReveals();
  wireNav();
  wireCopy();
}

if (document.readyState === "loading") {
  document.addEventListener("DOMContentLoaded", main, { once: true });
} else {
  main();
}
