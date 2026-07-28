import { forwardRef, type HTMLAttributes } from "react";
import { cn } from "../cn";

export interface BentoProps extends HTMLAttributes<HTMLDivElement> {
  cols?: number;
}

// CSS-grid mixed-span layout. Spans set on cells via className (col-span-*).
export const Bento = forwardRef<HTMLDivElement, BentoProps>(
  ({ className, cols = 12, ...rest }, ref) => (
    <div
      ref={ref}
      data-cols={cols}
      className={cn(
        "grid grid-cols-2 gap-4 md:grid-cols-6 lg:grid-cols-12",
        className,
      )}
      {...rest}
    />
  ),
);
Bento.displayName = "Bento";

export type BentoCellProps = HTMLAttributes<HTMLDivElement>;

// A cell within a Bento. Pass col-span-* / row-span-* via className.
export const BentoCell = forwardRef<HTMLDivElement, BentoCellProps>(
  ({ className, ...rest }, ref) => (
    <div
      ref={ref}
      className={cn(
        "rounded-card border border-line bg-panel p-6",
        className,
      )}
      {...rest}
    />
  ),
);
BentoCell.displayName = "BentoCell";
