import { type FormEvent, useState } from "react";
import { Receipt, ShieldCheck, Wallet } from "lucide-react";
import {
  AnimatedNumber,
  Banner,
  Button,
  Card,
  CardBody,
  CardHeader,
  Field,
  Gauge,
  Reveal,
  Sparkline,
  Spinner,
  Stat,
  StatePill,
  Table,
  Td,
  Th,
  Tr,
} from "@nodehive/ui";
import { api, ApiError, type Billing } from "../lib/api";
import { dateRange, usd } from "../lib/format";
import { usePoll } from "../lib/usePoll";
import { PageHeader } from "../components/PageHeader";

export function BillingPage() {
  const { data, reload } = usePoll<Billing>(() => api.get<Billing>("/v1/billing"), 0);
  const [capInput, setCapInput] = useState<string | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  if (data === null) return <Spinner label="loading billing…" className="py-20" />;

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
  const capTone = capPct >= 90 ? "danger" : capPct >= 75 ? "warn" : "accent";

  // Real weekly net-spend trend, oldest → newest (ISO period_start sorts by date).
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

      <Reveal className="mb-6 grid gap-4 sm:grid-cols-3">
        <Stat
          icon={<Receipt />}
          tone="accent"
          label="Month to date"
          value={<AnimatedNumber value={data.month_to_date_usd} format={usd} />}
          sub="metered usage this calendar month"
        />
        <Stat
          icon={<Wallet />}
          tone={data.credit_balance_usd > 0 ? "ok" : "default"}
          label="Credit balance"
          value={<AnimatedNumber value={data.credit_balance_usd} format={usd} />}
          sub="applied to your next invoice"
        />
        <Stat
          icon={<ShieldCheck />}
          tone={cap === null ? "default" : capTone === "accent" ? "default" : capTone}
          label="Monthly spend cap"
          value={cap === null ? "—" : <AnimatedNumber value={cap} format={usd} />}
          sub={cap === null ? "no cap set" : "new instances refused at the cap"}
        />
      </Reveal>

      <Reveal delayMs={80}>
        <Card className="mb-6">
          <CardHeader
            title="Spend cap"
            subtitle="A hard stop for new instances once the month's metered spend reaches this amount. Leave empty to remove."
          />
          <CardBody className="space-y-5">
            {cap !== null && cap > 0 && (
              <Gauge
                value={data.month_to_date_usd}
                max={cap}
                tone={capTone}
                label="This month against your cap"
                caption={`${usd(data.month_to_date_usd)} / ${usd(cap)}`}
              />
            )}
            <form onSubmit={saveCap} className="flex items-end gap-3">
              <Field
                label="Cap (USD / month)"
                mono
                type="number"
                min="0"
                step="0.01"
                placeholder="none"
                className="w-48"
                value={capInput ?? (data.spend_cap_usd?.toString() ?? "")}
                onChange={(e) => setCapInput(e.target.value)}
              />
              <Button type="submit" variant="primary" loading={busy}>
                Save cap
              </Button>
            </form>
          </CardBody>
        </Card>
      </Reveal>

      <Reveal delayMs={160}>
        <Card>
          <CardHeader
            title="Weekly statements"
            subtitle="Emailed with a payment link; settled out of band."
            actions={
              spendTrend.length >= 2 && (
                <div className="flex items-center gap-2">
                  <span className="font-mono text-[11px] text-faint">net / wk</span>
                  <Sparkline data={spendTrend} tone="accent" ariaLabel="Net amount due per weekly statement over time" />
                </div>
              )
            }
          />
          <CardBody className="p-0">
            {data.invoices.length === 0 ? (
              <p className="px-5 py-8 text-center text-sm text-muted">
                No statements yet — your first weekly statement appears after your first billed hour.
              </p>
            ) : (
              <Table className="border-0">
                <thead>
                  <tr>
                    <Th>Period</Th>
                    <Th>Usage</Th>
                    <Th>Credits</Th>
                    <Th>Due</Th>
                    <Th>Status</Th>
                  </tr>
                </thead>
                <tbody>
                  {data.invoices.map((inv) => (
                    <Tr key={inv.period_start}>
                      <Td className="text-[13px] text-muted">{dateRange(inv.period_start, inv.period_end)}</Td>
                      <Td className="font-mono text-[13px]">{usd(inv.gross_usd)}</Td>
                      <Td className="font-mono text-[13px] text-ok">
                        {inv.credits_applied_usd > 0 ? "−" + usd(inv.credits_applied_usd) : "—"}
                      </Td>
                      <Td className="font-mono text-[13px] font-semibold">{usd(inv.net_usd)}</Td>
                      <Td>
                        <StatePill state={inv.status} tone={inv.status === "PAID" ? "ok" : inv.status === "VOID" ? "neutral" : "warn"} />
                      </Td>
                    </Tr>
                  ))}
                </tbody>
              </Table>
            )}
          </CardBody>
        </Card>
      </Reveal>
    </>
  );
}
