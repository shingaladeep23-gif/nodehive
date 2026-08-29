import { type FormEvent, useState } from "react";
import {
  AnimatedNumber,
  Banner,
  Button,
  Card,
  Field,
  Gauge,
  Input,
  Sparkline,
  Stat,
  Table,
  TBody,
  TD,
  TH,
  THead,
  TR,
} from "@nodehive/ui";
import { api, ApiError, type Billing } from "../lib/api";
import { dateRange, usd } from "../lib/format";
import { usePoll } from "../lib/usePoll";
import { PageHeader } from "../components/PageHeader";
import { StatePill } from "../components/StatePill";
import { SkeletonStats, SkeletonTable } from "../components/Loaders";

export function BillingPage() {
  const { data, reload } = usePoll<Billing>(() => api.get<Billing>("/v1/billing"), 0);
  const [capInput, setCapInput] = useState<string | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  if (data === null) {
    return (
      <>
        <PageHeader
          eyebrow="Account"
          title="Billing"
          subtitle="Billed only for reachable hours; unreachable hours are credited on your weekly statement. No card is stored before you choose to pay one."
        />
        <SkeletonStats count={3} />
        <SkeletonTable rows={4} cols={5} />
      </>
    );
  }

  async function saveCap(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const v = capInput?.trim();
      await api.put("/v1/billing/spend-cap", { cap_usd: v ? Number(v) : null });
      setCapInput(null);
      await reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "update failed");
    } finally {
      setBusy(false);
    }
  }

  const cap = data.spend_cap_usd;
  const capPct = cap && cap > 0 ? (data.month_to_date_usd / cap) * 100 : 0;

  // Real weekly net-spend trend, oldest to newest (ISO period_start sorts by date).
  const spendTrend = [...data.invoices]
    .sort((a, b) => a.period_start.localeCompare(b.period_start))
    .map((i) => i.net_usd);

  return (
    <>
      <PageHeader
        eyebrow="Account"
        title="Billing"
        subtitle="Billed only for reachable hours; unreachable hours are credited on your weekly statement. No card is stored before you choose to pay one."
      />
      {error && <Banner tone="danger" className="mb-4">{error}</Banner>}

      <div className="nh-stagger mb-6 grid gap-4 sm:grid-cols-3">
        <Card>
          <Stat
            label="Month to date"
            value={<AnimatedNumber value={data.month_to_date_usd} format={{ style: "currency", currency: "USD" }} />}
            delta="metered usage this calendar month"
            deltaTone="muted"
          />
        </Card>
        <Card>
          <Stat
            label="Credit balance"
            value={<AnimatedNumber value={data.credit_balance_usd} format={{ style: "currency", currency: "USD" }} />}
            delta="applied to your next invoice"
            deltaTone={data.credit_balance_usd > 0 ? "ok" : "muted"}
          />
        </Card>
        <Card>
          <Stat
            label="Monthly spend cap"
            value={cap === null ? "-" : <AnimatedNumber value={cap} format={{ style: "currency", currency: "USD" }} />}
            delta={cap === null ? "no cap set" : "new instances refused at the cap"}
            deltaTone="muted"
          />
        </Card>
      </div>

      <Card className="mb-6">
        <h2 className="text-h3 font-medium text-ink">Spend cap</h2>
        <p className="mt-1 text-small text-muted">
          A hard stop for new instances once the month's metered spend reaches this amount. Leave empty
          to remove.
        </p>
        <div className="mt-5 space-y-5">
          {cap !== null && cap > 0 && (
            <div className="flex items-center gap-5">
              <Gauge value={capPct / 100} label={`${Math.round(capPct)}%`} />
              <div className="text-small text-muted">
                <div className="font-mono text-ink">
                  {usd(data.month_to_date_usd)} / {usd(cap)}
                </div>
                <div className="mt-1">This month against your cap.</div>
              </div>
            </div>
          )}
          <form onSubmit={saveCap} className="flex items-end gap-3">
            <Field label="Cap (USD / month)" htmlFor="cap" className="w-48">
              <Input
                id="cap"
                type="number"
                min="0"
                step="0.01"
                placeholder="none"
                className="font-mono"
                value={capInput ?? (data.spend_cap_usd?.toString() ?? "")}
                onChange={(e) => setCapInput(e.target.value)}
              />
            </Field>
            <Button type="submit" variant="primary" loading={busy}>
              Save cap
            </Button>
          </form>
        </div>
      </Card>

      <Card className="p-0">
        <div className="flex flex-wrap items-start justify-between gap-4 p-6 pb-4">
          <div>
            <h2 className="text-h3 font-medium text-ink">Weekly statements</h2>
            <p className="mt-1 text-small text-muted">Emailed with a payment link; settled out of band.</p>
          </div>
          {/* Two points can only draw a straight line, which reads as a trend
              without being one. Wait for a third week. */}
          {spendTrend.length >= 3 && (
            <div className="flex items-center gap-2">
              <span className="font-mono text-[11px] text-faint">net / wk</span>
              <Sparkline data={spendTrend} tone="amber" />
            </div>
          )}
        </div>
        {data.invoices.length === 0 ? (
          <p className="px-6 py-8 text-center text-small text-muted">
            No statements yet. Your first weekly statement appears after your first billed hour.
          </p>
        ) : (
          <Table>
            <THead>
              <TR className="hover:bg-transparent">
                <TH className="pl-6">Period</TH>
                <TH>Usage</TH>
                <TH>Credits</TH>
                <TH>Due</TH>
                <TH className="pr-6">Status</TH>
              </TR>
            </THead>
            <TBody>
              {data.invoices.map((inv) => (
                <TR key={inv.period_start}>
                  <TD className="pl-6 text-[13px] text-muted">{dateRange(inv.period_start, inv.period_end)}</TD>
                  <TD className="font-mono text-[13px]">{usd(inv.gross_usd)}</TD>
                  <TD className="font-mono text-[13px] text-ok">
                    {inv.credits_applied_usd > 0 ? "-" + usd(inv.credits_applied_usd) : "-"}
                  </TD>
                  <TD className="font-mono text-[13px] font-medium">{usd(inv.net_usd)}</TD>
                  <TD className="pr-6">
                    <StatePill state={inv.status} />
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        )}
      </Card>
    </>
  );
}
