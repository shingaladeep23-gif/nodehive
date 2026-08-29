// Bridges live CSS custom properties from theme.css into contexts CSS cannot
// reach: WebGL/three.js color uniforms and Canvas2D fillStyle/strokeStyle
// strings. Read at init instead of duplicating hex values as JS constants —
// that duplication is exactly what went stale across the v4->v5 dark flip
// (hiveMap's DEFAULT_INK and swarm's GRAPHITE/LINK all silently hardcoded
// the old --color-ink value, #0f1012). See design/DESIGN-DIRECTION-V5.md.

/** [r, g, b] as 0-255 integers, the natural unit for canvas rgba() strings. */
export type RGB255 = [number, number, number];

const HEX_RE = /^#([0-9a-f]{6})$/i;

/** Parses a `#rrggbb` string. Returns `fallback` unchanged if the string
 * doesn't match (unset property, or a non-hex value such as an rgba()). */
export function parseHexRGB(hex: string, fallback: RGB255): RGB255 {
  const m = HEX_RE.exec(hex.trim());
  if (!m) return fallback;
  const n = parseInt(m[1], 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

/** Reads `--color-x` from :root and parses it as `#rrggbb`. `fallback`
 * covers SSR/no-DOM and the should-never-happen case where the token stops
 * being a hex color; keep it in sync with theme.css's current value. */
export function readThemeRGB(varName: string, fallback: RGB255): RGB255 {
  if (typeof window === "undefined" || typeof getComputedStyle !== "function") {
    return fallback;
  }
  const raw = getComputedStyle(document.documentElement).getPropertyValue(varName);
  return parseHexRGB(raw, fallback);
}
