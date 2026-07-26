import { cn } from "../cn";

/** Loading placeholder with a shimmer sweep. Prefer over a bare spinner where
 *  the eventual layout is known — it keeps the page's shape stable. */
export function Skeleton({ className }: { className?: string }) {
  return <div aria-hidden className={cn("nh-shimmer rounded-md bg-panel-2", className)} />;
}

/** A stack of skeleton lines — quick filler for card bodies and tables. */
export function SkeletonRows({ rows = 3, className }: { rows?: number; className?: string }) {
  return (
    <div className={cn("space-y-2.5", className)} aria-hidden>
      {Array.from({ length: rows }).map((_, i) => (
        <Skeleton key={i} className={cn("h-4", i === rows - 1 ? "w-2/3" : "w-full")} />
      ))}
    </div>
  );
}
