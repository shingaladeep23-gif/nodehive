import { Card, Skeleton } from "@nodehive/ui";

/**
 * Designed loading states. These replace bare centered spinners on data
 * surfaces so the page keeps its shape while data arrives (no layout jump,
 * no blank void). Shimmer animation is a CSS class (CSP-safe).
 */

// A KPI/metric strip placeholder: N uniform tiles matching the real grid.
export function SkeletonStats({ count = 3 }: { count?: number }) {
  return (
    <div className="mb-6 grid gap-3 sm:grid-cols-3">
      {Array.from({ length: count }).map((_, i) => (
        <Card key={i} className="space-y-3">
          <Skeleton className="h-2.5 w-20" />
          <Skeleton className="h-7 w-24" />
          <Skeleton className="h-2.5 w-28" />
        </Card>
      ))}
    </div>
  );
}

// A hairline-table placeholder: header rule + N shimmer rows.
export function SkeletonTable({ rows = 5, cols = 4 }: { rows?: number; cols?: number }) {
  return (
    <Card className="p-0">
      <div className="border-b border-line px-6 py-3.5">
        <Skeleton className="h-2.5 w-24" />
      </div>
      <div className="divide-y divide-line">
        {Array.from({ length: rows }).map((_, r) => (
          <div key={r} className="flex items-center gap-6 px-6 py-4">
            {Array.from({ length: cols }).map((_, c) => (
              <Skeleton
                key={c}
                className={c === 0 ? "h-3 w-40" : "h-3 flex-1 max-w-24"}
              />
            ))}
          </div>
        ))}
      </div>
    </Card>
  );
}
