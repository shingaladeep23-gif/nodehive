---
name: nh-webgl-graphics
description: GPU shader backgrounds for NodeHive surfaces — dithered flowfield hero, animated amber gradient field, cursor-reactive ripple (raw WebGL2, zero-dep), plus the three.js `hiveScene` particle field for the landing flagship hero. Use when building or upgrading a hero/section backdrop with GPU graphics. `script-src 'self'` stays locked everywhere; `style-src` now permits `'unsafe-inline'` (Phase 0, 2026-07-29) specifically so three.js/GSAP/Lenis can mutate inline styles — see "Motion stack" below. Includes full GLSL, a correct WebGL2 scaffold, the hiveScene three.js scaffold, DPR/perf budget, visibility pausing, and prefers-reduced-motion handling.
metadata:
  author: nodehive
  version: "1.0.0"
  surfaces: [landing, dashboard, hostapp]
---

# NodeHive WebGL Graphics

The single most award-correlated move in modern frontend is a **GPU-rendered signature
surface** (Awwwards 2025 Site/Developer of the Year were both WebGL). This skill makes that
move under NodeHive's hard constraints: strict CSP, no dependencies, Clinical-Light + amber
palette, and it must never hurt readability or Lighthouse.

## Motion stack (Phase 0, 2026-07-29)

The founder asked for a step-change into real 3D/animation ("interactive websites," Awwwards
tier). Rather than keep hand-rolling everything in raw WebGL2, the CSP was deliberately relaxed
to allow it: **`style-src` gained `'unsafe-inline'`** (all three surfaces — `site/_headers`,
`controlplane/internal/server/dashboard.go`, `agent/cmd/nodehive-hostapp/main.go`) because that's
the one directive three.js/GSAP/Lenis actually need — they mutate inline `style=` at runtime for
transform/canvas sizing. **`script-src 'self'` stays fully locked** on every surface; bundled npm
libraries are still same-origin JS, so this was never a `script-src` problem.

Approved libraries now: `three`, `@react-three/fiber` + `@react-three/drei` (React 19-compatible,
dashboard/hostapp only — landing is a vanilla TS MPA with no React), `gsap` (+ `ScrollTrigger`),
`lenis`. All added to `web/packages/ui/package.json` and re-exported via `@nodehive/ui/scene`
(`src/scene/hiveScene.ts`, raw three.js, mirrors `glField`'s lifecycle contract exactly —
`supported` flag, DPR cap, `IntersectionObserver` pause, reduced-motion single frame) and
`@nodehive/ui/motion` (`src/motion/index.ts`, gsap + ScrollTrigger registration + a
`createSmoothScroll()` Lenis↔GSAP-ticker wiring helper).

