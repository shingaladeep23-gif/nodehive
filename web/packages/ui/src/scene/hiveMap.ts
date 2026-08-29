// NodeHive's landing signature: "The Hive" — a dot-matrix Earth that unrolls
// into a flat world map as you scroll, with the night side lit amber.
//
// Why this and not a particle blob: the scene is the argument. Consumer GPUs sit
// in cities, cities take turns being asleep, and the amber band is genuinely
// where it is night *right now* (see subsolarDirection). Dots rotate into and
// out of that band as the globe turns, which is the product thesis rendered
// rather than narrated. Geography comes from a committed Natural Earth bitmask,
// so there is no runtime fetch and CSP connect-src 'self' stays locked.
//
// Lifecycle discipline matches gl/glField.ts, so callers treat it the same way:
// check `supported`, fall back to GLField/SwarmField when it is false.
import * as THREE from "three";
import {
  LANDMASK_DEG,
  LANDMASK_HEIGHT,
  LANDMASK_WIDTH,
  decodeLandmask,
} from "./landmask";
import { HIVE_NODES, subsolarDirection } from "./hiveNodes";
import { readThemeRGB } from "../theme-color";

export interface HiveMapOptions {
  /** Land-cell stride. 1 samples every 1-degree cell (dense); 3-4 suits phones. */
  step?: number;
  dprCap?: number;
  /** Overall opacity multiplier for the whole field. */
  intensity?: number;
  /**
   * Longitude centered on the globe at rest. Defaults to 45E, which is the
   * land-richest hemisphere (Africa, Europe, the Middle East and most of Asia
   * at once) and still puts India comfortably in view. Centering on India
   * itself points the Pacific at the camera, and an ocean-facing dot globe is
   * mostly empty canvas.
   */
  centerLon?: number;
  /**
   * How far below frame center the globe sits, in world units, so hero copy can
   * own the upper half without the field competing with it. Eases toward centre
   * as the map flattens.
   */
  verticalBias?: number;
  amber?: [number, number, number];
  ink?: [number, number, number];
}

export interface HiveMapHandle {
  supported: boolean;
  /** Normalized 0..1 scroll progress; drives the globe-to-map unroll. */
  setScroll(t: number): void;
  destroy(): void;
}

// Fallback-only: covers SSR/no-DOM. Live rendering reads --color-amber /
// --color-ink from theme.css at init instead (see createHiveMap below), so
// these tuples matter only if that read fails; keep them synced with
// theme.css's current values as a backstop, not a source of truth.
const DEFAULT_AMBER: [number, number, number] = [1.0, 0.702, 0.0]; // #ffb300
const DEFAULT_INK: [number, number, number] = [0.957, 0.961, 0.965]; // #f4f5f6 (v5 dark-theme ink)

const RADIUS = 1.6;
const PLANE_HALF_W = RADIUS * 2.2;
const PLANE_HALF_H = RADIUS * 1.1;
const FOV = 40;
/** Latitudes below this are dropped: see the geometry loop. */
const ANTARCTIC_CUTOFF = -58;

/** One-shot device tier: coarse pointers and small/low-core devices draw fewer dots. */
function pickStep(): number {
  if (typeof window === "undefined") return 2;
  const coarse =
    typeof window.matchMedia === "function" &&
    window.matchMedia("(pointer: coarse)").matches;
  const cores = navigator.hardwareConcurrency ?? 4;
  const w = window.innerWidth;
  if (w < 640 || (coarse && cores <= 4)) return 4;
  if (w < 1024 || coarse) return 3;
  if (cores <= 4) return 3;
  return 2;
}

const VERTEX = /* glsl */ `
  attribute vec3 aPlane;
  attribute float aKind;   // 0 = land dot, 1 = hive node
  attribute float aSeed;

  uniform float uTime;
  uniform float uMorph;    // 0 = globe, 1 = flat map
  uniform vec3  uSunDir;   // subsolar direction, already in object space
  uniform float uPixelRatio;
  uniform float uCamDist;

  varying float vNight;
  varying float vFade;
  varying float vKind;
  varying float vSeed;

  void main() {
    vKind = aKind;
    vSeed = aSeed;

    // Sphere normal stays the geometric truth through the morph, so both the
    // terminator and the back-face fade keep working while the globe unrolls.
    vec3 sphereN = normalize(position);

    // Night is the hemisphere facing away from the sun. The soft edge is the
    // real thing a terminator does: dusk is a band, not a line.
    vNight = smoothstep(0.12, -0.30, dot(sphereN, uSunDir));

    vec3 p = mix(position, aPlane, uMorph);

    // A shallow breathing drift keeps the field alive without reading as noise.
    p += sphereN * sin(uTime * 0.22 + aSeed * 6.2831) * 0.012 * (1.0 - uMorph);

    vec4 mv = modelViewMatrix * vec4(p, 1.0);
    gl_Position = projectionMatrix * mv;

    // Hide the far hemisphere on the globe; reveal everything once flat.
    float facing = normalize(normalMatrix * sphereN).z;
    vFade = mix(smoothstep(-0.18, 0.30, facing), 1.0, uMorph);

    // uCamDist tracks the camera so dots hold their pixel size no matter how
    // far the framing has to pull back for narrow viewports.
    float size = mix(1.7, 3.6, aKind);
    gl_PointSize = size * uPixelRatio * (uCamDist / max(0.001, -mv.z));
  }
`;

