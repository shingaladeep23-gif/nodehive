import { StatusTag, type StatusState } from "@nodehive/ui";

// Maps NodeHive lifecycle/status strings onto the design-system StatusTag.
// Instance, host, invoice, payout, and role states all resolve here so the
// pages stay declarative. Live/transitional states pulse via the "live" tag.
const TRANSITIONAL = new Set(["REQUESTED", "SCHEDULED", "PROVISIONING", "DELETING"]);

const OK = new Set(["RUNNING", "ONLINE", "PAID", "ACTIVE"]);
const WARN = new Set(["DRAINING", "PENDING", "DUE", "SENT"]);
const DANGER = new Set(["FAILED", "UNREACHABLE", "QUARANTINED", "HELD"]);
const IDLE = new Set(["DESTROYED", "RETIRED", "VOID"]);

function resolve(state: string): StatusState {
  const s = state.toUpperCase();
  if (TRANSITIONAL.has(s)) return "live";
  if (OK.has(s)) return s === "RUNNING" || s === "ONLINE" || s === "ACTIVE" ? "live" : "ok";
  if (WARN.has(s)) return "warn";
  if (DANGER.has(s)) return "danger";
  if (IDLE.has(s)) return "idle";
  return "idle";
}

export interface StatePillProps {
  state: string;
  // Optional explicit override for the resolved semantic tone.
  tone?: StatusState;
  className?: string;
}

export function StatePill({ state, tone, className }: StatePillProps) {
  const resolved = tone ?? resolve(state);
  return (
    <StatusTag state={resolved} className={className}>
      {state.toLowerCase()}
    </StatusTag>
  );
}
