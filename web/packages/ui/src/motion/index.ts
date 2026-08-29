// NodeHive motion layer — gsap + ScrollTrigger + Lenis, gated behind the
// Phase 0 style-src relaxation (see docs/DESIGN-SYSTEM.md "Motion stack").
// This module is the one place ScrollTrigger gets registered and Lenis gets
// wired to GSAP's ticker, so every app does it once, the documented way.
import { gsap } from "gsap";
import { ScrollTrigger } from "gsap/ScrollTrigger";
import Lenis from "lenis";

let registered = false;

export function ensureGsapScrollTrigger(): typeof gsap {
  if (!registered) {
    gsap.registerPlugin(ScrollTrigger);
    registered = true;
  }
  return gsap;
}

export { gsap, ScrollTrigger, Lenis };

export interface SmoothScrollHandle {
  lenis: Lenis;
  destroy(): void;
}

/**
 * Mounts Lenis and syncs it to GSAP's ticker/ScrollTrigger (the documented
 * Lenis+GSAP integration). Callers must check prefers-reduced-motion
 * themselves before calling this — Lenis's eased scroll is itself a motion
 * effect, so reduced-motion visitors should keep native scroll instead.
 */
export function createSmoothScroll(): SmoothScrollHandle {
  const lenis = new Lenis({ autoRaf: false });
  const g = ensureGsapScrollTrigger();
  lenis.on("scroll", ScrollTrigger.update);
  const tick = (time: number) => {
    lenis.raf(time * 1000);
  };
  g.ticker.add(tick);
  g.ticker.lagSmoothing(0);
  return {
    lenis,
    destroy() {
      g.ticker.remove(tick);
      lenis.destroy();
    },
  };
}
