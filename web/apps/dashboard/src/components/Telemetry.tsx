import {
  AnimatedNumber,
  Gauge,
  Panel,
  Sparkline,
  StatusTag,
} from "@nodehive/ui";
import { usd } from "../lib/format";

export interface TelemetryProps {
  monthToDate: number;
  creditBalance: number;
  cap: number | null;
  // Real weekly net-spend series, oldest to newest.
  spendTrend: number[];
  reachable: number;
  running: number;
  active: number;
  // True when at least one reachable box is accruing right now.
  live: boolean;
  // Billing not yet loaded: render the number slots quietly instead of 0.
  pending?: boolean;
}

function MiniStat({
  label,
  value,
  note,
  tone = "muted",
}: {
  label: string;
  value: string | number;
  note?: string;
  tone?: "ok" | "amber" | "muted";
}) {
  return (
    <div className="px-6 py-5">
      <div className="eyebrow">{label}</div>
      <div className="mt-2 tnum text-h2 font-medium leading-none tracking-[-0.015em] text-ink">
        {value}
      </div>
      {note && (
        <div
          className={
            "mt-2 text-[12px] " +
            (tone === "ok"
              ? "text-ok"
              : tone === "amber"
                ? "text-amber-ink"
                : "text-muted")
          }
        >
          {note}
        </div>
      )}
    </div>
  );
}

/**
 * The dashboard's signature moment: a live usage instrument. Real month-to-date
 * spend rendered large (count-up on first paint only), the weekly net-spend
 * trend as a sparkline, an amber cap gauge, and an amber live dot that pulses
 * only while a box is genuinely accruing. Everything here is real API data.
 */
export function Telemetry({
  monthToDate,
  creditBalance,
  cap,
  spendTrend,
  reachable,
  running,
  active,
  live,
  pending = false,
}: TelemetryProps) {
  const capPct = cap && cap > 0 ? Math.min(1, monthToDate / cap) : 0;

  return (
    <Panel className="mb-6 overflow-hidden p-0">
      <div className="flex items-center justify-between border-b border-line px-6 py-3.5 sm:px-8">
        <span className="eyebrow">Live telemetry</span>
        {live ? (
          <StatusTag state="live">accruing now</StatusTag>
        ) : (
          <StatusTag state="idle">idle</StatusTag>
        )}
      </div>

      <div className="grid gap-px bg-line lg:grid-cols-12">
        {/* Hero metric: month-to-date spend + weekly trend. */}
        <div className="bg-panel px-6 py-7 sm:px-8 lg:col-span-7">
          <div className="flex items-baseline justify-between gap-4">
            <span className="eyebrow">Month to date</span>
            <span className="font-mono text-[11px] text-faint">reachable hours only</span>
          </div>
          <div className="mt-3 tnum text-display font-medium leading-none tracking-[-0.02em] text-ink">
            {pending ? (
              <span className="text-faint">-</span>
            ) : (
              <AnimatedNumber
                value={monthToDate}
                format={{ style: "currency", currency: "USD" }}
              />
            )}
          </div>
          {spendTrend.length >= 2 ? (
            <div className="mt-6">
              <Sparkline
                data={spendTrend}
                tone="amber"
                fill
                width={480}
                height={48}
                className="w-full"
              />
              <div className="mt-2 flex items-center justify-between font-mono text-[11px] text-faint">
                <span>net per week</span>
                <span>last {spendTrend.length} statements</span>
              </div>
            </div>
          ) : (
            <p className="mt-6 text-small text-muted">
              Your spend trend appears here after your first weekly statement.
            </p>
          )}
        </div>

        {/* Cap gauge, or credit balance when no cap is set. */}
        <div className="flex items-center gap-5 bg-panel px-6 py-7 sm:px-8 lg:col-span-5">
          {cap && cap > 0 ? (
            <>
              <Gauge value={capPct} label={`${Math.round(capPct * 100)}%`} size={104} />
              <div>
                <div className="eyebrow">Monthly cap</div>
                <div className="mt-2 tnum font-mono text-small text-ink">
                  {usd(monthToDate)} / {usd(cap)}
                </div>
                <p className="mt-1.5 max-w-[22ch] text-[12px] text-muted">
                  New instances are refused once you reach the cap.
                </p>
              </div>
            </>
          ) : (
            <div>
              <div className="eyebrow">Credit balance</div>
              <div className="mt-2 tnum text-h1 font-medium leading-none tracking-[-0.02em] text-ink">
                {pending ? (
                  <span className="text-faint">-</span>
                ) : (
                  <AnimatedNumber
                    value={creditBalance}
                    format={{ style: "currency", currency: "USD" }}
                  />
                )}
              </div>
              <p className="mt-2 max-w-[24ch] text-[12px] text-muted">
                Applied to your next invoice. Set a spend cap in Billing.
              </p>
            </div>
          )}
        </div>
      </div>

      {/* Uniform KPI strip: real counts with honest context. */}
      <div className="grid grid-cols-2 divide-line border-t border-line bg-panel sm:grid-cols-4 sm:divide-x">
        <MiniStat
          label="Reachable"
          value={reachable}
          note={reachable > 0 ? "accruing billing" : "none accruing"}
          tone={reachable > 0 ? "amber" : "muted"}
        />
        <MiniStat label="Running" value={running} note="booted VMs" />
        <MiniStat label="Active" value={active} note="not destroyed" />
        <MiniStat
          label="Credit"
          value={pending ? "-" : usd(creditBalance)}
          note={creditBalance > 0 ? "on next invoice" : "no credit"}
          tone={creditBalance > 0 ? "ok" : "muted"}
        />
      </div>
    </Panel>
  );
}
