// The landing page's three chapter instruments.
//
// Each one replaces a static screenshot-shaped block with something that
// demonstrates the chapter instead of describing it. All three follow the same
// contract: the markup ships in its meaningful final state, so with JS off, a
// failed script, or reduced motion, the reader still sees a complete, truthful
// panel. These functions only ever upgrade what is already there.
//
// Motion libs mutate inline style=, legal under style-src 'unsafe-inline'
// (Phase 0). Data-driven geometry still goes through SVG attributes, which is
// both the documented preference and simply the right tool for a polyline.

type Gsap = typeof import("gsap").gsap;

// ---------------------------------------------------------------------------
// Chapter one: the quota wall.
//
// The list ships with all fourteen steps visible, which already makes the point.
// With JS we turn it into a form the reader walks one step at a time until step
// seven, the GPU quota request, refuses to advance. Nobody needs to be told the
// onboarding is hostile once they have hit the wall themselves.
// ---------------------------------------------------------------------------
export function wireQuota(): void {
  const root = document.querySelector<HTMLElement>("[data-quota]");
  if (!root) return;
  const steps = Array.from(root.querySelectorAll<HTMLElement>(".quota-step"));
  const next = root.querySelector<HTMLButtonElement>("[data-quota-next]");
  const hint = root.querySelector<HTMLElement>("[data-quota-hint]");
  const count = root.querySelector<HTMLElement>("[data-quota-count]");
  const wallIndex = steps.findIndex((s) => s.hasAttribute("data-quota-wall"));
  if (steps.length === 0 || !next || !hint || wallIndex < 0) return;

  let shown = 1;
  root.classList.add("is-live");

  const render = () => {
    steps.forEach((step, i) => {
      step.classList.toggle("is-shown", i < shown);
      step.classList.remove("is-blocked");
    });
    if (count) count.textContent = `step ${shown} of ${steps.length}`;

    const blocked = shown > wallIndex;
    if (!blocked) {
      next.disabled = false;
      next.textContent = "Next step";
      hint.textContent = "Walk it yourself. It's the real order.";
      return;
    }
    // Past the wall: show what is still owed, greyed out, and stop.
    for (let i = shown; i < steps.length; i++) {
      steps[i].classList.add("is-blocked");
    }
    next.disabled = true;
    next.textContent = "Waiting on review";
    hint.textContent =
      "Nothing is broken. This is the normal path, and it is where Asha closes the tab.";
  };

  next.addEventListener("click", () => {
    if (shown <= wallIndex) shown++;
    render();
  });
  render();
}

// ---------------------------------------------------------------------------
// Chapter two: the sleeping card.
//
// Pune local time is computed from UTC, so the idle figure is true whenever you
// read the page rather than frozen at the 14:15 the prose mentions. Between
// 20:00 and 09:15 IST the panel says the card is his again, which is the same
// fact from the other side.
// ---------------------------------------------------------------------------
const LEAVES_AT = 9 * 60 + 15; // 09:15 IST
const HOME_AT = 20 * 60; // 20:00 IST
const IST_OFFSET = 330; // minutes ahead of UTC
const METER_WIDTH = 240;

function pad(n: number): string {
  return n < 10 ? `0${n}` : String(n);
}

export function wireIdle(): () => void {
  const root = document.querySelector<HTMLElement>("[data-idle]");
  if (!root) return () => {};
  const clock = root.querySelector<HTMLElement>("[data-idle-clock]");
  const util = root.querySelector<HTMLElement>("[data-idle-util]");
  const task = root.querySelector<HTMLElement>("[data-idle-task]");
  const fill = root.querySelector<SVGRectElement>("[data-idle-fill]");
  const caption = root.querySelector<HTMLElement>("[data-idle-caption]");

  const tick = () => {
    const now = new Date();
    const ist = (now.getUTCHours() * 60 + now.getUTCMinutes() + IST_OFFSET) % 1440;
    if (clock) clock.textContent = `${pad(Math.floor(ist / 60))}:${pad(ist % 60)} IST`;

    const away = ist >= LEAVES_AT && ist < HOME_AT;
    if (away) {
      const idle = ist - LEAVES_AT;
      const span = HOME_AT - LEAVES_AT;
      if (util) util.textContent = "0%";
      if (task) task.textContent = "lock screen";
      if (fill) {
        fill.setAttribute("width", String(Math.round((idle / span) * METER_WIDTH)));
      }
      if (caption) {
        caption.textContent =
          `Asleep for ${Math.floor(idle / 60)}h ${pad(idle % 60)}m so far today. ` +
          "24 GB, rendering a lock screen.";
      }
      return;
    }
    if (util) util.textContent = "his";
    if (task) task.textContent = "whatever he wants";
    if (fill) fill.setAttribute("width", "0");
    if (caption) {
      caption.textContent =
        "Rohan is home. The card is his again until 9:15, which is the whole deal.";
    }
  };

  tick();
  // The figure moves a minute at a time; checking every half minute keeps it
  // honest without being a timer that matters.
  const id = window.setInterval(tick, 30_000);
  return () => window.clearInterval(id);
}

