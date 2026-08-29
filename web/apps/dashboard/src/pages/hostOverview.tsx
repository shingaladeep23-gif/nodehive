import { Link, useNavigate } from "react-router-dom";
import { Activity, ArrowRight, Coins, HardDrive, Plus } from "lucide-react";
import {
  AnimatedNumber,
  Banner,
  Button,
  Card,
  EmptyState,
  Sparkline,
  Stat,
} from "@nodehive/ui";
import { useHostAggregate } from "../lib/hostAggregate";
import { dateRange, duration, usd } from "../lib/format";
import { PageHeader } from "../components/PageHeader";
import { StatePill } from "../components/StatePill";
import { SkeletonStats } from "../components/Loaders";

/**
 * The hosting front door. It answers, in order, the three questions a host
 * actually opens the console with: did my machines earn, are they reachable,
 * and when do I get paid. Everything else is a click away.
 */
export function HostOverviewPage() {
  const nav = useNavigate();
  const { data, error } = useHostAggregate();

  if (error) return <Banner tone="danger">{error.message}</Banner>;

  if (!data) {
    return (
      <>
        <PageHeader eyebrow="Hosting" title="Overview" />
        <SkeletonStats count={4} />
      </>
    );
  }

  if (data.hosts.length === 0) {
    return (
      <>
        <PageHeader
          eyebrow="Hosting"
          title="Overview"
          subtitle="Lend a GPU you already own. You keep a share of every hour it actually bills."
        />
        <EmptyState
          icon={HardDrive}
          title="No machines enrolled"
          body="Enroll a machine to get a one-time installer token. The founder reviews it and flips it online once the enrollment and burn-in checks pass."
          action={
            <Button
              variant="primary"
              icon={<Plus className="size-4" />}
              onClick={() => nav("/host/machines?enroll=1")}
            >
              Enroll a machine
            </Button>
          }
        />
      </>
    );
  }

  // Weeks arrive newest-first; the sparkline reads left-to-right in time.
  const trend = [...data.weeks].reverse().map((w) => w.host_share_usd);
  const latest = data.weeks[0];
  const prior = data.weeks[1];
  const delta =
    latest && prior && prior.host_share_usd > 0
      ? Math.round(((latest.host_share_usd - prior.host_share_usd) / prior.host_share_usd) * 100)
      : null;

  return (
    <>
      <PageHeader
        eyebrow="Hosting"
        title="Overview"
        subtitle="Your machines, and what they have actually billed. Idle and offline hours bill nothing, so they pay nothing."
        actions={
          <Button
            variant="ghost"
            icon={<Plus className="size-4" />}
            onClick={() => nav("/host/machines?enroll=1")}
          >
            Enroll a machine
          </Button>
        }
      />

      <div className="nh-stagger mb-6 grid gap-4 lg:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]">
        {/* The earnings instrument is the reason a host opens this page, so it
            gets the largest cell and the only accent. */}
        <Card>
          <div className="flex items-start justify-between gap-4">
            <div className="min-w-0">
              <div className="eyebrow mb-2 flex items-center gap-1.5 text-faint">
                <Coins className="size-3.5 text-amber-ink" /> Lifetime earnings
              </div>
              <div className="font-mono text-[2.5rem] leading-none tracking-[-0.03em] text-ink tnum">
                <AnimatedNumber
                  value={data.totalShareUsd}
                  format={{ style: "currency", currency: "USD" }}
                />
              </div>
              <p className="mt-2 text-small text-muted">
                {data.hostSharePct !== null
                  ? `Your ${Math.round(data.hostSharePct * 100)}% share of revenue billed on your machines.`
                  : "Your share of revenue billed on your machines."}
              </p>
            </div>
            {trend.length >= 2 && (
              <Sparkline data={trend} tone="amber" width={128} height={44} className="shrink-0" />
            )}
          </div>

          {latest && (
            <div className="mt-6 flex flex-wrap items-end gap-x-8 gap-y-3 border-t border-line pt-4">
              <div>
                <div className="eyebrow text-faint">Latest week</div>
                <div className="mt-1 font-mono text-[15px] font-medium text-ink tnum">
                  {usd(latest.host_share_usd)}
                </div>
                <div className="mt-0.5 text-[12px] text-faint">
                  {dateRange(latest.period_start, latest.period_end)}
                </div>
              </div>
              <div>
                <div className="eyebrow text-faint">Billed GPU time</div>
                <div className="mt-1 font-mono text-[15px] text-muted tnum">
                  {duration(latest.gpu_seconds)}
                </div>
              </div>
              {delta !== null && (
                <div>
                  <div className="eyebrow text-faint">vs prior week</div>
                  <div
                    className={`mt-1 font-mono text-[15px] tnum ${
                      delta > 0 ? "text-ok" : delta < 0 ? "text-muted" : "text-muted"
                    }`}
                  >
                    {delta > 0 ? "+" : ""}
                    {delta}%
                  </div>
                </div>
              )}
            </div>
          )}

          <Link
            to="/host/earnings"
            className="mt-5 inline-flex items-center gap-1.5 font-mono text-[13px] text-muted transition-colors hover:text-amber-ink"
          >
            Week-by-week breakdown <ArrowRight className="size-3.5" />
          </Link>
        </Card>

        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-1">
          <Card>
            <Stat
              label="Machines online"
              value={
                <span className="tnum">
                  <AnimatedNumber value={data.online} />
                  <span className="text-faint"> / {data.hosts.length}</span>
                </span>
              }
              delta={data.unreachable > 0 ? `${data.unreachable} not reachable` : "all reachable"}
              deltaTone={data.unreachable > 0 ? "danger" : "ok"}
            />
          </Card>
          <Card>
            <Stat
              label="Renting right now"
              value={<AnimatedNumber value={data.activeRentals} />}
              delta="active instances on your machines"
              deltaTone="muted"
            />
          </Card>
        </div>
      </div>

      <Card className="p-0">
        <div className="flex items-center justify-between gap-4 p-6 pb-4">
          <div>
            <h2 className="flex items-center gap-2 text-h3 font-medium text-ink">
              <Activity className="size-4 text-amber-ink" /> Machines
            </h2>
            <p className="mt-1 text-small text-muted">
              Reachability is measured from the last agent heartbeat.
            </p>
          </div>
          <Link
            to="/host/machines"
            className="shrink-0 font-mono text-[13px] text-muted transition-colors hover:text-amber-ink"
          >
            all machines
          </Link>
        </div>
        <ul className="border-t border-line">
          {data.hosts.slice(0, 5).map((h) => {
            const earned = data.byHost[h.id]?.total_share_usd;
            return (
              <li key={h.id} className="border-b border-line last:border-b-0">
                <Link
                  to={`/host/machines/${h.id}`}
                  className="flex flex-wrap items-center gap-x-4 gap-y-2 px-6 py-3.5 transition-colors hover:bg-panel-2"
                >
                  <span className="min-w-0 flex-1 truncate font-mono text-[13px] text-ink">
                    {h.name}
                  </span>
                  <StatePill state={h.status} />
                  {(h.status === "ONLINE" || h.status === "DRAINING") && !h.host_reachable && (
                    <StatePill state="UNREACHABLE" />
                  )}
                  <span className="font-mono text-[13px] text-muted tnum">
                    {h.active_instances} active
                  </span>
                  <span className="w-20 text-right font-mono text-[13px] text-ink tnum">
                    {earned === undefined ? "-" : usd(earned)}
                  </span>
                </Link>
              </li>
            );
          })}
        </ul>
      </Card>
    </>
  );
}
