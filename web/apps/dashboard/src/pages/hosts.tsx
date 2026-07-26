import { type FormEvent, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { Activity, Coins, HardDrive, Plus, Server, Trash2 } from "lucide-react";
import {
  AnimatedNumber,
  Banner,
  Button,
  Card,
  CardBody,
  CardHeader,
  CodeBlock,
  EmptyState,
  Field,
  Modal,
  Reveal,
  Sparkline,
  Spinner,
  Stat,
  StatePill,
  Table,
  Td,
  Th,
  Tr,
  TypedConfirmModal,
} from "@nodehive/ui";
import { api, ApiError, type HostEarnings, type HostRow, type Payout } from "../lib/api";
import { ageStr, dateRange, duration, usd } from "../lib/format";
import { usePoll } from "../lib/usePoll";
import { PageHeader } from "../components/PageHeader";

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
          <Button variant="primary" onClick={() => { setMinted(null); setEnrollOpen(true); }}>
            <Plus className="size-4" /> Enroll a machine
          </Button>
        }
      />

      {data && data.length > 0 && (
        <div className="mb-6 grid gap-3 sm:grid-cols-3">
          <Stat icon={<HardDrive />} label="Hosts" value={<AnimatedNumber value={data.length} />} />
          <Stat
            icon={<Activity />}
            tone={online > 0 ? "ok" : "default"}
            label="Online"
            value={<AnimatedNumber value={online} />}
            sub="taking placements"
          />
          <Stat
            icon={<Server />}
            tone={activeVms > 0 ? "accent" : "default"}
            label="Active VMs"
            value={<AnimatedNumber value={activeVms} />}
            sub="renting right now"
          />
        </div>
      )}

      {data === null ? (
        <Spinner label="loading hosts…" className="py-20" />
      ) : data.length === 0 ? (
        <EmptyState
          icon={<HardDrive />}
          title="No hosts yet"
          body="Enroll a dedicated Ubuntu 24.04 machine. You'll get a one-time token for the installer; the founder reviews and flips it online."
          action={
            <Button variant="primary" onClick={() => setEnrollOpen(true)}>
              <Plus className="size-4" /> Enroll a machine
            </Button>
          }
        />
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>Name</Th>
              <Th>Status</Th>
              <Th>Agent</Th>
              <Th>Active VMs</Th>
              <Th>Heartbeat</Th>
            </tr>
          </thead>
          <tbody>
            {data.map((h) => (
              <Tr key={h.id} clickable onClick={() => nav(`/hosts/${h.id}`)}>
                <Td className="font-mono text-[13px]">
                  <Link to={`/hosts/${h.id}`} className="hover:text-accent">{h.name}</Link>
                </Td>
                <Td>
                  <div className="flex items-center gap-2">
                    <StatePill state={h.status} />
                    {(h.status === "ONLINE" || h.status === "DRAINING") && !h.host_reachable && (
                      <StatePill state="UNREACHABLE" tone="danger" />
                    )}
                  </div>
                </Td>
                <Td className="font-mono text-[13px] text-muted">{h.agent_version ?? "—"}</Td>
                <Td className="font-mono text-[13px]">{h.active_instances}</Td>
                <Td className="text-[13px] text-muted">
                  {h.last_heartbeat_at ? ageStr(h.last_heartbeat_at) + " ago" : "never"}
                </Td>
              </Tr>
            ))}
          </tbody>
        </Table>
      )}

      {payouts && payouts.length > 0 && (
        <Card className="mt-6">
          <CardHeader title="Payouts" subtitle="Monthly bank transfer with an itemized statement." />
          <CardBody className="p-0">
            <Table className="border-0">
              <thead>
                <tr>
                  <Th>Period</Th>
                  <Th>Amount</Th>
                  <Th>Status</Th>
                  <Th>Paid</Th>
                </tr>
              </thead>
              <tbody>
                {payouts.map((p) => (
                  <Tr key={p.period_start}>
                    <Td className="text-[13px] text-muted">{dateRange(p.period_start, p.period_end)}</Td>
                    <Td className="font-mono text-[13px] font-semibold">{usd(p.amount_usd)}</Td>
                    <Td>
                      <div className="flex items-center gap-2">
                        <StatePill state={p.status} tone={p.status === "PAID" ? "ok" : p.status === "HELD" ? "danger" : "warn"} />
                        {p.hold_reason && <span className="text-[12px] text-danger">{p.hold_reason}</span>}
                      </div>
                    </Td>
                    <Td className="text-[13px] text-muted">{p.paid_at ? new Date(p.paid_at).toLocaleDateString() : "—"}</Td>
                  </Tr>
                ))}
              </tbody>
            </Table>
          </CardBody>
        </Card>
      )}

      <PayoutAccountCard />

      <Modal open={enrollOpen} onClose={() => setEnrollOpen(false)} title="Enroll a machine">
        {minted ? (
          <div className="space-y-3">
            <Banner tone="ok">
              Host created. Run the installer on the machine with this one-time token — it expires in
              72 hours and is shown only once.
            </Banner>
            <CodeBlock code={minted.enrollment_token} prompt="" label="enrollment token" />
            <div className="flex justify-end">
              <Button variant="primary" onClick={() => setEnrollOpen(false)}>Done</Button>
            </div>
          </div>
        ) : (
          <form onSubmit={enroll} className="space-y-4">
            {error && <Banner tone="danger">{error}</Banner>}
            <Field
              label="Host name"
              mono
              required
              placeholder="garage-rig"
              hint="Lowercase letters, digits, hyphens."
              pattern="[a-z0-9-]{1,63}"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
            <Field
              label="GPU model"
              placeholder="RTX 4090"
              hint="Descriptive only — the agent reports the authoritative inventory."
              value={gpu}
              onChange={(e) => setGpu(e.target.value)}
            />
            <p className="text-[12px] leading-relaxed text-faint">
              Creating a host records your acceptance of the Host Agreement. Supply is reviewed: the
              founder flips your host online after the enrollment + burn-in checks pass.
            </p>
            <div className="flex justify-end gap-2">
              <Button type="button" variant="ghost" onClick={() => setEnrollOpen(false)}>Cancel</Button>
              <Button type="submit" variant="primary" loading={busy}>Create + get token</Button>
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
      <CardHeader title="Payout account" subtitle="Where your monthly host earnings are sent." />
      <CardBody>
        {error && <Banner tone="danger" className="mb-3">{error}</Banner>}
        {saved && <Banner tone="ok" className="mb-3">Payout account saved — it will be verified before the first transfer.</Banner>}
        <form onSubmit={save} className="flex flex-wrap items-end gap-3">
          <div>
            <label htmlFor="payout-method" className="mb-1.5 block text-[13px] font-medium text-fg">Method</label>
            <select
              id="payout-method"
              value={method}
              onChange={(e) => setMethod(e.target.value)}
              className="cursor-pointer rounded-lg border border-line bg-bg px-3 py-2 text-sm text-fg focus:border-accent focus:outline-none"
            >
              <option value="wise">Wise</option>
              <option value="razorpayx">RazorpayX</option>
              <option value="mor">Merchant of record</option>
              <option value="manual">Manual / bank transfer</option>
            </select>
          </div>
          <Field
            label="Account reference"
            mono
            required
            placeholder="account / IBAN / UPI"
            className="min-w-64 flex-1"
            value={details}
            onChange={(e) => setDetails(e.target.value)}
          />
          <Button type="submit" variant="primary" loading={busy}>Save</Button>
        </form>
      </CardBody>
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
  if (!host) return <Spinner label="loading host…" className="py-20" />;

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
          <span className="flex items-center gap-3">
            {host.name}
            <StatePill state={host.status} />
            {(host.status === "ONLINE" || host.status === "DRAINING") && !host.host_reachable && (
              <StatePill state="UNREACHABLE" tone="danger" />
            )}
          </span>
        }
        subtitle={`enrolled ${ageStr(host.created_at)} ago · agent ${host.agent_version ?? "not yet registered"}`}
        actions={
          host.status !== "RETIRED" && (
            <Button variant="danger" onClick={() => setRetireOpen(true)}>
              <Trash2 className="size-4" /> Retire host
            </Button>
          )
        }
      />
      {actionErr && <Banner tone="danger" className="mb-4">{actionErr}</Banner>}

      <Reveal className="mb-6 grid gap-4 sm:grid-cols-3">
        <Stat
          icon={<Server />}
          tone={host.active_instances > 0 ? "accent" : "default"}
          label="Active instances"
          value={host.active_instances}
        />
        <Stat
          icon={<Activity />}
          tone={host.host_reachable ? "ok" : "danger"}
          label="Last heartbeat"
          value={host.last_heartbeat_at ? ageStr(host.last_heartbeat_at) : "never"}
          sub={host.host_reachable ? "reachable" : "not reachable"}
        />
        <Stat
          icon={<Coins />}
          tone="ok"
          label="Lifetime earnings"
          value={earnings ? <AnimatedNumber value={earnings.total_share_usd} format={usd} /> : "…"}
          sub={earnings ? `${Math.round(earnings.host_share_pct * 100)}% of billed revenue` : undefined}
          chart={
            earnTrend.length >= 2 ? (
              <Sparkline data={earnTrend} tone="ok" width={220} height={40} ariaLabel="Weekly host earnings over time" />
            ) : undefined
          }
        />
      </Reveal>

      <Card>
        <CardHeader title="Weekly earnings" subtitle="GPU-hours actually billed on this machine. Offline or idle hours bill nothing — so they pay nothing." />
        <CardBody className="p-0">
          {!earnings || earnings.weeks.length === 0 ? (
            <p className="px-5 py-8 text-center text-sm text-muted">No billed hours yet.</p>
          ) : (
            <Table className="border-0">
              <thead>
                <tr>
                  <Th>Week</Th>
                  <Th>Billed GPU time</Th>
                  <Th>Gross</Th>
                  <Th>Your share</Th>
                </tr>
              </thead>
              <tbody>
                {earnings.weeks.map((wk) => (
                  <Tr key={wk.period_start}>
                    <Td className="text-[13px] text-muted">{dateRange(wk.period_start, wk.period_end)}</Td>
                    <Td className="font-mono text-[13px]">{duration(wk.gpu_seconds)}</Td>
                    <Td className="font-mono text-[13px] text-muted">{usd(wk.gross_usd)}</Td>
                    <Td className="font-mono text-[13px] font-semibold text-ok">{usd(wk.host_share_usd)}</Td>
                  </Tr>
                ))}
              </tbody>
            </Table>
          )}
        </CardBody>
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
        ← all hosts
      </button>
    </>
  );
}

