import { cn } from "../cn";

/** Hexagon "hive" mark — gradient refresh of site/assets/favicon.svg. */
export function LogoMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" className={cn("size-7", className)} aria-hidden>
      <defs>
        <linearGradient id="nh-logo-g" x1="4" y1="2" x2="28" y2="30" gradientUnits="userSpaceOnUse">
          <stop stopColor="#ffd75e" />
          <stop offset="0.55" stopColor="#ffb300" />
          <stop offset="1" stopColor="#ff7a00" />
        </linearGradient>
      </defs>
      <polygon points="16,2 28,9 28,23 16,30 4,23 4,9" fill="url(#nh-logo-g)" />
      <polygon points="16,8 22,11.5 22,20.5 16,24 10,20.5 10,11.5" fill="#050505" opacity="0.85" />
      <polygon points="16,12 18.5,13.5 18.5,18.5 16,20 13.5,18.5 13.5,13.5" fill="#fff" opacity="0.9" />
    </svg>
  );
}

export function Logo({ className, wordmark = true }: { className?: string; wordmark?: boolean }) {
  return (
    <span className={cn("inline-flex items-center gap-2.5", className)}>
      <LogoMark />
      {wordmark && (
        <span className="font-mono text-[15px] font-semibold tracking-tight text-fg">
          Node<span className="nh-gradient-text">Hive</span>
        </span>
      )}
    </span>
  );
}
