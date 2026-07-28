import { useEffect, useRef, type ReactNode } from "react";
import { createGLField, type GLFieldOptions } from "../gl/glField";
import { cn } from "../cn";

export interface GLFieldProps extends GLFieldOptions {
  className?: string;
  "aria-hidden"?: boolean;
  // Rendered behind the canvas; shows when WebGL2 is unavailable (never a blank box).
  fallback?: ReactNode;
}

// Thin React wrapper: mounts the vanilla GPU field on a canvas, disposes on unmount.
// The canvas fills its positioned parent; sizing is via the `nh-gl-canvas` class,
// never an inline style (CSP: style-src 'self').
export function GLField({
  className,
  kind,
  ripple,
  dprCap,
  intensity,
  amber,
  ink,
  paper,
  fallback,
  ...rest
}: GLFieldProps) {
  const ref = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    const canvas = ref.current;
    if (!canvas) return;
    const handle = createGLField(canvas, {
      kind,
      ripple,
      dprCap,
      intensity,
      amber,
      ink,
      paper,
    });
    // Mark unsupported so the fallback (behind the canvas) can show through the
    // now-transparent, non-painted canvas.
    if (!handle.supported) canvas.setAttribute("data-gl-unsupported", "true");
    return () => handle.destroy();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [kind, ripple, dprCap, intensity]);

  return (
    <>
      {fallback}
      <canvas
        ref={ref}
        aria-hidden={rest["aria-hidden"] ?? true}
        className={cn("nh-gl-canvas", className)}
      />
    </>
  );
}
