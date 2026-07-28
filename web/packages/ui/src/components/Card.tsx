import { forwardRef, type HTMLAttributes } from "react";
import { cn } from "../cn";

export interface CardProps extends HTMLAttributes<HTMLDivElement> {
  interactive?: boolean;
}

// Elevated surface: lifts from canvas by tone + hairline, never shadow.
export const Card = forwardRef<HTMLDivElement, CardProps>(
  ({ className, interactive = false, ...rest }, ref) => (
    <div
      ref={ref}
      className={cn(
        "rounded-card border border-line bg-panel p-6",
        interactive &&
          "transition-colors duration-[var(--dur-base)] ease-[var(--ease-expo)] hover:border-line-strong",
        className,
      )}
      {...rest}
    />
  ),
);
Card.displayName = "Card";
