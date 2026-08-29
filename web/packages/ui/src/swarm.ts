// Swarm Field - vanilla Canvas 2D, framework-agnostic (DESIGN-SYSTEM.md section 6).
// The signature interaction: hosts as points + hairline links, amber only on live
// nodes, rippling toward the cursor. CSP-safe: no inline styles, sizing via attrs.

import { readThemeRGB } from "./theme-color";

export interface SwarmOptions {
  // Override the auto-detected node count tier.
  nodeCount?: number;
  // Max neighbor distance (px, CSS space) at which a link is drawn.
  linkDistance?: number;
  // Radius (px) around the pointer that attracts + ignites nodes.
  ignitionRadius?: number;
  // Fraction of nodes rendered as live amber (0..1).
  liveFraction?: number;
}

interface Node {
  x: number;
  y: number;
  vx: number;
  vy: number;
  r: number;
  live: boolean;
}

type Tier = "desktop" | "tablet" | "mobile" | "lowPower";

// ---- Palette fallbacks (SSR/no-DOM only) ----
// The live palette is read from theme.css at init inside createSwarm, via
// readThemeRGB — these tuples are the backstop for when that read can't run,
// not a source of truth. Keep in sync with theme.css if you touch it.
const FALLBACK_INK: [number, number, number] = [244, 245, 246]; // --color-ink (v5 dark)
const FALLBACK_AMBER: [number, number, number] = [255, 179, 0]; // --color-amber

const NODE_COUNT: Record<Tier, number> = {
  desktop: 90,
  tablet: 55,
  mobile: 36,
  lowPower: 24,
};

function detectTier(): Tier {
  if (typeof window === "undefined") return "mobile";
  const coarse =
    typeof window.matchMedia === "function" &&
    window.matchMedia("(pointer: coarse)").matches;
  const cores =
    typeof navigator !== "undefined" && navigator.hardwareConcurrency
      ? navigator.hardwareConcurrency
      : 4;
  const w = window.innerWidth;

  if (cores <= 4 && (coarse || w < 700)) return "lowPower";
  if (w < 700) return "mobile";
  if (w < 1100 || coarse) return "tablet";
  return "desktop";
}

function prefersReducedMotion(): boolean {
  return (
    typeof window !== "undefined" &&
    typeof window.matchMedia === "function" &&
    window.matchMedia("(prefers-reduced-motion: reduce)").matches
  );
}

