import { type FormEvent, useState } from "react";
import { Play, Plus } from "lucide-react";
import {
  AnimatedNumber,
  Banner,
  Button,
  Card,
  CodeBlock,
  Field,
  Gauge,
  Input,
  Modal,
  Select,
  Stat,
  StatusTag,
  Table,
  TBody,
  TD,
  TH,
  THead,
  TR,
} from "@nodehive/ui";
import {
  api,
  ApiError,
  type AdminBilling,
  type AdminGateway,
  type AdminHost,
  type AdminPayouts,
  type AdminRole,
} from "../lib/api";
import { ageStr, duration, usd } from "../lib/format";
import { usePoll } from "../lib/usePoll";
import { PageHeader } from "../components/PageHeader";
import { StatePill } from "../components/StatePill";
import { SkeletonTable } from "../components/Loaders";

// Designed loading placeholder for the admin data surfaces (label kept for the
// call sites; the shimmer table itself carries the "still loading" signal).
function Loading({ label }: { label: string }) {
  return (
    <div aria-label={label} aria-busy="true">
      <SkeletonTable rows={5} cols={5} />
    </div>
  );
}

export function AdminHostsPage() {
  const { data, error, reload } = usePoll<AdminHost[]>(() => api.get<AdminHost[]>("/v1/admin/hosts"), 15000);
  const [actionErr, setActionErr] = useState("");
  const [createOpen, setCreateOpen] = useState(false);

  const online = data?.filter((h) => h.status === "ONLINE").length ?? 0;
  const activeVms = data?.reduce((a, h) => a + h.active_instances, 0) ?? 0;
  const flagged =
    data?.filter((h) => h.quarantined_at || h.payout_hold || h.preflight_errors?.length > 0 || h.drift?.length > 0)
      .length ?? 0;

  async function setStatus(id: string, status: string) {
    setActionErr("");
    try {
      await api.patch(`/v1/admin/hosts/${id}`, { status });
      await reload();
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : "update failed");
    }
  }

  return (
    <>
      <PageHeader
        eyebrow="Operations"
        title="Fleet"
        subtitle="Every host, curated and self-serve. ONLINE takes placements; DRAINING serves out; RETIRED is gone."
        actions={
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setCreateOpen(true)}>
            Add curated host
          </Button>
        }
      />
      {error && <Banner tone="danger" className="mb-4">{error.message}</Banner>}
      {actionErr && <Banner tone="danger" className="mb-4">{actionErr}</Banner>}
      {data && data.length > 0 && (
        <div className="nh-stagger mb-5 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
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
            <Stat label="Active VMs" value={<AnimatedNumber value={activeVms} />} />
          </Card>
          <Card>
            <Stat
              label="Needs attention"
              value={<AnimatedNumber value={flagged} />}
              delta={flagged > 0 ? "quarantine / hold / drift" : "all clear"}
              deltaTone={flagged > 0 ? "danger" : "muted"}
            />
          </Card>
        </div>
      )}
      {data === null ? (
        <Loading label="Loading fleet" />
      ) : (
        <div className="space-y-4">
          {data.map((h) => {
            const diskUsed =
              h.disk_total_gb != null && h.disk_free_gb != null ? h.disk_total_gb - h.disk_free_gb : null;
            const diskPct = diskUsed != null && h.disk_total_gb ? diskUsed / h.disk_total_gb : 0;
            return (
              <Card key={h.id} className="space-y-4">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-3">
                      <span className="text-h3 font-medium text-ink">{h.name}</span>
                      <StatePill state={h.status} />
                      {!h.host_reachable && (h.status === "ONLINE" || h.status === "DRAINING") && (
                        <StatePill state="UNREACHABLE" />
                      )}
                      {h.quarantined_at && <StatePill state="QUARANTINED" />}
                    </div>
                    <p className="mt-1 text-small text-muted">
                      {h.instance_type} · ports {h.port_block_start}+ · agent {h.agent_version ?? "-"}
                      {h.owner_email ? <> · owner {h.owner_email}</> : " · curated"}
                    </p>
                  </div>
                  <div className="flex shrink-0 gap-2">
                    {h.status !== "ONLINE" && h.status !== "RETIRED" && (
                      <Button variant="ghost" size="sm" onClick={() => void setStatus(h.id, "ONLINE")}>
                        Set ONLINE
                      </Button>
                    )}
                    {h.status === "ONLINE" && (
                      <Button variant="ghost" size="sm" onClick={() => void setStatus(h.id, "DRAINING")}>
                        Drain
                      </Button>
                    )}
                  </div>
                </div>

                <div className="flex flex-wrap gap-2">
                  {h.attested_ok === true && <StatusTag state="ok">attested</StatusTag>}
                  {h.attested_ok === false && <StatusTag state="danger">attestation FAIL</StatusTag>}
                  {h.attested_ok == null && <StatusTag state="idle">attestation pending</StatusTag>}
                  {h.host_reachable ? (
                    <StatusTag state="ok">reachable</StatusTag>
                  ) : (
                    <StatusTag state="danger">unreachable</StatusTag>
                  )}
                  {h.payout_hold && <StatusTag state="warn">payout hold</StatusTag>}
                  {h.reputation != null && <StatusTag state="idle">reputation {h.reputation}</StatusTag>}
                </div>

                <div className="grid gap-x-8 gap-y-2 text-small sm:grid-cols-2 lg:grid-cols-4">
                  <div>
                    <span className="text-muted">Heartbeat:</span>{" "}
                    {h.last_heartbeat_at ? ageStr(h.last_heartbeat_at) + " ago" : "never"}
                  </div>
                  <div>
                    <span className="text-muted">WG handshake:</span>{" "}
                    {h.wg_handshake_age_s !== null ? `${h.wg_handshake_age_s}s` : "-"}
                  </div>
                  <div>
                    <span className="text-muted">Active VMs:</span> {h.active_instances}
                  </div>
                  <div>
                    <span className="text-muted">Disk budget:</span> {h.disk_budget_gb} GB
                  </div>
                </div>

                {diskUsed != null && (
                  <div className="flex items-center gap-5">
                    <Gauge value={diskPct} label={`${Math.round(diskPct * 100)}%`} size={96} />
                    <div className="text-small text-muted">
                      <div className="font-mono text-ink">
                        {h.disk_free_gb} GB free of {h.disk_total_gb} GB
                      </div>
                      <div className="mt-1">Disk used on host.</div>
                    </div>
                  </div>
                )}
                {h.gpus?.length > 0 && (
                  <div className="text-small">
                    <span className="text-muted">GPUs:</span>{" "}
                    <span className="font-mono text-[12px]">
                      {h.gpus.map((g) => `${g.pci_address} ${g.model} (${g.status})`).join(" · ")}
                    </span>
                  </div>
                )}
                {h.preflight_errors?.length > 0 && (
                  <Banner tone="danger">preflight: {h.preflight_errors.join("; ")}</Banner>
                )}
                {h.drift?.length > 0 && (
                  <Banner tone="warn">
                    drift:{" "}
                    {h.drift
                      .map((d) => d.kind + (d.instance_id ? ` (${d.instance_id.slice(0, 8)})` : ""))
                      .join("; ")}
                  </Banner>
                )}
              </Card>
            );
          })}
        </div>
      )}
      <AdminCreateHostModal open={createOpen} onClose={() => setCreateOpen(false)} onCreated={() => void reload()} />
    </>
  );
}

