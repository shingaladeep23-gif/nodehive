// @nodehive/ui - shared design system (consumed as source, no build step).

export { cn } from "./cn";

// Signature swarm.
export { SwarmField } from "./SwarmField";
export type { SwarmFieldProps } from "./SwarmField";
export { createSwarm } from "./swarm";
export type { SwarmOptions } from "./swarm";

// GPU shader field (WebGL2, CSP-safe). Primary signature surface; swarm is the fallback.
export { GLField } from "./components/GLField";
export type { GLFieldProps } from "./components/GLField";
export { createGLField } from "./gl/glField";
export type {
  GLFieldOptions,
  GLFieldKind,
  GLFieldHandle,
} from "./gl/glField";

// The three.js hive map is landing-only and is NOT exported from this barrel on
// purpose: importing it here would pull ~460 kB of scene library into the two
// React apps that must stay lean. Landing reaches it directly via
// `@nodehive/ui/scene`. In-app surfaces use GLField or SwarmField above.

// Actions.
export { Button } from "./components/Button";
export type { ButtonProps } from "./components/Button";
export { Spinner } from "./components/Spinner";
export type { SpinnerProps } from "./components/Spinner";

// Surfaces.
export { Card } from "./components/Card";
export type { CardProps } from "./components/Card";
export { Panel } from "./components/Panel";
export type { PanelProps } from "./components/Panel";
export { Bento, BentoCell } from "./components/Bento";
export type { BentoProps, BentoCellProps } from "./components/Bento";

// Data / telemetry.
export { Stat } from "./components/Stat";
export type { StatProps } from "./components/Stat";
export { Sparkline } from "./components/Sparkline";
export type { SparklineProps } from "./components/Sparkline";
export { AnimatedNumber } from "./components/AnimatedNumber";
export type { AnimatedNumberProps } from "./components/AnimatedNumber";
export { Gauge } from "./components/Gauge";
export type { GaugeProps } from "./components/Gauge";

// Status / labels.
export { StatusTag } from "./components/StatusTag";
export type { StatusTagProps, StatusState } from "./components/StatusTag";
export { Badge } from "./components/Badge";
export type { BadgeProps } from "./components/Badge";
export { TagChip } from "./components/TagChip";
export type { TagChipProps } from "./components/TagChip";
export { Eyebrow } from "./components/Eyebrow";
export type { EyebrowProps } from "./components/Eyebrow";
export { Banner } from "./components/Banner";
export type { BannerProps } from "./components/Banner";

// Forms.
export { Field, Input, Textarea, Select } from "./components/Field";
export type {
  FieldProps,
  InputProps,
  TextareaProps,
  SelectProps,
} from "./components/Field";

// Data display.
export { Table, THead, TBody, TR, TH, TD } from "./components/Table";

// Feedback / overlays.
export { Modal } from "./components/Modal";
export type { ModalProps } from "./components/Modal";
export { Drawer } from "./components/Drawer";
export type { DrawerProps } from "./components/Drawer";
export { EmptyState } from "./components/EmptyState";
export type { EmptyStateProps } from "./components/EmptyState";
export { Skeleton } from "./components/Skeleton";
export type { SkeletonProps } from "./components/Skeleton";
export { CodeBlock } from "./components/CodeBlock";
export type { CodeBlockProps } from "./components/CodeBlock";
export { Stepper } from "./components/Stepper";
export type { StepperProps, Step } from "./components/Stepper";

// Motion.
export { Reveal } from "./components/Reveal";
export type { RevealProps } from "./components/Reveal";
export { SplitReveal } from "./components/SplitReveal";
export type { SplitRevealProps } from "./components/SplitReveal";

// Brand.
export { Logo } from "./components/Logo";
export type { LogoProps } from "./components/Logo";
