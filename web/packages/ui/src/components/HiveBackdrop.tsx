import { cn } from "../cn";

/**
 * Ambient "living hive" backdrop — pure CSS + inline SVG (no WebGL, no workers,
 * no blob:). Safe under every surface's CSP, including the hostapp's strictest
 * `default-src 'none'; style-src 'self'; img-src 'self' data:`. Mount once per
 * surface, behind the content (it is `fixed inset-0 -z-10`).
 *
 * Layers, back to front: a faint blueprint dot-grid, a slow drifting aurora,
 * two oversized honeycomb rings (the hive motif), and a vignette that fades
 * everything into the base so foreground text keeps its contrast.
 */
export function HiveBackdrop({
  className,
  aurora = true,
}: {
  className?: string;
  aurora?: boolean;
}) {
  return (
    <div
      aria-hidden
      className={cn("pointer-events-none fixed inset-0 -z-10 overflow-hidden bg-bg", className)}
    >
      <div className="nh-grid-bg absolute inset-0 opacity-60" />
      {aurora && <div className="nh-aurora" />}

      <svg
        className="absolute -right-40 -top-44 size-[42rem] opacity-[0.07]"
        viewBox="0 0 200 200"
        fill="none"
      >
        <defs>
          <linearGradient id="nh-bd-g" x1="0" y1="0" x2="200" y2="200" gradientUnits="userSpaceOnUse">
            <stop stopColor="#ffd75e" />
            <stop offset="0.55" stopColor="#ffb300" />
            <stop offset="1" stopColor="#ff7a00" />
          </linearGradient>
        </defs>
        <polygon points="100,4 183,52 183,148 100,196 17,148 17,52" stroke="url(#nh-bd-g)" strokeWidth="1.4" />
        <polygon points="100,38 154,69 154,131 100,162 46,131 46,69" stroke="url(#nh-bd-g)" strokeWidth="1" />
        <polygon points="100,72 125,86 125,114 100,128 75,114 75,86" stroke="url(#nh-bd-g)" strokeWidth="0.8" />
      </svg>

      <div className="absolute inset-0 bg-[radial-gradient(125%_80%_at_50%_-10%,transparent_45%,var(--color-bg)_100%)]" />
    </div>
  );
}