function AdminCreateHostModal({
  open,
  onClose,
  onCreated,
}: {
  open: boolean;
  onClose: () => void;
  onCreated: () => void;
}) {
  const [name, setName] = useState("");
  const [minted, setMinted] = useState<{ host_id: string; enrollment_token: string } | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      setMinted(await api.post<{ host_id: string; enrollment_token: string }>("/v1/admin/hosts", { name }));
      setName("");
      onCreated();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "create failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal
      open={open}
      onClose={() => {
        setMinted(null);
        onClose();
      }}
      title="Add curated host"
    >
      {minted ? (
        <div className="space-y-3">
          <Banner tone="ok">Enrollment token (72h TTL, shown once):</Banner>
          <CodeBlock code={minted.enrollment_token} label="enrollment token" />
          <div className="flex justify-end">
            <Button
              variant="primary"
              onClick={() => {
                setMinted(null);
                onClose();
              }}
            >
              Done
            </Button>
          </div>
        </div>
      ) : (
        <form onSubmit={submit} className="space-y-4">
          {error && <Banner tone="danger">{error}</Banner>}
          <Field label="Host name" htmlFor="curated-name">
            <Input
              id="curated-name"
              required
              pattern="[a-z0-9-]{1,63}"
              className="font-mono"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </Field>
          <p className="text-[12px] leading-relaxed text-faint">
            Onboard a host you've qualified on the call: whole RTX GPU with nothing plugged in, 50 Mbps+
            up and down, fresh Ubuntu 24.04 Server. The enrollment token is valid 72 h and shown once.
          </p>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="ghost" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" variant="primary" loading={busy}>
              Create + get token
            </Button>
          </div>
        </form>
      )}
    </Modal>
  );
}