const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];

interface Window {
  dow: number;
  start: string;
  end: string;
}

function AvailabilityCard({ hostID, onSaved }: { hostID: string; onSaved: () => void }) {
  const [windows, setWindows] = useState<Window[]>([]);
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
      <CardHeader
        title="Availability"
        subtitle="When this machine serves instances. Always-on earns the most; windows let you keep evenings for yourself."
      />
      <CardBody>
        {error && <Banner tone="danger" className="mb-3">{error}</Banner>}
        {saved && <Banner tone="ok" className="mb-3">Availability updated.</Banner>}
        <form onSubmit={save} className="space-y-4">
          <label className="flex cursor-pointer items-center gap-2.5 text-sm">
            <input
              type="checkbox"
              checked={always}
              onChange={(e) => setAlways(e.target.checked)}
              className="size-4 cursor-pointer accent-[#ffd75e]"
            />
            Always available (24/7)
          </label>
          {!always && (
            <div className="space-y-2">
              {windows.map((w, i) => (
                <div key={i} className="flex flex-wrap items-center gap-2">
                  <select
                    aria-label="Day of week"
                    value={w.dow}
                    onChange={(e) => setWindows(windows.map((x, j) => (j === i ? { ...x, dow: Number(e.target.value) } : x)))}
                    className="cursor-pointer rounded-lg border border-line bg-bg px-2 py-1.5 text-sm"
                  >
                    {DAYS.map((d, di) => (
                      <option key={d} value={di}>{d}</option>
                    ))}
                  </select>
                  <input
                    type="time"
                    aria-label="Start time"
                    value={w.start}
                    onChange={(e) => setWindows(windows.map((x, j) => (j === i ? { ...x, start: e.target.value } : x)))}
                    className="rounded-lg border border-line bg-bg px-2 py-1.5 font-mono text-sm"
                  />
                  <span className="text-muted">→</span>
                  <input
                    type="time"
                    aria-label="End time"
                    value={w.end}
                    onChange={(e) => setWindows(windows.map((x, j) => (j === i ? { ...x, end: e.target.value } : x)))}
                    className="rounded-lg border border-line bg-bg px-2 py-1.5 font-mono text-sm"
                  />
                  <Button variant="ghost" size="sm" aria-label="Remove window" onClick={() => setWindows(windows.filter((_, j) => j !== i))}>
                    <Trash2 className="size-4" />
                  </Button>
                </div>
              ))}
              <Button
                type="button"
                size="sm"
                onClick={() => setWindows([...windows, { dow: 1, start: "09:00", end: "18:00" }])}
              >
                <Plus className="size-4" /> Add window
              </Button>
            </div>
          )}
          <Button type="submit" variant="primary" loading={busy}>Save availability</Button>
        </form>
      </CardBody>
    </Card>
  );
}
