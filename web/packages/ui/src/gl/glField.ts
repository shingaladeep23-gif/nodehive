// NodeHive GPU field — raw WebGL2, zero dependencies, CSP-safe (see nh-webgl-graphics skill).
// One fullscreen triangle, one fragment shader, one draw call. Returns { destroy }.
// Sizing via canvas.width/height (DOM properties, not inline style). No shader libraries.

import { VERT_SRC, fragSrc } from "./glField.frag";

export type GLFieldKind = "flowfield" | "gradientField";

export interface GLFieldOptions {
  kind?: GLFieldKind;
  ripple?: boolean;
  dprCap?: number; // default 2 (1.5 recommended on low-power)
  intensity?: number; // 0..1, default 0.9 (hero) — pass lower for ambient
  amber?: [number, number, number];
  ink?: [number, number, number];
  paper?: [number, number, number];
}

export interface GLFieldHandle {
  destroy(): void;
  supported: boolean;
}

const DEFAULT_AMBER: [number, number, number] = [1.0, 0.7, 0.0];
const DEFAULT_INK: [number, number, number] = [0.06, 0.06, 0.07];
const DEFAULT_PAPER: [number, number, number] = [0.95, 0.95, 0.955];

/**
 * Mount an animated GPU field on `canvas`. If WebGL2 is unavailable the handle
 * reports `supported: false` and does nothing — callers keep a CSS/SVG fallback
 * behind the canvas so there is never a blank box.
 */
export function createGLField(
  canvas: HTMLCanvasElement,
  opts: GLFieldOptions = {},
): GLFieldHandle {
  const gl = canvas.getContext("webgl2", {
    antialias: false,
    alpha: true,
    premultipliedAlpha: false,
    powerPreference: "low-power",
  });
  if (!gl) return { destroy() {}, supported: false };

  const reduce =
    typeof window.matchMedia === "function" &&
    window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const finePointer =
    typeof window.matchMedia === "function" &&
    window.matchMedia("(pointer: fine)").matches;

  const dprCap = opts.dprCap ?? 2;
  const kindDefine =
    (opts.kind ?? "flowfield") === "gradientField" ? "GRADIENTFIELD" : "FLOWFIELD";

  const compile = (type: number, src: string): WebGLShader | null => {
    const s = gl.createShader(type);
    if (!s) return null;
    gl.shaderSource(s, src);
    gl.compileShader(s);
    if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) {
      // eslint-disable-next-line no-console
      console.warn("[glField] shader compile:", gl.getShaderInfoLog(s));
      gl.deleteShader(s);
      return null;
    }
    return s;
  };

  const vs = compile(gl.VERTEX_SHADER, VERT_SRC);
  const fs = compile(gl.FRAGMENT_SHADER, fragSrc(kindDefine));
  const prog = gl.createProgram();
  if (!vs || !fs || !prog) return { destroy() {}, supported: false };
  gl.attachShader(prog, vs);
  gl.attachShader(prog, fs);
  gl.linkProgram(prog);
  if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) {
    // eslint-disable-next-line no-console
    console.warn("[glField] link:", gl.getProgramInfoLog(prog));
    return { destroy() {}, supported: false };
  }
  gl.useProgram(prog);

  // Empty VAO — the shader synthesizes vertices from gl_VertexID.
  const vao = gl.createVertexArray();
  gl.bindVertexArray(vao);

  const loc = (n: string) => gl.getUniformLocation(prog, n);
  const uTime = loc("uTime");
  const uRes = loc("uResolution");
  const uMouse = loc("uMouse");
  const uIntensity = loc("uIntensity");
  const uAmber = loc("uAmber");
  const uInk = loc("uInk");
  const uPaper = loc("uPaper");
  const uRipple = loc("uRipple");

  const rippleOn = Boolean(opts.ripple) && !reduce && finePointer;
  gl.uniform3fv(uAmber, opts.amber ?? DEFAULT_AMBER);
  gl.uniform3fv(uInk, opts.ink ?? DEFAULT_INK);
  gl.uniform3fv(uPaper, opts.paper ?? DEFAULT_PAPER);
  gl.uniform1f(uIntensity, opts.intensity ?? 0.9);
  gl.uniform1i(uRipple, rippleOn ? 1 : 0);

  // Pointer position in device px, origin bottom-left. (-1,-1) means "no pointer".
  const mouse: [number, number] = [-1, -1];
  const onMove = (e: PointerEvent) => {
    const r = canvas.getBoundingClientRect();
    if (r.width === 0 || r.height === 0) return;
    const sx = canvas.width / r.width;
    const sy = canvas.height / r.height;
    mouse[0] = (e.clientX - r.left) * sx;
    mouse[1] = (r.height - (e.clientY - r.top)) * sy;
  };
  const onLeave = () => {
    mouse[0] = -1;
    mouse[1] = -1;
  };
  if (rippleOn) {
    window.addEventListener("pointermove", onMove, { passive: true });
    window.addEventListener("pointerleave", onLeave, { passive: true });
  }

  const resize = () => {
    const dpr = Math.min(window.devicePixelRatio || 1, dprCap);
    const w = Math.max(1, Math.floor(canvas.clientWidth * dpr));
    const h = Math.max(1, Math.floor(canvas.clientHeight * dpr));
    if (canvas.width !== w || canvas.height !== h) {
      canvas.width = w;
      canvas.height = h;
    }
    gl.viewport(0, 0, canvas.width, canvas.height);
    gl.uniform2f(uRes, canvas.width, canvas.height);
  };
  const ro =
    typeof ResizeObserver !== "undefined" ? new ResizeObserver(() => resize()) : null;
  ro?.observe(canvas);
  resize();

  let raf = 0;
  let running = false;
  const start = performance.now();
  const draw = (t: number) => {
    gl.uniform1f(uTime, (t - start) / 1000);
    gl.uniform2f(uMouse, mouse[0], mouse[1]);
    gl.drawArrays(gl.TRIANGLES, 0, 3);
  };
  const loop = (t: number) => {
    draw(t);
    if (running) raf = requestAnimationFrame(loop);
  };
  const play = () => {
    if (running || reduce) return;
    running = true;
    raf = requestAnimationFrame(loop);
  };
  const stop = () => {
    running = false;
    if (raf) cancelAnimationFrame(raf);
    raf = 0;
  };

  // Reduced motion: render exactly one static frame, never loop.
  // Otherwise: run only while the canvas is on-screen.
  const io =
    typeof IntersectionObserver !== "undefined"
      ? new IntersectionObserver(
          (entries) => {
            const e = entries[0];
            if (reduce) {
              resize();
              draw(performance.now());
              return;
            }
            if (e.isIntersecting) play();
            else stop();
          },
          { threshold: 0.01 },
        )
      : null;
  if (io) io.observe(canvas);
  else if (reduce) draw(performance.now());
  else play();

  return {
    supported: true,
    destroy() {
      stop();
      io?.disconnect();
      ro?.disconnect();
      if (rippleOn) {
        window.removeEventListener("pointermove", onMove);
        window.removeEventListener("pointerleave", onLeave);
      }
      gl.getExtension("WEBGL_lose_context")?.loseContext();
    },
  };
}