export function AdminBillingPage() {
  const { data, error, reload } = usePoll<AdminBilling>(() => api.get<AdminBilling>("/v1/admin/billing"), 0);
  const [busy, setBusy] = useState(false);

  async function run() {
    setBusy(true);
    try {
      await api.post("/v1/admin/billing/run");
      await reload();
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader
        eyebrow="Operations"
        title="Billing runs"
        subtitle="Shadow billing: computed metering vs the manual weekly statements. Nothing charges off this."
        actions={
          <Button variant="primary" loading={busy} icon={<Play className="size-4" />} onClick={() => void run()}>
            Recompute week
          </Button>
        }
      />
      {error && <Banner tone="danger" className="mb-4">{error.message}</Banner>}
      {data === null ? (
        <Loading label="Loading" />
      ) : (
        <Card className="p-0">
          <div className="p-6 pb-4">
            <h2 className="text-h3 font-medium text-ink">
              Week of {new Date(data.period_start).toLocaleDateString()}
            </h2>
            <p className="mt-1 text-small text-muted">total {usd(data.total_usd)}</p>
          </div>
          {data.lines.length === 0 ? (
            <p className="px-6 py-8 text-center text-small text-muted">No usage lines for this period.</p>
          ) : (
            <Table>
              <THead>
                <TR className="hover:bg-transparent">
                  <TH className="pl-6">Account</TH>
                  <TH>Instance</TH>
                  <TH>Billable</TH>
                  <TH>Credited</TH>
                  <TH className="pr-6">Amount</TH>
                </TR>
              </THead>
              <TBody>
                {data.lines.map((l, i) => (
                  <TR key={i}>
                    <TD className="pl-6 text-[13px]">{l.email}</TD>
                    <TD className="font-mono text-[12px] text-muted">{l.instance_id.slice(0, 8)}</TD>
                    <TD className="font-mono text-[13px]">{duration(l.billable_seconds)}</TD>
                    <TD className="font-mono text-[13px] text-ok">
                      {l.credited_seconds > 0 ? duration(l.credited_seconds) : "-"}
                    </TD>
                    <TD className="pr-6 font-mono text-[13px] font-medium">{usd(l.amount_usd)}</TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          )}
        </Card>
      )}
    </>
  );
}

export function AdminPayoutsPage() {
  const { data, error, reload } = usePoll<AdminPayouts>(() => api.get<AdminPayouts>("/v1/admin/payouts"), 0);
  const [actionErr, setActionErr] = useState("");

  async function markPaid(accountID: string) {
    setActionErr("");
    try {
      await api.post(`/v1/admin/payouts/${accountID}/mark-paid`);
      await reload();
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : "mark-paid failed");
    }
  }

  return (
    <>
      <PageHeader
        eyebrow="Operations"
        title="Payouts"
        subtitle="Host earnings for the current week; disbursed out of band, marked paid here."
      />
      {error && <Banner tone="danger" className="mb-4">{error.message}</Banner>}
      {actionErr && <Banner tone="danger" className="mb-4">{actionErr}</Banner>}
      {data === null ? (
        <Loading label="Loading" />
      ) : data.payouts.length === 0 ? (
        <p className="text-small text-muted">No payouts for this period.</p>
      ) : (
        <Card className="p-0">
          <Table>
            <THead>
              <TR className="hover:bg-transparent">
                <TH className="pl-6">Host owner</TH>
                <TH>Amount</TH>
                <TH>Method</TH>
                <TH>Status</TH>
                <TH className="w-28 pr-6" aria-label="actions" />
              </TR>
            </THead>
            <TBody>
              {data.payouts.map((p) => (
                <TR key={p.account_id}>
                  <TD className="pl-6 text-[13px]">{p.email}</TD>
                  <TD className="font-mono text-[13px] font-medium">{usd(p.amount_usd)}</TD>
                  <TD className="font-mono text-[13px] text-muted">{p.payout_method ?? "-"}</TD>
                  <TD>
                    <div className="flex items-center gap-2">
                      <StatePill state={p.status} />
                      {p.hold_reason && <span className="text-[12px] text-danger">{p.hold_reason}</span>}
                    </div>
                  </TD>
                  <TD className="pr-6">
                    {p.status !== "PAID" && (
                      <Button variant="ghost" size="sm" onClick={() => void markPaid(p.account_id)}>
                        Mark paid
                      </Button>
                    )}
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </Card>
      )}
    </>
  );
}

export function AdminRolesPage() {
  const { data, error, reload } = usePoll<AdminRole[]>(() => api.get<AdminRole[]>("/v1/admin/roles"), 0);
  const [email, setEmail] = useState("");
  const [role, setRole] = useState("support");
  const [actionErr, setActionErr] = useState("");
  const [busy, setBusy] = useState(false);

  async function grant(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setActionErr("");
    try {
      await api.put("/v1/admin/roles", { email, role });
      setEmail("");
      await reload();
    } catch (err) {
      setActionErr(err instanceof ApiError ? err.message : "update failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader
        eyebrow="Operations"
        title="Roles"
        subtitle="user = customer · support = read-only admin views · admin = everything"
      />
      {error && <Banner tone="danger" className="mb-4">{error.message}</Banner>}
      {actionErr && <Banner tone="danger" className="mb-4">{actionErr}</Banner>}

      <form onSubmit={grant} className="mb-6 flex flex-wrap items-end gap-3">
        <Field label="Email" htmlFor="role-email" className="min-w-64">
          <Input
            id="role-email"
            type="email"
            required
            value={email}
            onChange={(e) => setEmail(e.target.value)}
          />
        </Field>
        <Field label="Role" htmlFor="role" className="w-44">
          <Select id="role" value={role} onChange={(e) => setRole(e.target.value)}>
            <option value="user">user</option>
            <option value="support">support</option>
            <option value="admin">admin</option>
          </Select>
        </Field>
        <Button type="submit" variant="primary" loading={busy}>
          Set role
        </Button>
      </form>

      {data === null ? (
        <Loading label="Loading" />
      ) : (
        <Card className="p-0">
          <Table>
            <THead>
              <TR className="hover:bg-transparent">
                <TH className="pl-6">Email</TH>
                <TH className="pr-6">Role</TH>
              </TR>
            </THead>
            <TBody>
              {data.map((r) => (
                <TR key={r.account_id}>
                  <TD className="pl-6 text-[13px]">{r.email}</TD>
                  <TD className="pr-6">
                    <StatePill state={r.role.toUpperCase()} tone={r.role === "admin" ? "live" : "idle"} />
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </Card>
      )}
    </>
  );
}

export function AdminGatewaysPage() {
  const { data, error } = usePoll<AdminGateway[]>(() => api.get<AdminGateway[]>("/v1/admin/gateways"), 30000);

  return (
    <>
      <PageHeader
        eyebrow="Operations"
        title="Gateways"
        subtitle="WireGuard edges customers SSH through. Provisioned via the ops runbook."
      />
      {error && <Banner tone="danger" className="mb-4">{error.message}</Banner>}
      {data === null ? (
        <Loading label="Loading" />
      ) : data.length === 0 ? (
        <p className="text-small text-muted">No gateways registered.</p>
      ) : (
        <Card className="p-0">
          <Table>
            <THead>
              <TR className="hover:bg-transparent">
                <TH className="pl-6">Name</TH>
                <TH>Public host</TH>
                <TH>Region</TH>
                <TH>Hosts</TH>
                <TH>Active conns</TH>
                <TH className="pr-6">Last seen</TH>
              </TR>
            </THead>
            <TBody>
              {data.map((g) => (
                <TR key={g.id}>
                  <TD className="pl-6 font-mono text-[13px]">{g.name}</TD>
                  <TD className="font-mono text-[13px] text-muted">{g.public_host}</TD>
                  <TD className="text-[13px] text-muted">{g.region ?? "-"}</TD>
                  <TD className="font-mono text-[13px]">{g.hosts}</TD>
                  <TD className="font-mono text-[13px]">{g.active_connections}</TD>
                  <TD className="pr-6 text-[13px] text-muted">
                    {g.last_seen_at ? ageStr(g.last_seen_at) + " ago" : "never"}
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </Card>
      )}
    </>
  );
}
