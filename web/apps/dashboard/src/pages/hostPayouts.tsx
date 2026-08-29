import { type FormEvent, useState } from "react";
import { Banknote } from "lucide-react";
import {
  Banner,
  Button,
  Card,
  EmptyState,
  Field,
  Input,
  Select,
  Table,
  TBody,
  TD,
  TH,
  THead,
  TR,
} from "@nodehive/ui";
import { api, ApiError, type Payout } from "../lib/api";
import { dateRange, dateStr, usd } from "../lib/format";
import { usePoll } from "../lib/usePoll";
import { PageHeader } from "../components/PageHeader";
import { StatePill } from "../components/StatePill";
import { SkeletonTable } from "../components/Loaders";

export function HostPayoutsPage() {
  const { data: payouts, error } = usePoll<Payout[]>(() => api.get<Payout[]>("/v1/payouts"), 0);

  return (
    <>
      <PageHeader
        eyebrow="Hosting"
        title="Payouts"
        subtitle="Monthly bank transfer with an itemized statement. A payout covers hours billed in the period, not hours your machine was merely switched on."
      />

      {error && <Banner tone="danger" className="mb-4">{error.message}</Banner>}

      {payouts === null ? (
        <SkeletonTable rows={3} cols={4} />
      ) : payouts.length === 0 ? (
        <EmptyState
          icon={Banknote}
          title="No payouts yet"
          body="Your first payout is prepared after a full billing period with billed hours on it. Add a payout account below so the transfer is not held up."
        />
      ) : (
        <Card className="p-0">
          <Table>
            <THead>
              <TR className="hover:bg-transparent">
                <TH className="pl-6">Period</TH>
                <TH>Amount</TH>
                <TH>Status</TH>
                <TH className="pr-6">Paid</TH>
              </TR>
            </THead>
            <TBody>
              {payouts.map((p) => (
                <TR key={p.period_start}>
                  <TD className="pl-6 text-[13px] text-muted">
                    {dateRange(p.period_start, p.period_end)}
                  </TD>
                  <TD className="font-mono text-[13px] font-medium">{usd(p.amount_usd)}</TD>
                  <TD>
                    <div className="flex items-center gap-2">
                      <StatePill state={p.status} />
                      {p.hold_reason && (
                        <span className="text-[12px] text-danger">{p.hold_reason}</span>
                      )}
                    </div>
                  </TD>
                  <TD className="pr-6 text-[13px] text-muted">
                    {p.paid_at ? dateStr(p.paid_at) : "-"}
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </Card>
      )}

      <PayoutAccountCard />
    </>
  );
}

function PayoutAccountCard() {
  const [method, setMethod] = useState("wise");
  const [details, setDetails] = useState("");
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    setSaved(false);
    try {
      await api.put("/v1/payout-account", { method, details: { account: details } });
      setSaved(true);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "save failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card className="mt-6">
      <h2 className="text-h3 font-medium text-ink">Payout account</h2>
      <p className="mt-1 text-small text-muted">Where your monthly host earnings are sent.</p>
      <div className="mt-4">
        {error && <Banner tone="danger" className="mb-3">{error}</Banner>}
        {saved && (
          <Banner tone="ok" className="mb-3">
            Payout account saved. It will be verified before the first transfer.
          </Banner>
        )}
        <form onSubmit={save} className="flex flex-wrap items-end gap-3">
          <Field label="Method" htmlFor="payout-method" className="w-44">
            <Select id="payout-method" value={method} onChange={(e) => setMethod(e.target.value)}>
              <option value="wise">Wise</option>
              <option value="razorpayx">RazorpayX</option>
              <option value="mor">Merchant of record</option>
              <option value="manual">Manual / bank transfer</option>
            </Select>
          </Field>
          <Field label="Account reference" htmlFor="payout-details" className="min-w-64 flex-1">
            <Input
              id="payout-details"
              required
              placeholder="account / IBAN / UPI"
              className="font-mono"
              value={details}
              onChange={(e) => setDetails(e.target.value)}
            />
          </Field>
          <Button type="submit" variant="primary" loading={busy}>
            Save
          </Button>
        </form>
      </div>
    </Card>
  );
}
