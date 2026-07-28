import {
  forwardRef,
  useId,
  type InputHTMLAttributes,
  type TextareaHTMLAttributes,
  type SelectHTMLAttributes,
  type ReactNode,
} from "react";
import { ChevronDown } from "lucide-react";
import { cn } from "../cn";

// Shared control chrome: 44px tall, 16px font (kills iOS zoom), amber focus ring.
const controlBase =
  "w-full rounded-input border bg-panel px-3.5 text-body text-ink " +
  "placeholder:text-faint transition-colors duration-[var(--dur-fast)] " +
  "ease-[var(--ease-expo)] disabled:opacity-45 disabled:pointer-events-none";

const controlHeight = "h-11"; // 44px

function ringClasses(error?: boolean) {
  return error
    ? "border-danger hover:border-danger"
    : "border-line hover:border-line-strong";
}

// ---- Field wrapper: label ABOVE, helper/error BELOW ----
export interface FieldProps {
  label?: ReactNode;
  htmlFor?: string;
  helper?: ReactNode;
  error?: ReactNode;
  required?: boolean;
  className?: string;
  children: ReactNode;
}

export function Field({
  label,
  htmlFor,
  helper,
  error,
  required,
  className,
  children,
}: FieldProps) {
  return (
    <div className={cn("flex flex-col gap-1.5", className)}>
      {label && (
        <label htmlFor={htmlFor} className="text-small font-medium text-ink">
          {label}
          {required && <span className="ml-0.5 text-amber-ink" aria-hidden="true">*</span>}
        </label>
      )}
      {children}
      {error ? (
        <span className="text-small text-danger" role="alert">
          {error}
        </span>
      ) : helper ? (
        <span className="text-small text-muted">{helper}</span>
      ) : null}
    </div>
  );
}

// ---- Input ----
export interface InputProps extends InputHTMLAttributes<HTMLInputElement> {
  error?: boolean;
}

export const Input = forwardRef<HTMLInputElement, InputProps>(
  ({ className, error, ...rest }, ref) => (
    <input
      ref={ref}
      aria-invalid={error || undefined}
      className={cn(controlBase, controlHeight, ringClasses(error), className)}
      {...rest}
    />
  ),
);
Input.displayName = "Input";

// ---- Textarea ----
export interface TextareaProps extends TextareaHTMLAttributes<HTMLTextAreaElement> {
  error?: boolean;
}

export const Textarea = forwardRef<HTMLTextAreaElement, TextareaProps>(
  ({ className, error, ...rest }, ref) => (
    <textarea
      ref={ref}
      aria-invalid={error || undefined}
      className={cn(
        controlBase,
        "min-h-24 resize-y py-2.5 leading-relaxed",
        ringClasses(error),
        className,
      )}
      {...rest}
    />
  ),
);
Textarea.displayName = "Textarea";

// ---- Select (native, with a custom chevron; no inline style) ----
export interface SelectProps extends SelectHTMLAttributes<HTMLSelectElement> {
  error?: boolean;
}

export const Select = forwardRef<HTMLSelectElement, SelectProps>(
  ({ className, error, children, ...rest }, ref) => {
    const id = useId();
    return (
      <div className="relative">
        <select
          ref={ref}
          id={id}
          aria-invalid={error || undefined}
          className={cn(
            controlBase,
            controlHeight,
            "cursor-pointer appearance-none pr-10",
            ringClasses(error),
            className,
          )}
          {...rest}
        >
          {children}
        </select>
        <ChevronDown
          size={18}
          strokeWidth={1.75}
          aria-hidden="true"
          className="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-faint"
        />
      </div>
    );
  },
);
Select.displayName = "Select";
