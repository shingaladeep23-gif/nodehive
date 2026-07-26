import "@nodehive/ui/fonts";
import "@fontsource-variable/fraunces";
import "./styles.css";

const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;

// Story enhancements key off this class: without JS (or with reduced motion)
// every line of the story is simply visible. CSS never hides content first.
if (!reducedMotion) document.documentElement.classList.add("js-anim");

// ---------------------------------------------------------------------------
// Reading progress bar. Positional (like a scrollbar), so it stays active
// under reduced motion; transform-only, set via CSSOM (CSP-safe).
// ---------------------------------------------------------------------------
const progressFill = document.getElementById("story-progress-fill");
if (progressFill) {
  let ticking = false;
  const update = () => {
    ticking = false;
    const doc = document.documentElement;
    const max = doc.scrollHeight - doc.clientHeight;
    const p = max > 0 ? Math.min(window.scrollY / max, 1) : 0;
    progressFill.style.transform = `scaleX(${p})`;
  };
  window.addEventListener(
    "scroll",
    () => {
      if (!ticking) {
        ticking = true;
        requestAnimationFrame(update);
      }
    },
    { passive: true },
  );
  update();
}

// ---------------------------------------------------------------------------
// Chapter-four terminal: reveal lines one by one when it scrolls into view.
// Only wired when html.js-anim is set — otherwise the lines are static text.
// ---------------------------------------------------------------------------
if (!reducedMotion) {
  const typeIO = new IntersectionObserver(
    (entries) => {
      for (const e of entries) {
        if (!e.isIntersecting) continue;
        typeIO.unobserve(e.target);
        e.target.querySelectorAll<HTMLElement>(".story-line").forEach((line, i) => {
          setTimeout(() => line.classList.add("shown"), 250 + i * 420);
        });
      }
    },
    { rootMargin: "0px 0px -15% 0px" },
  );
  for (const el of document.querySelectorAll(".story-typing")) typeIO.observe(el);
}

// ---------------------------------------------------------------------------
// Mobile navigation toggle
// ---------------------------------------------------------------------------
const navToggle = document.getElementById("nav-toggle");
const navMenu = document.getElementById("nav-menu");
navToggle?.addEventListener("click", () => {
  const nowOpen = navMenu?.classList.toggle("hidden") === false;
  navToggle.setAttribute("aria-expanded", String(nowOpen));
});
navMenu?.querySelectorAll("a").forEach((a) =>
  a.addEventListener("click", () => {
    navMenu.classList.add("hidden");
    navToggle?.setAttribute("aria-expanded", "false");
  }),
);

// ---------------------------------------------------------------------------
// Copy buttons on terminal blocks
// ---------------------------------------------------------------------------
for (const btn of document.querySelectorAll<HTMLButtonElement>("[data-copy]")) {
  btn.addEventListener("click", async () => {
    const target = document.querySelector(btn.dataset.copy!);
    if (!target?.textContent) return;
    try {
      await navigator.clipboard.writeText(target.textContent.trim());
      const prev = btn.textContent;
      btn.textContent = "copied";
      setTimeout(() => (btn.textContent = prev), 1500);
    } catch {
      /* clipboard blocked — ignore */
    }
  });
}

// ---------------------------------------------------------------------------
// Scroll reveal (IntersectionObserver) with per-group stagger.
// CSS handles the transition; prefers-reduced-motion neutralises it.
// ---------------------------------------------------------------------------
document.querySelectorAll<HTMLElement>(".reveal-stagger").forEach((group) => {
  group.querySelectorAll<HTMLElement>("[data-reveal]").forEach((el, i) => {
    el.dataset.revealDelay = String(i * 80);
  });
});

const io = new IntersectionObserver(
  (entries) => {
    for (const e of entries) {
      if (!e.isIntersecting) continue;
      const el = e.target as HTMLElement;
      const delay = Number(el.dataset.revealDelay ?? 0);
      if (delay) el.style.transitionDelay = `${delay}ms`;
      el.classList.add("revealed");
      io.unobserve(el);
    }
  },
  { rootMargin: "0px 0px -8% 0px" },
);
for (const el of document.querySelectorAll("[data-reveal]")) io.observe(el);

