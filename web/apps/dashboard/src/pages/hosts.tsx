import { type FormEvent, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { Coins, HardDrive, Plus, Server, Trash2 } from "lucide-react";
import {
  AnimatedNumber,
  Banner,
  Button,
  Card,
  CodeBlock,
  EmptyState,
  Field,
  Input,
  Modal,
  Reveal,
  Select,
  Sparkline,
  Spinner,
  Stat,
  Table,
  TBody,
  TD,
  TH,
  THead,
  TR,
} from "@nodehive/ui";
import { api, ApiError, type HostEarnings, type HostRow, type Payout } from "../lib/api";
import { ageStr, dateRange, duration, usd } from "../lib/format";
import { usePoll } from "../lib/usePoll";
import { PageHeader } from "../components/PageHeader";
import { StatePill } from "../components/StatePill";
import { TypedConfirmModal } from "../components/TypedConfirmModal";

export function HostsPage() {
  const nav = useNavigate();
  const { data, reload } = usePoll<HostRow[]>(() => api.get<HostRow[]>("/v1/hosts"), 30000);
  const { data: payouts } = usePoll<Payout[]>(() => api.get<Payout[]>("/v1/payouts"), 0);
  const online = data?.filter((h) => h.status === "ONLINE").length ?? 0;
  const activeVms = data?.reduce((a, h) => a + h.active_instances, 0) ?? 0;
  const [enrollOpen, setEnrollOpen] = useState(false);
  const [name, setName] = useState("");
  const [gpu, setGpu] = useState("");
  const [minted, setMinted] = useState<{ host_id: string; enrollment_token: string } | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function enroll(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      setMinted(await api.post<{ host_id: string; enrollment_token: string }>("/v1/hosts", { name, gpu_model: gpu }));
      setName("");
      setGpu("");
      await reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "enrollment failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader
        eyebrow="Hosting"
        title="My hosts"
        subtitle="Machines you rent out. You earn 65% of the revenue your GPU bills, paid monthly."
        actions={
          <Button
            variant="primary"
            icon={<Plus className="size-4" />}
            onClick={() => {
              setMinted(null);
              setEnrollOpen(true);
            }}
          >
            Enroll a machine
          </Button>
        }
      />

      {data && data.length > 0 && (
        <div className="mb-6 grid gap-3 sm:grid-cols-3">
          <Card>
            <Stat label="Hosts" value={<AnimatedNumber value={data.length} />} />
          </Card>
          <Card>
            <Stat
              label="Online"
              value={<AnimatedNumber value={online} />}
              delta="taking placements"
              deltaTone={online > 0 ? "ok" : "muted"}
            />
          </Card>
          <Card>
            <Stat
              label="Active VMs"
              value={<AnimatedNumber value={activeVms} />}
              delta="renting right now"
              deltaTone="muted"
            />
          </Card>
        </div>
      )}

      {data === null ? (
        <div className="grid place-items-center py-20 text-muted">
          <Spinner size={20} label="Loading hosts" />
        </div>
      ) : data.length === 0 ? (
        <EmptyState
          icon={HardDrive}
          title="No hosts yet"
          body="Enroll a dedicated Ubuntu 24.04 machine. You'll get a one-time token for the installer; the founder reviews and flips it online."
          action={
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEnrollOpen(true)}>
              Enroll a machine
            </Button>
          }
        />
      ) : (
        <Card className="p-0">
          <Table>
            <THead>
              <TR className="hover:bg-transparent">
                <TH className="pl-6">Name</TH>
                <TH>Status</TH>
                <TH>Agent</TH>
                <TH>Active VMs</TH>
                <TH className="pr-6">Heartbeat</TH>
              </TR>
            </THead>
            <TBody>
              {data.map((h) => (
                <TR key={h.id} className="cursor-pointer" onClick={() => nav(`/hosts/${h.id}`)}>
                  <TD className="pl-6 font-mono text-[13px]">
                    <Link to={`/hosts/${h.id}`} className="hover:text-amber-ink">
                      {h.name}
                    </Link>
                  </TD>
                  <TD>
                    <div className="flex items-center gap-2">
                      <StatePill state={h.status} />
                      {(h.status === "ONLINE" || h.status === "DRAINING") && !h.host_reachable && (
                        <StatePill state="UNREACHABLE" />
                      )}
                    </div>
                  </TD>
                  <TD className="font-mono text-[13px] text-muted">{h.agent_version ?? "-"}</TD>
                  <TD className="font-mono text-[13px]">{h.active_instances}</TD>
                  <TD className="pr-6 text-[13px] text-muted">
                    {h.last_heartbeat_at ? ageStr(h.last_heartbeat_at) + " ago" : "never"}
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </Card>
      )}

      {payouts && payouts.length > 0 && (
        <Card className="mt-6 p-0">
          <div className="p-6 pb-4">
            <h2 className="text-h3 font-medium text-ink">Payouts</h2>
            <p className="mt-1 text-small text-muted">Monthly bank transfer with an itemized statement.</p>
          </div>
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
                  <TD className="pl-6 text-[13px] text-muted">{dateRange(p.period_start, p.period_end)}</TD>
                  <TD className="font-mono text-[13px] font-medium">{usd(p.amount_usd)}</TD>
                  <TD>
                    <div className="flex items-center gap-2">
                      <StatePill state={p.status} />
                      {p.hold_reason && <span className="text-[12px] text-danger">{p.hold_reason}</span>}
                    </div>
                  </TD>
                  <TD className="pr-6 text-[13px] text-muted">
                    {p.paid_at ? new Date(p.paid_at).toLocaleDateString() : "-"}
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </Card>
      )}

      <PayoutAccountCard />

      <Modal open={enrollOpen} onClose={() => setEnrollOpen(false)} title="Enroll a machine">
        {minted ? (
          <div className="space-y-3">
            <Banner tone="ok">
              Host created. Run the installer on the machine with this one-time token. It expires in 72
              hours and is shown only once.
            </Banner>
            <CodeBlock code={minted.enrollment_token} label="enrollment token" />
            <div className="flex justify-end">
              <Button variant="primary" onClick={() => setEnrollOpen(false)}>
                Done
              </Button>
            </div>
          </div>
        ) : (
          <form onSubmit={enroll} className="space-y-4">
            {error && <Banner tone="danger">{error}</Banner>}
            <Field label="Host name" htmlFor="host-name" helper="Lowercase letters, digits, hyphens.">
              <Input
                id="host-name"
                required
                placeholder="garage-rig"
                pattern="[a-z0-9-]{1,63}"
                className="font-mono"
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            </Field>
            <Field
              label="GPU model"
              htmlFor="host-gpu"
              helper="Descriptive only. The agent reports the authoritative inventory."
            >
              <Input
                id="host-gpu"
                placeholder="RTX 4090"
                value={gpu}
                onChange={(e) => setGpu(e.target.value)}
              />
            </Field>
            <p className="text-[12px] leading-relaxed text-faint">
              Creating a host records your acceptance of the Host Agreement. Supply is reviewed: the
              founder flips your host online after the enrollment and burn-in checks pass.
            </p>
            <div className="flex justify-end gap-2">
              <Button type="button" variant="ghost" onClick={() => setEnrollOpen(false)}>
                Cancel
              </Button>
              <Button type="submit" variant="primary" loading={busy}>
                Create + get token
              </Button>
            </div>
          </form>
        )}
      </Modal>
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

export function HostDetailPage() {
  const { id = "" } = useParams();
  const nav = useNavigate();
  const { data: host, error, reload } = usePoll<HostRow>(() => api.get<HostRow>(`/v1/hosts/${id}`), 30000, [id]);
  const { data: earnings } = usePoll<HostEarnings>(() => api.get<HostEarnings>(`/v1/hosts/${id}/earnings`), 0, [id]);
  const earnTrend = earnings
    ? [...earnings.weeks]
        .sort((a, b) => a.period_start.localeCompare(b.period_start))
        .map((w) => w.host_share_usd)
    : [];
  const [retireOpen, setRetireOpen] = useState(false);
  const [actionErr, setActionErr] = useState("");
  const [busy, setBusy] = useState(false);

  if (error) return <Banner tone="danger">{error.message}</Banner>;
  if (!host) {
    return (
      <div className="grid place-items-center py-20 text-muted">
        <Spinner size={20} label="Loading host" />
      </div>
    );
  }

  async function retire() {
    setBusy(true);
    setActionErr("");
    try {
      await api.del(`/v1/hosts/${id}`);
      nav("/hosts");
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : "retire failed");
      setRetireOpen(false);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader
        eyebrow="Hosting"
        title={
          <span className="flex flex-wrap items-center gap-3">
            {host.name}
            <StatePill state={host.status} />
            {(host.status === "ONLINE" || host.status === "DRAINING") && !host.host_reachable && (
              <StatePill state="UNREACHABLE" />
            )}
          </span>
        }
        subtitle={`enrolled ${ageStr(host.created_at)} ago · agent ${host.agent_version ?? "not yet registered"}`}
        actions={
          host.status !== "RETIRED" && (
            <Button
              variant="ghost"
              icon={<Trash2 className="size-4" />}
              className="text-danger hover:border-danger"
              onClick={() => setRetireOpen(true)}
            >
              Retire host
            </Button>
          )
        }
      />
      {actionErr && <Banner tone="danger" className="mb-4">{actionErr}</Banner>}

      <Reveal className="mb-6 grid gap-4 sm:grid-cols-3">
        <Card>
          <Stat label="Active instances" value={host.active_instances} />
        </Card>
        <Card>
          <Stat
            label="Last heartbeat"
            value={host.last_heartbeat_at ? ageStr(host.last_heartbeat_at) : "never"}
            delta={host.host_reachable ? "reachable" : "not reachable"}
            deltaTone={host.host_reachable ? "ok" : "danger"}
          />
        </Card>
        <Card>
          <Stat
            label="Lifetime earnings"
            value={
              earnings ? (
                <AnimatedNumber value={earnings.total_share_usd} format={{ style: "currency", currency: "USD" }} />
              ) : (
                "..."
              )
            }
            delta={earnings ? `${Math.round(earnings.host_share_pct * 100)}% of billed revenue` : undefined}
            deltaTone="muted"
            spark={earnTrend.length >= 2 ? earnTrend : undefined}
            sparkTone="amber"
          />
        </Card>
      </Reveal>

      <Card className="p-0">
        <div className="p-6 pb-4">
          <h2 className="flex items-center gap-2 text-h3 font-medium text-ink">
            <Coins className="size-4 text-amber-ink" /> Weekly earnings
          </h2>
          <p className="mt-1 text-small text-muted">
            GPU-hours actually billed on this machine. Offline or idle hours bill nothing, so they pay
            nothing.
          </p>
        </div>
        {!earnings || earnings.weeks.length === 0 ? (
          <p className="px-6 py-8 text-center text-small text-muted">No billed hours yet.</p>
        ) : (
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
              {earnings.weeks.map((wk) => (
                <TR key={wk.period_start}>
                  <TD className="pl-6 text-[13px] text-muted">{dateRange(wk.period_start, wk.period_end)}</TD>
                  <TD className="font-mono text-[13px]">{duration(wk.gpu_seconds)}</TD>
                  <TD className="font-mono text-[13px] text-muted">{usd(wk.gross_usd)}</TD>
                  <TD className="pr-6 font-mono text-[13px] font-medium text-ok">{usd(wk.host_share_usd)}</TD>
                </TR>
              ))}
            </TBody>
          </Table>
        )}
      </Card>

      <AvailabilityCard hostID={id} onSaved={() => void reload()} />

      <TypedConfirmModal
        open={retireOpen}
        onClose={() => setRetireOpen(false)}
        onConfirm={() => void retire()}
        busy={busy}
        title="Retire host"
        expected={host.name}
        confirmLabel="Retire"
        description="Retiring revokes the agent's tokens permanently. Active instances block retirement; an ONLINE host must be drained first."
      />

      <button
        type="button"
        onClick={() => nav("/hosts")}
        className="mt-8 cursor-pointer font-mono text-[13px] text-faint transition-colors hover:text-muted"
      >
        all hosts
      </button>
    </>
  );
}

const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];

interface AvailWindow {
  dow: number;
  start: string;
  end: string;
}

function AvailabilityCard({ hostID, onSaved }: { hostID: string; onSaved: () => void }) {
  const [windows, setWindows] = useState<AvailWindow[]>([]);
  const [always, setAlways] = useState(true);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    setSaved(false);
    try {
      await api.put(`/v1/hosts/${hostID}/availability`, always ? null : { windows });
      setSaved(true);
      onSaved();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "save failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card className="mt-6">
      <h2 className="text-h3 font-medium text-ink">Availability</h2>
      <p className="mt-1 text-small text-muted">
        When this machine serves instances. Always-on earns the most; windows let you keep evenings for
        yourself.
      </p>
      <div className="mt-4">
        {error && <Banner tone="danger" className="mb-3">{error}</Banner>}
        {saved && <Banner tone="ok" className="mb-3">Availability updated.</Banner>}
        <form onSubmit={save} className="space-y-4">
          <label className="flex cursor-pointer items-center gap-2.5 text-small">
            <input
              type="checkbox"
              checked={always}
              onChange={(e) => setAlways(e.target.checked)}
              className="size-4 cursor-pointer accent-amber"
            />
            Always available (24/7)
          </label>
          {!always && (
            <div className="space-y-2">
              {windows.map((w, i) => (
                <div key={i} className="flex flex-wrap items-center gap-2">
                  <Select
                    aria-label="Day of week"
                    className="w-28"
                    value={w.dow}
                    onChange={(e) =>
                      setWindows(windows.map((x, j) => (j === i ? { ...x, dow: Number(e.target.value) } : x)))
                    }
                  >
                    {DAYS.map((d, di) => (
                      <option key={d} value={di}>
                        {d}
                      </option>
                    ))}
                  </Select>
                  <Input
                    type="time"
                    aria-label="Start time"
                    className="w-32 font-mono"
                    value={w.start}
                    onChange={(e) =>
                      setWindows(windows.map((x, j) => (j === i ? { ...x, start: e.target.value } : x)))
                    }
                  />
                  <span className="text-muted">to</span>
                  <Input
                    type="time"
                    aria-label="End time"
                    className="w-32 font-mono"
                    value={w.end}
                    onChange={(e) =>
                      setWindows(windows.map((x, j) => (j === i ? { ...x, end: e.target.value } : x)))
                    }
                  />
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    aria-label="Remove window"
                    onClick={() => setWindows(windows.filter((_, j) => j !== i))}
                  >
                    <Trash2 className="size-4" />
                  </Button>
                </div>
              ))}
              <Button
                type="button"
                variant="ghost"
                size="sm"
                icon={<Plus className="size-4" />}
                onClick={() => setWindows([...windows, { dow: 1, start: "09:00", end: "18:00" }])}
              >
                Add window
              </Button>
            </div>
          )}
          <Button type="submit" variant="primary" loading={busy}>
            Save availability
          </Button>
        </form>
      </div>
    </Card>
  );
}
