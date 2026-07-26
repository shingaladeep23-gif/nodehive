import { type ButtonHTMLAttributes, forwardRef } from "react";
import { Loader2 } from "lucide-react";
import { cn } from "../cn";

type Variant = "primary" | "secondary" | "ghost" | "danger";
type Size = "sm" | "md" | "lg";

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant;
  size?: Size;
  loading?: boolean;
}

const variants: Record<Variant, string> = {
  primary:
    "nh-gradient-bg text-accent-fg font-medium shadow-elev hover:-translate-y-px hover:brightness-110 hover:shadow-glow active:translate-y-0 active:brightness-95 disabled:translate-y-0 disabled:shadow-none disabled:brightness-75",
  secondary:
    "bg-panel-2 border border-line text-fg hover:border-line-strong hover:bg-panel hover:-translate-y-px active:translate-y-0",
  ghost: "text-muted hover:text-fg hover:bg-panel-2",
  danger:
    "bg-danger-dim border border-danger/40 text-danger hover:border-danger hover:text-red-200",
};

const sizes: Record<Size, string> = {
  sm: "h-8 px-3 text-[13px] rounded-md gap-1.5",
  md: "h-9 px-4 text-sm rounded-lg gap-2",
  lg: "h-11 px-5 text-[15px] rounded-lg gap-2",
};

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(
  ({ variant = "secondary", size = "md", loading, className, children, disabled, ...rest }, ref) => (
    <button
      ref={ref}
      disabled={disabled || loading}
      className={cn(
        "inline-flex items-center justify-center whitespace-nowrap cursor-pointer select-none",
        "transition-all duration-150 disabled:cursor-not-allowed disabled:opacity-60",
        variants[variant],
        sizes[size],
        className,
      )}
      {...rest}
    >
      {loading && <Loader2 className="size-4 animate-spin" aria-hidden />}
      {children}
    </button>
  ),
);
Button.displayName = "Button";
