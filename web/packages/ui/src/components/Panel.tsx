import { forwardRef, type HTMLAttributes } from "react";
import { cn } from "../cn";

export type PanelProps = HTMLAttributes<HTMLDivElement>;

// Larger structural surface with the panel radius.
export const Panel = forwardRef<HTMLDivElement, PanelProps>(
  ({ className, ...rest }, ref) => (
    <div
      ref={ref}
      className={cn("rounded-panel border border-line bg-panel p-8", className)}
      {...rest}
    />
  ),
);
Panel.displayName = "Panel";
