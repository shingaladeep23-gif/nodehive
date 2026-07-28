import { forwardRef, type ButtonHTMLAttributes } from "react";
import { cn } from "../cn";

export interface TagChipProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  active?: boolean;
}

// Hairline-outlined pill chip (filter/tag). Amber outline when active.
export const TagChip = forwardRef<HTMLButtonElement, TagChipProps>(
  ({ active = false, className, ...rest }, ref) => (
    <button
      ref={ref}
      type="button"
      aria-pressed={active}
      className={cn(
        "inline-flex items-center gap-1.5 rounded-pill border px-3 py-1 text-small",
        "transition-colors duration-[var(--dur-fast)] ease-[var(--ease-expo)]",
        active
          ? "border-amber text-amber-ink"
          : "border-line text-muted hover:border-line-strong hover:text-ink",
        className,
      )}
      {...rest}
    />
  ),
);
TagChip.displayName = "TagChip";