const FRAGMENT = /* glsl */ `
  // No precision qualifier here on purpose. three.js injects one into both
  // stages, and redeclaring mediump in the fragment shader while the vertex
  // prefix stays highp makes the shared uTime uniform mismatch, which fails
  // linking with "Precisions of uniform 'uTime' differ between VERTEX and
  // FRAGMENT shaders" and silently renders nothing.

  uniform vec3  uAmber;
  uniform vec3  uInk;
  uniform float uIntensity;
  uniform float uTime;

  varying float vNight;
  varying float vFade;
  varying float vKind;
  varying float vSeed;

  void main() {
    vec2 c = gl_PointCoord - 0.5;
    float d = length(c);
    if (d > 0.5) discard;

    // Land dots are a plain disc. Hive nodes get a core plus a soft ring, the
    // one halo the design system sanctions (live marks only).
    float disc = smoothstep(0.5, 0.16, d);
    float core = smoothstep(0.30, 0.04, d);
    float halo = smoothstep(0.5, 0.28, d) * 0.38;
    float shape = mix(disc, core + halo, vKind);

    // Lit nodes breathe slightly out of phase with each other, so the map reads
    // as many independent machines rather than one synchronized animation.
    float breathe = 0.86 + 0.14 * sin(uTime * 1.1 + vSeed * 6.2831);
    float live = vNight * mix(1.0, breathe, vKind);

    vec3 col = mix(uInk, uAmber, live);
    // Day-side graphite has to survive being drawn on a near-white canvas at
    // small point sizes; below about 0.3 the continents stop reading as
    // geography and turn into background texture. This is close to the design
    // system's own rgba(15,16,18,0.30) node value, and the dots are sparse
    // enough that copy over them still clears AA.
    float dayA = mix(0.36, 0.5, vKind);
    float nightA = mix(0.70, 1.0, vKind);
    float a = shape * mix(dayA, nightA, live) * vFade * uIntensity;
    if (a <= 0.001) discard;

    gl_FragColor = vec4(col, a);
  }
`;