// ---------------------------------------------------------------------------
// Chapter four: the training run. This is the page's focal sequence.
//
// Scrolling the chapter scrubs one real-feeling run: the loss curve draws, the
// clock walks 02:41 to 02:47, epoch two arrives, GPU utilisation ramps, and VRAM
// fills to 23.4 of 24 GB. It is the only scroll-scrubbed moment on the page, on
// purpose. Everything rests at the finished state, so reduced-motion and no-JS
// readers get the completed run rather than an empty panel.
// ---------------------------------------------------------------------------
const RUN_POINTS: ReadonlyArray<readonly [number, number]> = [
  [4, 8],
  [33, 17],
  [62, 27],
  [91, 38],
  [120, 48],
  [149, 56],
  [178, 63],
  [207, 68],
  [236, 72],
];
const RUN_LOSS = [2.41, 2.24, 2.08, 1.94, 1.79, 1.66, 1.56, 1.49, 1.43];
const RUN_START_MIN = 2 * 60 + 41; // 02:41
const RUN_MINUTES = 6;
const RUN_VRAM_GB = 23.4;
const RUN_VRAM_WIDTH = 234;

export function wireRun(gsap: Gsap): void {
  const root = document.querySelector<HTMLElement>("[data-run]");
  if (!root) return;

  const line = root.querySelector<SVGPolylineElement>("[data-run-line]");
  const dot = root.querySelector<SVGCircleElement>("[data-run-dot]");
  const vram = root.querySelector<SVGRectElement>("[data-run-vram]");
  const lossOut = root.querySelectorAll<HTMLElement>("[data-run-loss], [data-run-loss-line]");
  const utilOut = root.querySelectorAll<HTMLElement>("[data-run-util], [data-run-util-line]");
  const clockOut = root.querySelectorAll<HTMLElement>(
    "[data-run-clock], [data-run-term-clock], [data-run-title-clock]",
  );
  const vramOut = root.querySelectorAll<HTMLElement>("[data-run-vram-label], [data-run-vram-line]");
  const epochOut = root.querySelectorAll<HTMLElement>("[data-run-epoch]");

  const lerp = (a: number, b: number, t: number) => a + (b - a) * t;

  const draw = (p: number) => {
    const last = RUN_POINTS.length - 1;
    let t = Math.min(1, Math.max(0, p)) * last;
    // Always keep a visible segment: a one-point polyline renders nothing.
    if (t < 0.03) t = 0.03;
    const i = Math.min(last - 1, Math.floor(t));
    const frac = t - i;

    const head: [number, number] = [
      lerp(RUN_POINTS[i][0], RUN_POINTS[i + 1][0], frac),
      lerp(RUN_POINTS[i][1], RUN_POINTS[i + 1][1], frac),
    ];
    const pts = RUN_POINTS.slice(0, i + 1).map(([x, y]) => `${x},${y}`);
    pts.push(`${head[0].toFixed(1)},${head[1].toFixed(1)}`);
    line?.setAttribute("points", pts.join(" "));
    dot?.setAttribute("cx", head[0].toFixed(1));
    dot?.setAttribute("cy", head[1].toFixed(1));

    const loss = lerp(RUN_LOSS[i], RUN_LOSS[i + 1], frac);
    for (const el of lossOut) el.textContent = loss.toFixed(2);

    const prog = t / last;
    // Utilisation ramps early and then sits pinned, the way a real run behaves.
    const util = Math.round(Math.min(98, 98 * Math.min(1, prog * 3.2)));
    for (const el of utilOut) {
      el.textContent = el.hasAttribute("data-run-util") ? `${util}%` : String(util);
    }

    const minute = RUN_START_MIN + Math.round(prog * RUN_MINUTES);
    const clock = `${pad(Math.floor(minute / 60))}:${pad(minute % 60)}`;
    for (const el of clockOut) el.textContent = clock;

    const gb = RUN_VRAM_GB * Math.min(1, prog * 1.35);
    vram?.setAttribute("width", String(Math.round(RUN_VRAM_WIDTH * Math.min(1, prog * 1.35))));
    for (const el of vramOut) el.textContent = gb.toFixed(1);

    for (const el of epochOut) el.textContent = prog < 0.45 ? "1" : "2";
  };

  gsap.to(
    {},
    {
      scrollTrigger: {
        trigger: root,
        start: "top 78%",
        end: "bottom 68%",
        scrub: 0.5,
        onUpdate: (self) => draw(self.progress),
      },
    },
  );
}
