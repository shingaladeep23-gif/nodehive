import { useEffect, useRef } from "react";
import { createSwarm, type SwarmOptions } from "./swarm";
import { cn } from "./cn";

export interface SwarmFieldProps extends SwarmOptions {
  className?: string;
  "aria-hidden"?: boolean;
}

// Thin React wrapper: mounts the vanilla swarm on a canvas, disposes on unmount.
export function SwarmField({
  className,
  nodeCount,
  linkDistance,
  ignitionRadius,
  liveFraction,
  ...rest
}: SwarmFieldProps) {
  const ref = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    const canvas = ref.current;
    if (!canvas) return;
    const swarm = createSwarm(canvas, {
      nodeCount,
      linkDistance,
      ignitionRadius,
      liveFraction,
    });
    return () => swarm.destroy();
  }, [nodeCount, linkDistance, ignitionRadius, liveFraction]);

  return (
    <canvas
      ref={ref}
      aria-hidden={rest["aria-hidden"] ?? true}
      className={cn("nh-swarm-canvas", className)}
    />
  );
}