// ---------------------------------------------------------------------------
// Hero intro + subtle parallax (GSAP; skipped under reduced-motion).
// GSAP animates via element.style only — safe under `style-src 'self'`.
// ---------------------------------------------------------------------------
if (!reducedMotion) {
  void import("gsap")
    .then(({ gsap }) => {
      const heroBits = gsap.utils.toArray<HTMLElement>("[data-hero]");
      if (heroBits.length) {
        gsap.from(heroBits, {
          opacity: 0,
          y: 20,
          duration: 0.8,
          ease: "expo.out",
          stagger: 0.08,
          delay: 0.05,
          clearProps: "opacity,transform",
        });
      }

      // Gentle parallax on the hero aura as you scroll away from the top.
      const aura = document.querySelector<HTMLElement>("section.isolate .hero-aura");
      if (aura) {
        const setY = gsap.quickTo(aura, "y", { duration: 0.6, ease: "power2.out" });
        window.addEventListener(
          "scroll",
          () => setY(Math.min(window.scrollY, 900) * 0.12),
          { passive: true },
        );
      }
    })
    .catch(() => {
      /* GSAP failed to load — content is already visible, motion is optional */
    });
}

// ---------------------------------------------------------------------------
// Living-hive WebGL hero — lazy-loaded, and only when it can actually run.
// Kept off under reduced-motion / no-WebGL: the CSS aura is the fallback.
// ---------------------------------------------------------------------------
function webglAvailable(): boolean {
  try {
    const c = document.createElement("canvas");
    return !!(
      window.WebGLRenderingContext &&
      (c.getContext("webgl") || c.getContext("experimental-webgl"))
    );
  } catch {
    return false;
  }
}

const hiveCanvas = document.getElementById("hive-canvas") as HTMLCanvasElement | null;
if (hiveCanvas && !reducedMotion && webglAvailable()) {
  void import("./hive/hive")
    .then((m) => {
      const hive = m.initHive(hiveCanvas);
      const stage = hiveCanvas.closest(".hive-stage");

      // The persistent stage's state of wakefulness follows the story:
      // asleep through the problem, blazing at 2:47 a.m., plainest for honesty.
      const modes: Record<string, { o: { spawnMin: number; spawnSpread: number; batchMax: number }; cls?: string }> = {
        ch1: { o: { spawnMin: 0.45, spawnSpread: 0.7, batchMax: 1 } },
        ch2: { o: { spawnMin: 0.55, spawnSpread: 0.8, batchMax: 1 } },
        ch3: { o: { spawnMin: 0.28, spawnSpread: 0.45, batchMax: 1 } },
        ch4: { o: { spawnMin: 0.08, spawnSpread: 0.16, batchMax: 2 }, cls: "stage-blaze" },
        ch5: { o: { spawnMin: 0.7, spawnSpread: 0.8, batchMax: 1 }, cls: "stage-dim" },
        ch6: { o: { spawnMin: 0.2, spawnSpread: 0.35, batchMax: 1 } },
      };
      const chapterIO = new IntersectionObserver(
        (entries) => {
          for (const e of entries) {
            if (!e.isIntersecting) continue;
            const mode = modes[(e.target as HTMLElement).id];
            if (!mode) continue;
            hive.set(mode.o);
            stage?.classList.remove("stage-blaze", "stage-dim");
            if (mode.cls) stage?.classList.add(mode.cls);
          }
        },
        { rootMargin: "-35% 0px -35% 0px" },
      );
      for (const id of Object.keys(modes)) {
        const sec = document.getElementById(id);
        if (sec) chapterIO.observe(sec);
      }
    })
    .catch(() => {
      /* three failed to load — CSS aura remains as the backdrop */
    });
}

// ---------------------------------------------------------------------------
// Scramble-decode hover (the ASCII-hover move, in terminal glyphs) — fork
// doors and other [data-scramble] titles settle back to their true text.
// ---------------------------------------------------------------------------
if (!reducedMotion) {
  const GLYPHS = "▓▒░<>/\\|#$%&@01";
  for (const el of document.querySelectorAll<HTMLElement>("[data-scramble]")) {
    const original = el.textContent ?? "";
    let timer = 0;
    el.addEventListener("mouseenter", () => {
      let frame = 0;
      clearInterval(timer);
      timer = window.setInterval(() => {
        frame++;
        const settled = Math.floor((frame / 12) * original.length);
        el.textContent =
          original.slice(0, settled) +
          original
            .slice(settled)
            .split("")
            .map((c) => (c === " " ? " " : GLYPHS[(Math.random() * GLYPHS.length) | 0]))
            .join("");
        if (settled >= original.length) {
          clearInterval(timer);
          el.textContent = original;
        }
      }, 30);
    });
  }
}