**This does not retire the raw-WebGL2 scaffold below** — `glField`/`SwarmField` remain the
fallback path when WebGL2/WebGL is unavailable (`hiveScene`'s `supported: false` case), and stay
the right tool for ambient/low-priority surfaces where a full three.js scene would be overkill
(dashboard auth backdrop can go either way; ambient gradient dividers stay `glField`).

## Non-negotiable constraints (updated for the new stack)

- **`script-src 'self'`** is still absolute — no exceptions, no `unsafe-eval`. `style-src` permits
  `'unsafe-inline'` now (see above), which is what unblocks three.js/GSAP/Lenis; nothing else
  about the CSP changed.
- **One signature 3D/shader moment per surface** (unchanged craft law — see `nh-award-craft`).
  Landing gets the deepest treatment (`hiveScene`); dashboard/hostapp stay restrained.
- **Graphics serve the palette, never fight the copy.** Amber (`#ffb300`) is the only accent.
  Backgrounds stay low-contrast behind text (the shader/scene output is masked/dimmed under
  content).
- **Accessibility and battery are gates, not afterthoughts.** Honor `prefers-reduced-motion`
  (render ONE static frame, then stop the rAF loop, for both `glField` and `hiveScene`). Pause
  when off-screen via `IntersectionObserver`.
- **CSP self-check is now scoped, not absolute:** `grep -rIn 'style=' src` will legitimately hit
  in files using `hiveScene`/GSAP/three.js (inline `style=` is now CSP-legal) — the gate that
  still matters is `grep -rIn '<script' src` = 0 (no inline `<script>`, since `script-src` is
  still locked).

## The three approved effects

1. **`flowfield` (landing hero)** — fBm domain-warped noise, quantized through an 8×8 Bayer
   matrix into a graphite→amber dither. Reads as a living, printed-grain "hive field." Default.
2. **`gradientField` (dashboard/app ambient)** — slow animated radial amber-tinted gradient,
   dithered to kill banding. Very low amplitude; sits behind panels.
3. **`ripple` overlay (interaction)** — cursor/click expanding rings fed into the dither feed.
   Additive to `flowfield`. Optional; disabled on touch + reduced-motion.

## Correct WebGL2 scaffold (CSP-clean, zero-dep)

`web/packages/ui/src/gl/glField.ts` — framework-agnostic, returns `{ destroy() }`.

```ts
// Fullscreen-triangle WebGL2 shader field. No attributes: gl_VertexID drives the tri.
export type GLFieldKind = "flowfield" | "gradientField";
export interface GLFieldOptions {
  kind?: GLFieldKind;
  ripple?: boolean;        // enable cursor ripple feed
  dprCap?: number;         // default 2, low-power 1.5
  amber?: [number, number, number];   // 0..1 linear-ish, default [1.0, 0.70, 0.0]
  ink?: [number, number, number];     // default [0.06, 0.06, 0.07]
  paper?: [number, number, number];   // default [0.95, 0.95, 0.955]
  intensity?: number;      // 0..1 overall amplitude, default 0.9 hero / 0.35 ambient
}

const VERT = `#version 300 es
precision highp float;
const vec2 verts[3] = vec2[3](vec2(-1.,-1.), vec2(3.,-1.), vec2(-1.,3.));
void main(){ gl_Position = vec4(verts[gl_VertexID], 0., 1.); }`;

// FRAG: see GLSL section below (imported as a string).

export function createGLField(canvas: HTMLCanvasElement, opts: GLFieldOptions = {}) {
  const gl = canvas.getContext("webgl2", { antialias: false, alpha: true, premultipliedAlpha: false });
  if (!gl) return { destroy() {} };              // caller keeps a CSS fallback behind the canvas

  const reduce = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const dprCap = opts.dprCap ?? 2;
  const compile = (type: number, src: string) => {
    const s = gl.createShader(type)!; gl.shaderSource(s, src); gl.compileShader(s);
    if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) { console.warn(gl.getShaderInfoLog(s)); }
    return s;
  };
  const prog = gl.createProgram()!;
  gl.attachShader(prog, compile(gl.VERTEX_SHADER, VERT));
  gl.attachShader(prog, compile(gl.FRAGMENT_SHADER, FRAG /* from ./glField.frag.ts */));
  gl.linkProgram(prog); gl.useProgram(prog);
  const vao = gl.createVertexArray(); gl.bindVertexArray(vao);   // empty VAO; vertexID only

  const U = (n: string) => gl.getUniformLocation(prog, n);
  const uTime = U("uTime"), uRes = U("uResolution"), uMouse = U("uMouse"),
        uIntensity = U("uIntensity"), uAmber = U("uAmber"), uInk = U("uInk"),
        uPaper = U("uPaper"), uRipple = U("uRipple");
  gl.uniform3fv(uAmber, opts.amber ?? [1.0, 0.70, 0.0]);
  gl.uniform3fv(uInk,   opts.ink   ?? [0.06, 0.06, 0.07]);
  gl.uniform3fv(uPaper, opts.paper ?? [0.95, 0.95, 0.955]);
  gl.uniform1f(uIntensity, opts.intensity ?? 0.9);
  gl.uniform1i(uRipple, opts.ripple ? 1 : 0);

  const mouse = [ -1, -1 ];
  const onMove = (e: PointerEvent) => {
    const r = canvas.getBoundingClientRect();
    mouse[0] = (e.clientX - r.left); mouse[1] = (r.height - (e.clientY - r.top));
  };
  if (opts.ripple && !reduce && matchMedia("(pointer:fine)").matches)
    window.addEventListener("pointermove", onMove, { passive: true });

  function resize() {
    const dpr = Math.min(window.devicePixelRatio || 1, dprCap);
    const w = Math.floor(canvas.clientWidth * dpr), h = Math.floor(canvas.clientHeight * dpr);
    if (canvas.width !== w || canvas.height !== h) { canvas.width = w; canvas.height = h; }
    gl.viewport(0, 0, canvas.width, canvas.height);
    gl.uniform2f(uRes, canvas.width, canvas.height);
  }
  const ro = new ResizeObserver(resize); ro.observe(canvas); resize();

  let raf = 0, running = false, start = performance.now();
  const frame = (t: number) => {
    gl.uniform1f(uTime, (t - start) / 1000);
    gl.uniform2f(uMouse, mouse[0] * (canvas.width / canvas.clientWidth),
                         mouse[1] * (canvas.height / canvas.clientHeight));
    gl.drawArrays(gl.TRIANGLES, 0, 3);
    if (running) raf = requestAnimationFrame(frame);
  };
  const play = () => { if (running) return; running = true; raf = requestAnimationFrame(frame); };
  const stop = () => { running = false; cancelAnimationFrame(raf); };

  // Pause when off-screen; one static frame under reduced motion.
  const io = new IntersectionObserver(
    ([e]) => { if (reduce) { resize(); frame(performance.now()); return; }
               e.isIntersecting ? play() : stop(); },
    { threshold: 0.01 });
  io.observe(canvas);

  return { destroy() {
    stop(); io.disconnect(); ro.disconnect();
    window.removeEventListener("pointermove", onMove);
    gl.getExtension("WEBGL_lose_context")?.loseContext();
  }};
}
```

## GLSL — `flowfield` fragment (the signature effect)

`web/packages/ui/src/gl/glField.frag.ts` exports this as a string. Bayer matrix per Codrops
(recursive, high-frequency, cheap). fBm domain warp gives the organic drift.

```glsl
#version 300 es
precision highp float;
out vec4 fragColor;
uniform float uTime; uniform vec2 uResolution; uniform vec2 uMouse;
uniform float uIntensity; uniform vec3 uAmber; uniform vec3 uInk; uniform vec3 uPaper;
uniform int uRipple;

float hash(vec2 p){ p = fract(p*vec2(123.34,345.45)); p += dot(p,p+34.345); return fract(p.x*p.y); }
float noise(vec2 p){
  vec2 i=floor(p), f=fract(p); vec2 u=f*f*(3.-2.*f);
  return mix(mix(hash(i),hash(i+vec2(1,0)),u.x),
             mix(hash(i+vec2(0,1)),hash(i+vec2(1,1)),u.x),u.y);
}
float fbm(vec2 p){ float a=.5,s=0.; for(int i=0;i<5;i++){ s+=a*noise(p); p*=2.02; a*=.5; } return s; }
// Recursive Bayer 8x8 (Codrops).
float Bayer2(vec2 a){ a=floor(a); return fract(a.x/2.+a.y*a.y*.75); }
#define Bayer4(a)  (Bayer2(.5*(a))*.25 + Bayer2(a))
#define Bayer8(a)  (Bayer4(.5*(a))*.25 + Bayer2(a))

void main(){
  vec2 frag = gl_FragCoord.xy;
  float aspect = uResolution.x / uResolution.y;
  vec2 uv = frag / uResolution; vec2 p = vec2(uv.x*aspect, uv.y);

  // Domain-warped field, slow drift.
  float t = uTime*0.04;
  vec2 q = vec2(fbm(p*2.2 + vec2(0.0,t)), fbm(p*2.2 + vec2(5.2,-t)));
  float field = fbm(p*2.6 + q*1.8 + vec2(t*1.5, 0.0));

  // Cursor ripple feed (optional).
  if(uRipple==1 && uMouse.x>0.){
    vec2 m = uMouse/uResolution; m.x*=aspect;
    float r = distance(p, m);
    field += 0.35*exp(-pow(r*6.0,2.0));
  }

  // Dither the field into a binary-ish stipple, then tint.
  float px = 2.0;                                   // dither cell in device px
  float dith = Bayer8(frag/px) - 0.5;
  float lifted = field*uIntensity + dith*0.55;
  float ink = smoothstep(0.45, 0.85, lifted);       // where grain turns "on"
  float hot = smoothstep(0.72, 0.98, lifted);       // amber-hot nodes (rare)

  vec3 col = mix(uPaper, uInk, ink*0.16);            // paper stays dominant (readable)
  col = mix(col, uAmber, hot*0.10);                  // whisper of amber
  // vignette so edges fall to paper (keeps content legible on top)
  col = mix(uPaper, col, smoothstep(1.15,0.2, distance(uv,vec2(0.5))));
  fragColor = vec4(col, 1.0);
}
```

Tuning notes:
- Keep `ink*0.16` / `hot*0.10` low — the field is a **texture**, not a picture. Raise only for a
  dedicated splash (e.g., a 404 or an auth screen) where no long copy sits on it.
- `gradientField` variant: replace the two `fbm` lines with a single slow radial
  `length(p-center)` gradient plus the same Bayer dither; drop `hot` to 0.04.

## Budget & QA gates (must pass before shipping a shader)

- **Perf:** one program, one draw call, no render targets. Target < 0.3 ms GPU on a laptop iGPU
  at DPR 2. If Lighthouse Performance drops below 95 on the landing hero, lower `dprCap` to 1.5.
- **Fallback:** if `getContext('webgl2')` is null, `destroy()` is a no-op and the element behind
  the canvas (a CSS `bg-canvas` + one static SVG grain) shows. Never a blank white box.
- **CSP self-check:** `grep -rIn 'style=' src` = 0; GLSL only in `.ts` strings; no new deps in
  `package.json`.
- **Reduced motion:** with the OS flag on, exactly one frame renders and the loop never starts.
- **Legibility:** overlay real body copy at final opacity and confirm WCAG AA contrast against
  the *brightest* shader pixel under the text column.

## Where each surface uses it

- **Landing hero:** `flowfield` + `ripple`, `intensity 0.9`. One instance, hero only.
- **Landing section dividers:** a thin `gradientField` band, `intensity 0.3`, no ripple.
- **Dashboard auth screen:** `flowfield`, `intensity 0.5`, no ripple, `aria-hidden`.
- **Dashboard app shell:** none by default (data density wins); optional `gradientField 0.2`
  behind the empty-state illustration only.
- **Hostapp hero:** `flowfield`, `intensity 0.6` behind the verdict card.

Pair every shader with [nh-scroll-motion] for entrance and [nh-award-craft] for the surrounding
layout discipline.
