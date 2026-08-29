import { Link } from "react-router-dom";
import { Coins } from "lucide-react";
import {
  AnimatedNumber,
  Banner,
  Card,
  EmptyState,
  Sparkline,
  Stat,
  Table,
  TBody,
  TD,
  TH,
  THead,
  TR,
} from "@nodehive/ui";
import { useHostAggregate } from "../lib/hostAggregate";
import { dateRange, duration, usd } from "../lib/format";
import { PageHeader } from "../components/PageHeader";
import { SkeletonStats, SkeletonTable } from "../components/Loaders";

/**
 * Fleet-wide earnings. The gross column is shown next to the host share on
 * purpose: a host should be able to check the split themselves rather than
 * take our word for the number at the end of the row.
 */
export function HostEarningsPage() {
  const { data, error } = useHostAggregate(0);

  if (error) return <Banner tone="danger">{error.message}</Banner>;
  if (!data) {
    return (
      <>
        <PageHeader eyebrow="Hosting" title="Earnings" />
        <SkeletonStats count={3} />
        <SkeletonTable rows={5} cols={4} />
      </>
    );
  }

  const trend = [...data.weeks].reverse().map((w) => w.host_share_usd);
  const totalSeconds = data.weeks.reduce((a, w) => a + w.gpu_seconds, 0);
  const totalGross = data.weeks.reduce((a, w) => a + w.gross_usd, 0);

  return (
    <>
      <PageHeader
        eyebrow="Hosting"
        title="Earnings"
        subtitle="GPU-hours actually billed on your machines. Offline or idle hours bill nothing, so they pay nothing."
      />

      {data.weeks.length === 0 ? (
        <EmptyState
          icon={Coins}
          title="No billed hours yet"
          body="Once a renter runs an instance on one of your machines, the billed hours and your share appear here, week by week."
        />
      ) : (
        <>
          <div className="nh-stagger mb-6 grid gap-3 sm:grid-cols-3">
            <Card>
              <Stat
                label="Your share"
                value={
                  <AnimatedNumber
                    value={data.totalShareUsd}
                    format={{ style: "currency", currency: "USD" }}
                  />
                }
                delta={
                  data.hostSharePct !== null
                    ? `${Math.round(data.hostSharePct * 100)}% of billed revenue`
                    : undefined
                }
                deltaTone="muted"
                spark={trend.length >= 2 ? trend : undefined}
                sparkTone="amber"
              />
            </Card>
            <Card>
              <Stat label="Gross billed" value={usd(totalGross)} delta="before your share" deltaTone="muted" />
            </Card>
            <Card>
              <Stat label="Billed GPU time" value={duration(totalSeconds)} delta="all machines" deltaTone="muted" />
            </Card>
          </div>

          <Card className="p-0">
            <div className="p-6 pb-4">
              <h2 className="flex items-center gap-2 text-h3 font-medium text-ink">
                <Coins className="size-4 text-amber-ink" /> Week by week
              </h2>
              <p className="mt-1 text-small text-muted">All machines combined, newest first.</p>
            </div>
            <Table>
              <THead>
                <TR className="hover:bg-transparent">
                  <TH className="pl-6">Week</TH>
                  <TH>Billed GPU time</TH>
                  <TH>Gross</TH>
                  <TH className="pr-6">Your share</TH>
                </TR>
              </THead>
              <TBody>
                {data.weeks.map((w) => (
                  <TR key={w.period_start}>
                    <TD className="pl-6 text-[13px] text-muted">
                      {dateRange(w.period_start, w.period_end)}
                    </TD>
                    <TD className="font-mono text-[13px]">{duration(w.gpu_seconds)}</TD>
                    <TD className="font-mono text-[13px] text-muted">{usd(w.gross_usd)}</TD>
                    <TD className="pr-6 font-mono text-[13px] font-medium text-ok">
                      {usd(w.host_share_usd)}
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          </Card>

          {data.hosts.length > 1 && (
            <Card className="mt-6 p-0">
              <div className="p-6 pb-4">
                <h2 className="text-h3 font-medium text-ink">By machine</h2>
                <p className="mt-1 text-small text-muted">Lifetime share earned per enrolled machine.</p>
              </div>
              <Table>
                <THead>
                  <TR className="hover:bg-transparent">
                    <TH className="pl-6">Machine</TH>
                    <TH>Billed GPU time</TH>
                    <TH className="pr-6">Your share</TH>
                  </TR>
                </THead>
                <TBody>
                  {data.hosts.map((h) => {
                    const e = data.byHost[h.id];
                    const secs = e?.weeks.reduce((a, w) => a + w.gpu_seconds, 0) ?? 0;
                    return (
                      <TR key={h.id}>
                        <TD className="pl-6 font-mono text-[13px]">
                          <Link to={`/host/machines/${h.id}`} className="hover:text-amber-ink">
                            {h.name}
                          </Link>
                        </TD>
                        <TD className="font-mono text-[13px] text-muted">{duration(secs)}</TD>
                        <TD className="pr-6 font-mono text-[13px] font-medium">
                          {e ? usd(e.total_share_usd) : "-"}
                        </TD>
                      </TR>
                    );
                  })}
                </TBody>
              </Table>
            </Card>
          )}
        </>
      )}
    </>
  );
}
