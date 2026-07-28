import { forwardRef, type ButtonHTMLAttributes, type ReactNode } from "react";
import { cn } from "../cn";
import { Spinner } from "./Spinner";

type Variant = "primary" | "ghost" | "quiet";
type Size = "sm" | "md" | "lg";

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant;
  size?: Size;
  loading?: boolean;
  icon?: ReactNode;
  iconRight?: ReactNode;
}

const base =
  "inline-flex items-center justify-center gap-2 rounded-pill font-medium " +
  "select-none whitespace-nowrap transition-colors duration-[var(--dur-base)] " +
  "ease-[var(--ease-expo)] active:translate-y-px disabled:opacity-45 " +
  "disabled:pointer-events-none";

const variants: Record<Variant, string> = {
  primary:
    "bg-amber text-on-amber hover:bg-amber-2",
  ghost:
    "bg-panel text-ink border border-line hover:border-line-strong",
  quiet:
    "bg-transparent text-ink hover:bg-line",
};

const sizes: Record<Size, string> = {
  sm: "h-8 px-3 text-small",
  md: "h-10 px-5 text-small",
  lg: "h-12 px-7 text-body",
};

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(
  (
    {
      variant = "primary",
      size = "md",
      loading = false,
      icon,
      iconRight,
      className,
      children,
      disabled,
      ...rest
    },
    ref,
  ) => {
    return (
      <button
        ref={ref}
        className={cn(base, variants[variant], sizes[size], className)}
        disabled={disabled || loading}
        aria-busy={loading || undefined}
        {...rest}
      >
        {loading ? (
          <Spinner size={size === "lg" ? 18 : 15} />
        ) : (
          icon && <span className="inline-flex shrink-0">{icon}</span>
        )}
        {children}
        {iconRight && !loading && (
          <span className="inline-flex shrink-0">{iconRight}</span>
        )}
      </button>
    );
  },
);
Button.displayName = "Button";
