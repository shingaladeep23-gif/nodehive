import {
  type InputHTMLAttributes,
  type ReactNode,
  type TextareaHTMLAttributes,
  forwardRef,
  useId,
} from "react";
import { cn } from "../cn";

export interface FieldProps extends InputHTMLAttributes<HTMLInputElement> {
  label: ReactNode;
  hint?: ReactNode;
  error?: ReactNode;
  mono?: boolean;
}

function Feedback({ hint, error }: { hint?: ReactNode; error?: ReactNode }) {
  if (error) return <p className="mt-1.5 text-[13px] text-red-400">{error}</p>;
  if (hint) return <p className="mt-1.5 text-[13px] text-faint">{hint}</p>;
  return null;
}

/** Labeled input with hint + inline error (error rendered next to the field, not page-top). */
export const Field = forwardRef<HTMLInputElement, FieldProps>(
  ({ label, hint, error, mono, className, id, ...rest }, ref) => {
    const autoId = useId();
    const inputId = id ?? autoId;
    return (
      <div className={className}>
        <label htmlFor={inputId} className="mb-1.5 block text-[13px] font-medium text-fg">
          {label}
        </label>
        <input
          ref={ref}
          id={inputId}
          aria-invalid={!!error}
          className={cn(
            "w-full rounded-lg border bg-bg px-3 py-2 text-sm text-fg placeholder:text-faint",
            "transition-colors duration-150 focus:outline-none",
            mono && "font-mono",
            error ? "border-danger" : "border-line focus:border-accent",
          )}
          {...rest}
        />
        <Feedback hint={hint} error={error} />
      </div>
    );
  },
);
Field.displayName = "Field";

export interface TextAreaProps extends TextareaHTMLAttributes<HTMLTextAreaElement> {
  label: ReactNode;
  hint?: ReactNode;
  error?: ReactNode;
}

export const TextArea = forwardRef<HTMLTextAreaElement, TextAreaProps>(
  ({ label, hint, error, className, id, ...rest }, ref) => {
    const autoId = useId();
    const inputId = id ?? autoId;
    return (
      <div className={className}>
        <label htmlFor={inputId} className="mb-1.5 block text-[13px] font-medium text-fg">
          {label}
        </label>
        <textarea
          ref={ref}
          id={inputId}
          aria-invalid={!!error}
          className={cn(
            "w-full rounded-lg border bg-bg px-3 py-2 font-mono text-[13px] text-fg placeholder:text-faint",
            "transition-colors duration-150 focus:outline-none",
            error ? "border-danger" : "border-line focus:border-accent",
          )}
          {...rest}
        />
        <Feedback hint={hint} error={error} />
      </div>
    );
  },
);
TextArea.displayName = "TextArea";