export function createSwarm(
  canvas: HTMLCanvasElement,
  opts: SwarmOptions = {},
): { destroy(): void } {
  const ctx = canvas.getContext("2d");
  if (!ctx) {
    return { destroy() {} };
  }

  // Bridge: read the live theme tokens rather than the hardcoded fallbacks,
  // so a future palette change propagates automatically instead of silently
  // desyncing like the old GRAPHITE/LINK hex literals once did.
  const [inkR, inkG, inkB] = readThemeRGB("--color-ink", FALLBACK_INK);
  const [amberR, amberG, amberB] = readThemeRGB("--color-amber", FALLBACK_AMBER);
  const GRAPHITE = `rgba(${inkR},${inkG},${inkB},0.30)`;
  const LINK = `rgba(${inkR},${inkG},${inkB},0.08)`;
  const AMBER = `rgb(${amberR},${amberG},${amberB})`;
  const AMBER_SOFT = `rgba(${amberR},${amberG},${amberB},`;

  const tier = detectTier();
  const lowPower = tier === "lowPower";
  const count = opts.nodeCount ?? NODE_COUNT[tier];
  const linkDistance = opts.linkDistance ?? (tier === "desktop" ? 130 : 110);
  const ignitionRadius = opts.ignitionRadius ?? 150;
  const liveFraction = opts.liveFraction ?? 0.08;
  const linkDistSq = linkDistance * linkDistance;

  const dprCap = lowPower ? 1.5 : 2;
  let dpr = Math.min(
    typeof window !== "undefined" ? window.devicePixelRatio || 1 : 1,
    dprCap,
  );

  let width = 0;
  let height = 0;
  let nodes: Node[] = [];

  const pointer = { x: -9999, y: -9999, active: false };
  let rafId = 0;
  let running = false;
  let visible = true;
  let onScreen = true;
  const reduced = prefersReducedMotion();

  function seed() {
    nodes = [];
    for (let i = 0; i < count; i++) {
      nodes.push({
        x: Math.random() * width,
        y: Math.random() * height,
        vx: (Math.random() - 0.5) * 0.12,
        vy: (Math.random() - 0.5) * 0.12,
        r: 1.1 + Math.random() * 1.3,
        live: Math.random() < liveFraction,
      });
    }
    // Guarantee at least a couple of live nodes on tiny fields.
    if (!nodes.some((n) => n.live) && nodes.length > 0) {
      nodes[0].live = true;
    }
  }

  function resize() {
    const rect = canvas.getBoundingClientRect();
    width = Math.max(1, Math.round(rect.width));
    height = Math.max(1, Math.round(rect.height));
    dpr = Math.min(
      typeof window !== "undefined" ? window.devicePixelRatio || 1 : 1,
      dprCap,
    );
    // Size the backing store via attributes (NOT inline style; CSS class scales it).
    canvas.width = Math.round(width * dpr);
    canvas.height = Math.round(height * dpr);
    ctx!.setTransform(dpr, 0, 0, dpr, 0, 0);
  }

  function step() {
    for (const n of nodes) {
      n.x += n.vx;
      n.y += n.vy;

      // Wrap softly at edges.
      if (n.x < -20) n.x = width + 20;
      else if (n.x > width + 20) n.x = -20;
      if (n.y < -20) n.y = height + 20;
      else if (n.y > height + 20) n.y = -20;

      // Pointer attraction (gentle).
      if (pointer.active) {
        const dx = pointer.x - n.x;
        const dy = pointer.y - n.y;
        const d2 = dx * dx + dy * dy;
        if (d2 < ignitionRadius * ignitionRadius && d2 > 1) {
          const d = Math.sqrt(d2);
          const pull = (1 - d / ignitionRadius) * 0.06;
          n.vx += (dx / d) * pull;
          n.vy += (dy / d) * pull;
        }
      }

      // Damping keeps drift ambient, never runaway.
      n.vx *= 0.985;
      n.vy *= 0.985;
      // Maintain a slow floor of motion.
      const sp = Math.hypot(n.vx, n.vy);
      if (sp < 0.03) {
        n.vx += (Math.random() - 0.5) * 0.02;
        n.vy += (Math.random() - 0.5) * 0.02;
      }
    }
  }

  function draw() {
    ctx!.clearRect(0, 0, width, height);

    // Links first (behind nodes).
    ctx!.lineWidth = 1;
    ctx!.strokeStyle = LINK;
    for (let i = 0; i < nodes.length; i++) {
      const a = nodes[i];
      for (let j = i + 1; j < nodes.length; j++) {
        const b = nodes[j];
        const dx = a.x - b.x;
        const dy = a.y - b.y;
        const d2 = dx * dx + dy * dy;
        if (d2 < linkDistSq) {
          const t = 1 - d2 / linkDistSq;
          ctx!.globalAlpha = t * 0.9;
          ctx!.beginPath();
          ctx!.moveTo(a.x, a.y);
          ctx!.lineTo(b.x, b.y);
          ctx!.stroke();
        }
      }
    }
    ctx!.globalAlpha = 1;

    // Ignition glow near the cursor.
    if (pointer.active) {
      const grad = ctx!.createRadialGradient(
        pointer.x,
        pointer.y,
        0,
        pointer.x,
        pointer.y,
        ignitionRadius,
      );
      grad.addColorStop(0, AMBER_SOFT + "0.12)");
      grad.addColorStop(1, AMBER_SOFT + "0)");
      ctx!.fillStyle = grad;
      ctx!.beginPath();
      ctx!.arc(pointer.x, pointer.y, ignitionRadius, 0, Math.PI * 2);
      ctx!.fill();
    }

    // Nodes.
    for (const n of nodes) {
      let live = n.live;
      // Nodes near the pointer also ignite amber.
      if (pointer.active) {
        const dx = pointer.x - n.x;
        const dy = pointer.y - n.y;
        if (dx * dx + dy * dy < (ignitionRadius * 0.55) ** 2) live = true;
      }

      if (live) {
        // Soft halo.
        const halo = ctx!.createRadialGradient(
          n.x,
          n.y,
          0,
          n.x,
          n.y,
          n.r * 5,
        );
        halo.addColorStop(0, AMBER_SOFT + "0.35)");
        halo.addColorStop(1, AMBER_SOFT + "0)");
        ctx!.fillStyle = halo;
        ctx!.beginPath();
        ctx!.arc(n.x, n.y, n.r * 5, 0, Math.PI * 2);
        ctx!.fill();

        ctx!.fillStyle = AMBER;
      } else {
        ctx!.fillStyle = GRAPHITE;
      }
      ctx!.beginPath();
      ctx!.arc(n.x, n.y, n.r, 0, Math.PI * 2);
      ctx!.fill();
    }
  }

  function frame() {
    if (!running) return;
    step();
    draw();
    rafId = window.requestAnimationFrame(frame);
  }

  function start() {
    if (running || reduced) return;
    if (!visible || !onScreen) return;
    running = true;
    rafId = window.requestAnimationFrame(frame);
  }

  function stop() {
    running = false;
    if (rafId) {
      window.cancelAnimationFrame(rafId);
      rafId = 0;
    }
  }

  // ---- Listeners ----
  function onPointerMove(e: PointerEvent) {
    const rect = canvas.getBoundingClientRect();
    pointer.x = e.clientX - rect.left;
    pointer.y = e.clientY - rect.top;
    pointer.active = true;
  }
  function onPointerLeave() {
    pointer.active = false;
    pointer.x = -9999;
    pointer.y = -9999;
  }
  function onVisibility() {
    visible = document.visibilityState === "visible";
    if (visible) start();
    else stop();
  }
  function onResize() {
    resize();
    // Redistribute nodes proportionally is overkill; a static reseed keeps density.
    if (reduced) {
      draw();
    }
  }

  const io =
    typeof IntersectionObserver !== "undefined"
      ? new IntersectionObserver(
          (entries) => {
            onScreen = entries[0]?.isIntersecting ?? true;
            if (onScreen) start();
            else stop();
          },
          { threshold: 0 },
        )
      : null;

  // ---- Init ----
  resize();
  seed();

  window.addEventListener("resize", onResize, { passive: true });
  canvas.addEventListener("pointermove", onPointerMove, { passive: true });
  canvas.addEventListener("pointerleave", onPointerLeave, { passive: true });
  document.addEventListener("visibilitychange", onVisibility);
  if (io) io.observe(canvas);

  if (reduced) {
    // Render exactly one static frame, still amber-dotted.
    draw();
  } else {
    start();
  }

  return {
    destroy() {
      stop();
      window.removeEventListener("resize", onResize);
      canvas.removeEventListener("pointermove", onPointerMove);
      canvas.removeEventListener("pointerleave", onPointerLeave);
      document.removeEventListener("visibilitychange", onVisibility);
      if (io) io.disconnect();
      nodes = [];
    },
  };
}
