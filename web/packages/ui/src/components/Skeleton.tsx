import { cn } from "../cn";

export type SkeletonProps = React.HTMLAttributes<HTMLDivElement>;

// Shimmer placeholder. Animation via CSS class (CSP-safe). Size via className.
export function Skeleton({ className, ...rest }: SkeletonProps) {
  return (
    <div
      aria-hidden="true"
      className={cn("shimmer rounded-control", className)}
      {...rest}
    />
  );
}
