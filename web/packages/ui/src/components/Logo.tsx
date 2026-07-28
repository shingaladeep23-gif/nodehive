import { cn } from "../cn";

export interface LogoProps {
  // "auto" uses currentColor for the wordmark (works on light + dark band).
  className?: string;
  showWordmark?: boolean;
  size?: number;
  "aria-label"?: string;
}

// NodeHive wordmark + small amber hive/hex mark. The hex fill is always amber;
// the wordmark inherits currentColor so it reads on light and on the dark band.
export function Logo({
  className,
  showWordmark = true,
  size = 22,
  ...rest
}: LogoProps) {
  return (
    <span
      className={cn("inline-flex items-center gap-2 text-ink", className)}
      {...rest}
    >
      <svg
        width={size}
        height={size}
        viewBox="0 0 24 24"
        fill="none"
        aria-hidden="true"
        className="shrink-0"
      >
        {/* Outer hexagon (hairline, currentColor). */}
        <path
          d="M12 2.2 20.5 7v10L12 21.8 3.5 17V7z"
          stroke="currentColor"
          strokeWidth="1.5"
          strokeLinejoin="round"
          opacity="0.85"
        />
        {/* Inner amber cell (the live node). */}
        <path
          d="M12 7.6 16.3 10v4L12 16.4 7.7 14v-4z"
          fill="var(--color-amber)"
        />
      </svg>
      {showWordmark && (
        <span className="text-h3 font-medium tracking-[-0.01em]">
          NodeHive
        </span>
      )}
    </span>
  );
}