export function createHiveMap(
  canvas: HTMLCanvasElement,
  opts: HiveMapOptions = {},
): HiveMapHandle {
  const unsupported: HiveMapHandle = {
    supported: false,
    setScroll() {},
    destroy() {},
  };

  let renderer: THREE.WebGLRenderer;
  try {
    renderer = new THREE.WebGLRenderer({
      canvas,
      alpha: true,
      antialias: false,
      powerPreference: "low-power",
    });
  } catch {
    return unsupported;
  }
  if (!renderer.getContext()) return unsupported;

  const reduce =
    typeof window.matchMedia === "function" &&
    window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const finePointer =
    typeof window.matchMedia === "function" &&
    window.matchMedia("(pointer: fine)").matches;

  const step = Math.max(1, Math.round(opts.step ?? pickStep()));
  const dprCap = opts.dprCap ?? 2;
  renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, dprCap));

  const scene = new THREE.Scene();
  const camera = new THREE.PerspectiveCamera(FOV, 1, 0.1, 100);

  // ---- Geometry: land cells first, then the hive's node marks -------------
  const mask = decodeLandmask();
  const positions: number[] = [];
  const planes: number[] = [];
  const kinds: number[] = [];
  const seeds: number[] = [];

  const pushPoint = (lonDeg: number, latDeg: number, kind: number) => {
    const lon = (lonDeg * Math.PI) / 180;
    const lat = (latDeg * Math.PI) / 180;
    positions.push(
      RADIUS * Math.cos(lat) * Math.cos(lon),
      RADIUS * Math.sin(lat),
      RADIUS * Math.cos(lat) * Math.sin(lon),
    );
    planes.push((lonDeg / 180) * PLANE_HALF_W, (latDeg / 90) * PLANE_HALF_H, 0);
    kinds.push(kind);
    seeds.push(Math.random());
  };

  // Antarctica is dropped. It is a solid ring around the pole, so on a globe it
  // renders as a detached arc floating under the planet that reads as a bug, and
  // on the flat map it is a heavy bar along the bottom edge. There are no
  // consumer GPUs down there either, so nothing true is lost.
  for (let row = 0; row < LANDMASK_HEIGHT; row += step) {
    const latDeg = 90 - (row + 0.5) * LANDMASK_DEG;
    if (latDeg < ANTARCTIC_CUTOFF) continue;
    for (let col = 0; col < LANDMASK_WIDTH; col += step) {
      if (mask[row * LANDMASK_WIDTH + col] !== 1) continue;
      pushPoint(-180 + (col + 0.5) * LANDMASK_DEG, latDeg, 0);
    }
  }
  for (const node of HIVE_NODES) pushPoint(node.lon, node.lat, 1);

  const geo = new THREE.BufferGeometry();
  geo.setAttribute(
    "position",
    new THREE.BufferAttribute(new Float32Array(positions), 3),
  );
  geo.setAttribute("aPlane", new THREE.BufferAttribute(new Float32Array(planes), 3));
  geo.setAttribute("aKind", new THREE.BufferAttribute(new Float32Array(kinds), 1));
  geo.setAttribute("aSeed", new THREE.BufferAttribute(new Float32Array(seeds), 1));

  // Bridge: read the live theme tokens rather than trusting the JS
  // constants above, so a future palette change (theme.css) propagates here
  // automatically instead of silently desyncing like DEFAULT_INK once did.
  const [ar, ag, ab] = readThemeRGB("--color-amber", [255, 179, 0]);
  const [ir, ig, ib] = readThemeRGB("--color-ink", [244, 245, 246]);
  const amber = opts.amber ?? ([ar / 255, ag / 255, ab / 255] as [number, number, number]);
  const ink = opts.ink ?? ([ir / 255, ig / 255, ib / 255] as [number, number, number]);
  const material = new THREE.ShaderMaterial({
    transparent: true,
    depthWrite: false,
    depthTest: false,
    vertexShader: VERTEX,
    fragmentShader: FRAGMENT,
    uniforms: {
      uTime: { value: 0 },
      uMorph: { value: 0 },
      uSunDir: { value: new THREE.Vector3(1, 0, 0) },
      uAmber: { value: new THREE.Color(amber[0], amber[1], amber[2]) },
      uInk: { value: new THREE.Color(ink[0], ink[1], ink[2]) },
      uIntensity: { value: opts.intensity ?? 1 },
      uPixelRatio: { value: renderer.getPixelRatio() },
      uCamDist: { value: 5 },
    },
  });

  const points = new THREE.Points(geo, material);
  scene.add(points);

  // ---- Framing: fit the globe at rest, the wider map once unrolled -------
  const halfFov = (FOV * Math.PI) / 360;
  // Starts flat. Reduced-motion visitors and anyone whose scroll driver never
  // runs keep the readable map rather than an unreadable cropped globe.
  let morph = 1;
  let aspect = 1;

  // Deliberately a horizon, not a cropped ball. The globe is large and sits
  // mostly below the frame, so what shows is its upper curve rising across the
  // lower hero. A sphere only slightly clipped looks like a framing mistake; a
  // sphere decisively below the fold reads as the edge of a world, and it leaves
  // the entire upper area clean for type.
  const biasAtRest = opts.verticalBias ?? 1.9;

  const frame = () => {
    const globeDist = (RADIUS * 1.15) / Math.tan(halfFov);
    const planeDist = Math.max(
      (PLANE_HALF_W * 1.12) / (Math.tan(halfFov) * Math.max(0.2, aspect)),
      (PLANE_HALF_H * 1.45) / Math.tan(halfFov),
    );
    const dist = globeDist + (planeDist - globeDist) * morph;
    camera.position.z = dist;
    material.uniforms.uCamDist.value = dist;
    // The camera keeps looking at the origin while the field itself sits low,
    // which is what puts the globe under the headline instead of behind it. As
    // it flattens into a map it rises back toward centre, because a full-width
    // world map wants the middle of the frame.
    points.position.y = -(biasAtRest + (0.15 - biasAtRest) * morph);
  };

  const resize = () => {
    const w = Math.max(1, canvas.clientWidth);
    const h = Math.max(1, canvas.clientHeight);
    aspect = w / h;
    camera.aspect = aspect;
    camera.updateProjectionMatrix();
    renderer.setSize(w, h, true);
    frame();
  };
  const ro =
    typeof ResizeObserver !== "undefined" ? new ResizeObserver(resize) : null;
  ro?.observe(canvas);
  resize();

  // ---- Scroll: eased globe-to-map unroll ---------------------------------
  // Rest state is the flat map, and scrolling curves it away toward a globe.
  //
  // This is deliberately the opposite of the obvious "globe unrolls into a map".
  // A dot globe only ever shows one hemisphere, and half of that is ocean, so at
  // first paint it reads as an abstract lattice rather than Earth. The flat
  // equirectangular map is legible instantly, which is what the one moment that
  // matters, the first viewport, needs. The curve is capped short of a full
  // sphere so the map never stops being readable on the way out.
  let scrollT = 0;
  const setScroll = (t: number) => {
    scrollT = Math.min(1, Math.max(0, t));
    if (reduce) return;
    const raw = Math.min(1, Math.max(0, (scrollT - 0.04) / 0.9));
    const eased = raw * raw * (3 - 2 * raw);
    morph = 1 - 0.45 * eased;
  };

  // ---- Pointer: a small parallax lean, fine pointers only ---------------
  const pointer = { x: 0, y: 0 };
  const onMove = (e: PointerEvent) => {
    const r = canvas.getBoundingClientRect();
    if (r.width === 0 || r.height === 0) return;
    pointer.x = ((e.clientX - r.left) / r.width) * 2 - 1;
    pointer.y = -(((e.clientY - r.top) / r.height) * 2 - 1);
  };
  const pointerActive = finePointer && !reduce;
  if (pointerActive) window.addEventListener("pointermove", onMove, { passive: true });

  // ---- Sun: recomputed on a slow timer, not per frame -------------------
  const sunWorld = new THREE.Vector3(...subsolarDirection());
  const sunObject = new THREE.Vector3();
  const refreshSun = () => sunWorld.set(...subsolarDirection());
  // The terminator moves 15 degrees an hour; a minute is far finer than needed.
  const sunTimer = reduce ? 0 : window.setInterval(refreshSun, 60_000);

  const baseRot = ((90 - (opts.centerLon ?? 45)) * Math.PI) / 180;
  let raf = 0;
  let running = false;
  const start = performance.now();

  const draw = (now: number) => {
    const t = (now - start) / 1000;
    material.uniforms.uTime.value = t;
    material.uniforms.uMorph.value = morph;

    // Earth spins; the terminator does not. Unwinding the object rotation out
    // of the sun vector keeps the night band fixed in space, so dots really do
    // pass into and out of it. Rotation also unwinds to zero as the map
    // flattens, leaving it square to the camera.
    const spin = (baseRot + t * 0.045) * (1 - morph);
    points.rotation.y = spin;
    // A shallow tilt on the flat map: enough perspective for the dot grid to
    // have depth, far short of foreshortening the geography.
    points.rotation.x = morph * 0.05;

    const cos = Math.cos(-spin);
    const sin = Math.sin(-spin);
    sunObject.set(
      sunWorld.x * cos + sunWorld.z * sin,
      sunWorld.y,
      -sunWorld.x * sin + sunWorld.z * cos,
    );
    material.uniforms.uSunDir.value.copy(sunObject);

    frame();
    camera.position.x += (pointer.x * 0.35 - camera.position.x) * 0.02;
    camera.position.y += (pointer.y * 0.22 - camera.position.y) * 0.02;
    camera.lookAt(0, 0, 0);
    renderer.render(scene, camera);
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

  // Reduced motion draws exactly one frame and never loops. Otherwise the
  // loop runs only while the canvas is both on screen AND the tab is
  // visible — a hero WebGL scene nobody can see should not burn a visitor's
  // GPU/battery, a credibility issue for this product specifically.
  let onScreen = true;
  let tabVisible = typeof document === "undefined" || document.visibilityState !== "hidden";
  const updatePlayback = () => {
    if (reduce) return;
    if (onScreen && tabVisible) play();
    else stop();
  };

  const io =
    typeof IntersectionObserver !== "undefined"
      ? new IntersectionObserver(
          (entries) => {
            onScreen = entries[0]?.isIntersecting ?? true;
            if (reduce) {
              draw(performance.now());
              return;
            }
            updatePlayback();
          },
          { threshold: 0.01 },
        )
      : null;
  if (io) io.observe(canvas);
  else if (reduce) draw(performance.now());
  else play();

  const onVisibility = () => {
    tabVisible = document.visibilityState === "visible";
    updatePlayback();
  };
  if (typeof document !== "undefined") {
    document.addEventListener("visibilitychange", onVisibility);
  }

  return {
    supported: true,
    setScroll,
    destroy() {
      stop();
      io?.disconnect();
      ro?.disconnect();
      if (typeof document !== "undefined") {
        document.removeEventListener("visibilitychange", onVisibility);
      }
      if (sunTimer) window.clearInterval(sunTimer);
      if (pointerActive) window.removeEventListener("pointermove", onMove);
      geo.dispose();
      material.dispose();
      renderer.dispose();
    },
  };
}
