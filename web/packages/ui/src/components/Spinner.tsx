import { cn } from "../cn";

export interface SpinnerProps {
  size?: number;
  className?: string;
  label?: string;
}

// SVG spinner. Rotation via CSS keyframe class (no inline style).
export function Spinner({ size = 16, className, label = "Loading" }: SpinnerProps) {
  return (
    <svg
      className={cn("spin shrink-0", className)}
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      role="status"
      aria-label={label}
    >
      <circle
        cx="12"
        cy="12"
        r="9"
        stroke="currentColor"
        strokeWidth="2.25"
        strokeOpacity="0.2"
      />
      <path
        d="M21 12a9 9 0 0 0-9-9"
        stroke="currentColor"
        strokeWidth="2.25"
        strokeLinecap="round"
      />
    </svg>
  );
}
