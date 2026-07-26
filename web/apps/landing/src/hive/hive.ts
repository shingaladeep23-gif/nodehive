// NIGHT HIVE stage: an instanced honeycomb of GPU "rooms" over the black void.
// Rooms ignite warm amber — hosts coming online — and, signature interaction,
// they ignite toward the cursor: your pointer is the introduction. Bespoke
// three.js so it stays lean, tree-shakes, and needs no CSP relaxation (canvas +
// element.style only). Lazy-loaded from main.ts, and only when WebGL + motion
// are available; the CSS `.hero-aura` is the static fallback for everyone else.
//
// Colors come from the design tokens (CSS custom properties) so the canvas can
// never drift from the DOM — single source of truth in packages/ui/theme.css.
import * as THREE from "three";

// Ignition pacing knobs — mutable at runtime via the returned handle's set():
// scroll position turns the field's state of wakefulness up and down by chapter.
export interface HiveOptions {
  spawnMin?: number;
  spawnSpread?: number;
  batchMax?: number;
}

export interface HiveHandle {
  set(opts: HiveOptions): void;
  dispose(): void;
}

function cssColor(name: string, fallback: string): THREE.Color {
  const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return new THREE.Color(v || fallback);
}

export function initHive(canvas: HTMLCanvasElement, opts: HiveOptions = {}): HiveHandle {
  let spawnMin = opts.spawnMin ?? 0.35;
  let spawnSpread = opts.spawnSpread ?? 0.6;
  let batchMax = opts.batchMax ?? 1;
  const host = canvas.parentElement ?? document.body;

  // Sleeping room vs lit window: near-black warm base, amber-family ignition.
  const base = cssColor("--color-panel-2", "#131312");
  const triad = [
    cssColor("--color-accent", "#ffb300"),
    cssColor("--color-accent-2", "#ff7a00"),
    cssColor("--color-accent-3", "#ffd75e"),
  ];

  const renderer = new THREE.WebGLRenderer({
    canvas,
    antialias: true,
    alpha: true,
    powerPreference: "high-performance",
  });
  renderer.setClearColor(0x000000, 0);

  const scene = new THREE.Scene();
  const camera = new THREE.PerspectiveCamera(45, 1, 0.1, 100);
  camera.position.set(0, 0, 15);

  // ---- Honeycomb lattice (flat-top hexagons) — sparse + large: a dark grid of
  // rooms where a window occasionally lights, not a dense twinkling field. ----
  const R = 1.25;
  const colStep = 1.5 * R;
  const rowStep = Math.sqrt(3) * R;
  const halfW = 18;
  const halfH = 11;

  const positions: THREE.Vector3[] = [];
  const cols = Math.ceil(halfW / colStep);
  const rows = Math.ceil(halfH / rowStep);
  for (let cx = -cols; cx <= cols; cx++) {
    const x = cx * colStep;
    const yOff = cx & 1 ? rowStep / 2 : 0;
    for (let cy = -rows; cy <= rows; cy++) {
      positions.push(new THREE.Vector3(x, cy * rowStep + yOff, (Math.random() - 0.5) * 0.6));
    }
  }
  const COUNT = positions.length;

  const geo = new THREE.CircleGeometry(R * 0.9, 6);
  const mat = new THREE.MeshBasicMaterial({ transparent: true, opacity: 0.92 });
  const mesh = new THREE.InstancedMesh(geo, mat, COUNT);
  mesh.instanceMatrix.setUsage(THREE.StaticDrawUsage);

  const dummy = new THREE.Object3D();
  const activation = new Float32Array(COUNT);
  const hue: THREE.Color[] = new Array(COUNT);
  for (let i = 0; i < COUNT; i++) {
    dummy.position.copy(positions[i]);
    dummy.updateMatrix();
    mesh.setMatrixAt(i, dummy.matrix);
    mesh.setColorAt(i, base);
    hue[i] = triad[(Math.random() * triad.length) | 0];
  }
  mesh.instanceMatrix.needsUpdate = true;
  if (mesh.instanceColor) mesh.instanceColor.needsUpdate = true;

  const group = new THREE.Group();
  group.add(mesh);
  scene.add(group);

  // ---- Pointer: parallax + the introduction (proximity ignition) ----
  let targetRX = 0;
  let targetRY = 0;
  let pointerNdcX = 0;
  let pointerNdcY = 0;
  let pointerActive = false;
  const onPointer = (e: PointerEvent) => {
    targetRY = (e.clientX / window.innerWidth - 0.5) * 0.5;
    targetRX = (e.clientY / window.innerHeight - 0.5) * 0.35;
    const rect = canvas.getBoundingClientRect();
    pointerNdcX = ((e.clientX - rect.left) / rect.width) * 2 - 1;
    pointerNdcY = -(((e.clientY - rect.top) / rect.height) * 2 - 1);
    pointerActive = pointerNdcX >= -1 && pointerNdcX <= 1 && pointerNdcY >= -1 && pointerNdcY <= 1;
  };
  window.addEventListener("pointermove", onPointer, { passive: true });

  // ---- Sizing ----
  function resize() {
    const w = host.clientWidth || window.innerWidth;
    const h = host.clientHeight || Math.round(window.innerHeight * 0.9);
    renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 1.6));
    renderer.setSize(w, h, false);
    camera.aspect = w / h;
    camera.updateProjectionMatrix();
  }
  resize();
  const onResize = () => resize();
  window.addEventListener("resize", onResize, { passive: true });
  const ro = new ResizeObserver(() => resize());
  ro.observe(host);

  // ---- Pause when off-screen or tab hidden ----
  let onScreen = true;
  const io = new IntersectionObserver(
    (entries) => {
      for (const e of entries) onScreen = e.isIntersecting;
    },
    { threshold: 0 },
  );
  io.observe(canvas);

  // ---- Animation loop ----
  const tmp = new THREE.Color();
  const probe = new THREE.Vector3();
  let last = performance.now();
  let nextSpawn = 0;
  let raf = 0;
  let running = true;

  function frame(now: number) {
    raf = requestAnimationFrame(frame);
    if (!running || document.hidden || !onScreen) {
      last = now;
      return;
    }
    const dt = Math.min((now - last) / 1000, 0.05);
    last = now;

    group.rotation.y += (targetRY - group.rotation.y) * 0.04;
    group.rotation.x += (targetRX - group.rotation.x) * 0.04;
    group.position.y = Math.sin(now * 0.0002) * 0.4;

    // Ignite a few rooms ("hosts coming online").
    nextSpawn -= dt;
    if (nextSpawn <= 0) {
      nextSpawn = spawnMin + Math.random() * spawnSpread;
      const n = 1 + ((Math.random() * batchMax) | 0);
      for (let k = 0; k < n; k++) {
        const idx = (Math.random() * COUNT) | 0;
        activation[idx] = 1;
        hue[idx] = triad[(Math.random() * triad.length) | 0];
      }
    }

    // The introduction: rooms wake toward the cursor. Unproject the pointer
    // onto the lattice plane (z≈0) and warm every room within reach.
    if (pointerActive) {
      probe.set(pointerNdcX, pointerNdcY, 0.5).unproject(camera).sub(camera.position);
      const t = -camera.position.z / probe.z;
      const px = camera.position.x + probe.x * t;
      const py = camera.position.y + probe.y * t - group.position.y;
      const reach = 3.2;
      for (let i = 0; i < COUNT; i++) {
        const dx = positions[i].x - px;
        const dy = positions[i].y - py;
        const d2 = dx * dx + dy * dy;
        if (d2 < reach * reach) {
          const a = 1 - Math.sqrt(d2) / reach;
          if (a > activation[i]) activation[i] = a;
        }
      }
    }

    // Decay + recolor active rooms.
    let dirty = false;
    for (let i = 0; i < COUNT; i++) {
      const a = activation[i];
      if (a > 0) {
        activation[i] = Math.max(0, a - dt * 0.55);
        tmp.copy(base).lerp(hue[i], activation[i]);
        mesh.setColorAt(i, tmp);
        dirty = true;
      }
    }
    if (dirty && mesh.instanceColor) mesh.instanceColor.needsUpdate = true;

    renderer.render(scene, camera);
  }
  raf = requestAnimationFrame(frame);

  return {
    set(next: HiveOptions) {
      if (next.spawnMin !== undefined) spawnMin = next.spawnMin;
      if (next.spawnSpread !== undefined) spawnSpread = next.spawnSpread;
      if (next.batchMax !== undefined) batchMax = next.batchMax;
    },
    dispose() {
      running = false;
      cancelAnimationFrame(raf);
      window.removeEventListener("pointermove", onPointer);
      window.removeEventListener("resize", onResize);
      ro.disconnect();
      io.disconnect();
      geo.dispose();
      mat.dispose();
      mesh.dispose();
      renderer.dispose();
    },
  };
}
