import { cn } from "../cn";

export interface EyebrowProps extends React.HTMLAttributes<HTMLSpanElement> {
  // Wrap the label in [ brackets ] for the instrument look.
  bracket?: boolean;
}

// Mono uppercase label. Rationed (see anti-slop: ~1 per 3 sections).
export function Eyebrow({ bracket = false, className, children, ...rest }: EyebrowProps) {
  return (
    <span className={cn("eyebrow inline-flex items-center gap-1", className)} {...rest}>
      {bracket && <span aria-hidden="true" className="text-faint">[</span>}
      {children}
      {bracket && <span aria-hidden="true" className="text-faint">]</span>}
    </span>
  );
}
