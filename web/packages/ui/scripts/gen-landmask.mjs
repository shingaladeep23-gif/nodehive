// Regenerates src/scene/landmask.ts from Natural Earth 110m land polygons.
//
//   node scripts/gen-landmask.mjs [--deg 1] [--src <path-or-url>]
//
// Natural Earth (naturalearthdata.com) is public domain, so the derived bitmask
// ships in-repo as generated source. That matters for CSP: the hive map needs no
// runtime fetch, so connect-src 'self' stays locked on every surface.
//
// This script is a build-time tool, never bundled. It is committed so the data
// is reproducible rather than a mystery blob.
import { readFileSync, writeFileSync, existsSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, resolve } from "node:path";

const HERE = dirname(fileURLToPath(import.meta.url));
const OUT = resolve(HERE, "../src/scene/landmask.ts");
const DEFAULT_SRC =
  "https://raw.githubusercontent.com/nvkelso/natural-earth-vector/master/geojson/ne_110m_land.geojson";

const argv = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = argv.indexOf(`--${name}`);
  return i >= 0 && argv[i + 1] ? argv[i + 1] : fallback;
};

const deg = Number(arg("deg", "1"));
const src = arg("src", DEFAULT_SRC);
if (!Number.isFinite(deg) || 360 % deg !== 0 || 180 % deg !== 0) {
  console.error(`--deg must divide 360 and 180 evenly, got ${deg}`);
  process.exit(1);
}

const WIDTH = Math.round(360 / deg);
const HEIGHT = Math.round(180 / deg);

async function loadGeoJSON(source) {
  if (existsSync(source)) return JSON.parse(readFileSync(source, "utf8"));
  const res = await fetch(source);
  if (!res.ok) throw new Error(`fetch ${source} failed: ${res.status}`);
  return res.json();
}

/** Every ring set as [outerRing, ...holes], each ring a list of [lon, lat]. */
function collectPolygons(geojson) {
  const out = [];
  for (const feature of geojson.features ?? []) {
    const g = feature.geometry;
    if (!g) continue;
    if (g.type === "Polygon") out.push(g.coordinates);
    else if (g.type === "MultiPolygon") out.push(...g.coordinates);
  }
  return out;
}

/** Even-odd ray crossing test against a single ring. */
function inRing(ring, x, y) {
  let inside = false;
  for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) {
    const [xi, yi] = ring[i];
    const [xj, yj] = ring[j];
    if (yi > y !== yj > y && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) {
      inside = !inside;
    }
  }
  return inside;
}

const geojson = await loadGeoJSON(src);
const polys = collectPolygons(geojson);
if (polys.length === 0) throw new Error("no polygons found in source");

// Bounding boxes turn the per-cell test from "check every polygon" into a few
// real ring tests, which keeps a 360x180 sweep well under a second.
const boxes = polys.map((rings) => {
  let minX = Infinity, maxX = -Infinity, minY = Infinity, maxY = -Infinity;
  for (const [x, y] of rings[0]) {
    if (x < minX) minX = x;
    if (x > maxX) maxX = x;
    if (y < minY) minY = y;
    if (y > maxY) maxY = y;
  }
  return { minX, maxX, minY, maxY };
});

function isLand(lon, lat) {
  for (let p = 0; p < polys.length; p++) {
    const b = boxes[p];
    if (lon < b.minX || lon > b.maxX || lat < b.minY || lat > b.maxY) continue;
    const rings = polys[p];
    if (!inRing(rings[0], lon, lat)) continue;
    let inHole = false;
    for (let h = 1; h < rings.length; h++) {
      if (inRing(rings[h], lon, lat)) {
        inHole = true;
        break;
      }
    }
    if (!inHole) return true;
  }
  return false;
}

// Row 0 = lat +90 (north), col 0 = lon -180. Cell centers are sampled so a
// 1-degree cell reports the land state at its middle, not its corner.
const bytes = new Uint8Array(Math.ceil((WIDTH * HEIGHT) / 8));
let landCells = 0;
for (let row = 0; row < HEIGHT; row++) {
  const lat = 90 - (row + 0.5) * deg;
  for (let col = 0; col < WIDTH; col++) {
    const lon = -180 + (col + 0.5) * deg;
    if (!isLand(lon, lat)) continue;
    const i = row * WIDTH + col;
    bytes[i >> 3] |= 1 << (i & 7);
    landCells++;
  }
}

const packed = Buffer.from(bytes).toString("base64");

writeFileSync(
  OUT,
  `// GENERATED FILE - do not edit by hand. Run scripts/gen-landmask.mjs.
//
// Equirectangular land/ocean bitmask derived from Natural Earth 110m land
// (naturalearthdata.com, public domain). Committed as source so the hive map
// needs no runtime fetch: CSP connect-src 'self' stays locked.
//
// Layout: bit i (i = row * LANDMASK_WIDTH + col), LSB first, is 1 for land.
// Row 0 is lat +90 (north pole), col 0 is lon -180. Cells are ${deg} degree(s).
// Land coverage ${((landCells / (WIDTH * HEIGHT)) * 100).toFixed(1)}% (${landCells}/${WIDTH * HEIGHT} cells, Antarctica included).

export const LANDMASK_WIDTH = ${WIDTH};
export const LANDMASK_HEIGHT = ${HEIGHT};
export const LANDMASK_DEG = ${deg};

const PACKED =
  "${packed}";

let cache: Uint8Array | null = null;

/**
 * Unpack the bitset into one byte per cell (0 ocean, 1 land). Decoded once and
 * memoized: the scene walks it during setup only.
 */
export function decodeLandmask(): Uint8Array {
  if (cache) return cache;
  const bin = atob(PACKED);
  const out = new Uint8Array(LANDMASK_WIDTH * LANDMASK_HEIGHT);
  for (let i = 0; i < out.length; i++) {
    out[i] = (bin.charCodeAt(i >> 3) >> (i & 7)) & 1;
  }
  cache = out;
  return out;
}

/** True when the cell containing this coordinate is land. */
export function isLandAt(lon: number, lat: number): boolean {
  const mask = decodeLandmask();
  const col = Math.min(
    LANDMASK_WIDTH - 1,
    Math.max(0, Math.floor((lon + 180) / LANDMASK_DEG)),
  );
  const row = Math.min(
    LANDMASK_HEIGHT - 1,
    Math.max(0, Math.floor((90 - lat) / LANDMASK_DEG)),
  );
  return mask[row * LANDMASK_WIDTH + col] === 1;
}
`,
);

console.log(
  `landmask ${WIDTH}x${HEIGHT} (${deg}deg) · land ${landCells}/${WIDTH * HEIGHT} ` +
    `= ${((landCells / (WIDTH * HEIGHT)) * 100).toFixed(1)}% · base64 ${packed.length} chars`,
);
console.log(`wrote ${OUT}`);
