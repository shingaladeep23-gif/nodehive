import { type FormEvent, useState } from "react";
import { Activity, HardDrive, Play, Plus, Server, TriangleAlert } from "lucide-react";
import {
  AnimatedNumber,
  Banner,
  Button,
  Card,
  CardBody,
  CardHeader,
  CodeBlock,
  Field,
  Gauge,
  Modal,
  Spinner,
  Stat,
  StatePill,
  StatusTag,
  Table,
  Td,
  Th,
  Tr,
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
          <Button variant="primary" onClick={() => setCreateOpen(true)}>
            <Plus className="size-4" /> Add curated host
          </Button>
        }
      />
      {error && <Banner tone="danger" className="mb-4">{error.message}</Banner>}
      {actionErr && <Banner tone="danger" className="mb-4">{actionErr}</Banner>}
      {data && data.length > 0 && (
        <div className="mb-5 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Stat icon={<HardDrive />} label="Hosts" value={<AnimatedNumber value={data.length} />} />
          <Stat icon={<Activity />} tone={online > 0 ? "ok" : "default"} label="Online" value={<AnimatedNumber value={online} />} sub="taking placements" />
          <Stat icon={<Server />} tone={activeVms > 0 ? "accent" : "default"} label="Active VMs" value={<AnimatedNumber value={activeVms} />} />
          <Stat
            icon={<TriangleAlert />}
            tone={flagged > 0 ? "danger" : "default"}
            label="Needs attention"
            value={<AnimatedNumber value={flagged} />}
            sub={flagged > 0 ? "quarantine / hold / drift" : "all clear"}
          />
        </div>
      )}
      {data === null ? (
        <Spinner label="loading fleet…" className="py-20" />
      ) : (
        <div className="space-y-4">
          {data.map((h) => {
            const diskUsed =
              h.disk_total_gb != null && h.disk_free_gb != null ? h.disk_total_gb - h.disk_free_gb : null;
            const diskPct = diskUsed != null && h.disk_total_gb ? (diskUsed / h.disk_total_gb) * 100 : 0;
            const diskTone = diskPct >= 90 ? "danger" : diskPct >= 75 ? "warn" : "accent";
            return (
            <Card key={h.id}>
              <CardHeader
                title={
                  <span className="flex items-center gap-3">
                    {h.name}
                    <StatePill state={h.status} />
                    {!h.host_reachable && (h.status === "ONLINE" || h.status === "DRAINING") && (
                      <StatePill state="UNREACHABLE" tone="danger" />
                    )}
                    {h.quarantined_at && <StatePill state="QUARANTINED" tone="danger" />}
                  </span>
                }
                subtitle={
                  <>
                    {h.instance_type} · ports {h.port_block_start}+ · agent {h.agent_version ?? "—"}
                    {h.owner_email ? <> · owner {h.owner_email}</> : " · curated"}
                  </>
                }
                actions={
                  <>
                    {h.status !== "ONLINE" && h.status !== "RETIRED" && (
                      <Button size="sm" onClick={() => void setStatus(h.id, "ONLINE")}>Set ONLINE</Button>
                    )}
                    {h.status === "ONLINE" && (
                      <Button size="sm" onClick={() => void setStatus(h.id, "DRAINING")}>Drain</Button>
                    )}
                  </>
                }
              />
              <CardBody className="space-y-4 text-[13px]">
                <div className="flex flex-wrap gap-2">
                  {h.attested_ok === true && <StatusTag label="attested" tone="ok" />}
                  {h.attested_ok === false && <StatusTag label="attestation FAIL" tone="danger" pulse />}
                  {h.attested_ok == null && <StatusTag label="attestation pending" tone="neutral" />}
                  {h.host_reachable ? (
                    <StatusTag label="reachable" tone="ok" />
                  ) : (
                    <StatusTag label="unreachable" tone="danger" pulse />
                  )}
                  {h.payout_hold && <StatusTag label="payout hold" tone="warn" />}
                  {h.reputation != null && <StatusTag label={`reputation ${h.reputation}`} tone="neutral" />}
                </div>
                <div className="grid gap-x-8 gap-y-2 sm:grid-cols-2 lg:grid-cols-4">
                  <div>
                    <span className="text-muted">Heartbeat:</span>{" "}
                    {h.last_heartbeat_at ? ageStr(h.last_heartbeat_at) + " ago" : "never"}
                  </div>
                  <div>
                    <span className="text-muted">WG handshake:</span>{" "}
                    {h.wg_handshake_age_s !== null ? `${h.wg_handshake_age_s}s` : "—"}
                  </div>
                  <div>
                    <span className="text-muted">Active VMs:</span> {h.active_instances}
                  </div>
                  <div>
                    <span className="text-muted">Disk budget:</span> {h.disk_budget_gb} GB
                  </div>
                </div>
                {diskUsed != null && (
                  <Gauge
                    value={diskUsed}
                    max={h.disk_total_gb!}
                    tone={diskTone}
                    label="Disk used on host"
                    caption={`${h.disk_free_gb} GB free of ${h.disk_total_gb} GB`}
                  />
                )}
                {h.gpus?.length > 0 && (
                  <div>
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
                    drift: {h.drift.map((d) => d.kind + (d.instance_id ? ` (${d.instance_id.slice(0, 8)})` : "")).join("; ")}
                  </Banner>
                )}
              </CardBody>
            </Card>
            );
          })}
        </div>
      )}
      <AdminCreateHostModal open={createOpen} onClose={() => setCreateOpen(false)} onCreated={() => void reload()} />
    </>
  );
}

function AdminCreateHostModal({ open, onClose, onCreated }: { open: boolean; onClose: () => void; onCreated: () => void }) {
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
    <Modal open={open} onClose={() => { setMinted(null); onClose(); }} title="Add curated host">
      {minted ? (
        <div className="space-y-3">
          <Banner tone="ok">Enrollment token (72h TTL, shown once):</Banner>
          <CodeBlock code={minted.enrollment_token} prompt="" label="enrollment token" />
          <div className="flex justify-end">
            <Button variant="primary" onClick={() => { setMinted(null); onClose(); }}>Done</Button>
          </div>
        </div>
      ) : (
        <form onSubmit={submit} className="space-y-4">
          {error && <Banner tone="danger">{error}</Banner>}
          <Field label="Host name" mono required pattern="[a-z0-9-]{1,63}" value={name} onChange={(e) => setName(e.target.value)} />
          <p className="text-[12px] leading-relaxed text-faint">
            Onboard a host you've qualified on the call: whole RTX GPU with nothing plugged in,
            50 Mbps+ up and down, fresh Ubuntu 24.04 Server. The enrollment token is valid 72 h and
            shown once.
          </p>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
            <Button type="submit" variant="primary" loading={busy}>Create + get token</Button>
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
          <Button variant="primary" loading={busy} onClick={() => void run()}>
            <Play className="size-4" /> Recompute week
          </Button>
        }
      />
      {error && <Banner tone="danger" className="mb-4">{error.message}</Banner>}
      {data === null ? (
        <Spinner label="loading…" className="py-20" />
      ) : (
        <Card>
          <CardHeader
            title={`Week of ${new Date(data.period_start).toLocaleDateString()}`}
            subtitle={`total ${usd(data.total_usd)}`}
          />
          <CardBody className="p-0">
            {data.lines.length === 0 ? (
              <p className="px-5 py-8 text-center text-sm text-muted">No usage lines for this period.</p>
            ) : (
              <Table className="border-0">
                <thead>
                  <tr>
                    <Th>Account</Th>
                    <Th>Instance</Th>
                    <Th>Billable</Th>
                    <Th>Credited</Th>
                    <Th>Amount</Th>
                  </tr>
                </thead>
                <tbody>
                  {data.lines.map((l, i) => (
                    <Tr key={i}>
                      <Td className="text-[13px]">{l.email}</Td>
                      <Td className="font-mono text-[12px] text-muted">{l.instance_id.slice(0, 8)}</Td>
                      <Td className="font-mono text-[13px]">{duration(l.billable_seconds)}</Td>
                      <Td className="font-mono text-[13px] text-ok">
                        {l.credited_seconds > 0 ? duration(l.credited_seconds) : "—"}
                      </Td>
                      <Td className="font-mono text-[13px] font-semibold">{usd(l.amount_usd)}</Td>
                    </Tr>
                  ))}
                </tbody>
              </Table>
            )}
          </CardBody>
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
      <PageHeader eyebrow="Operations" title="Payouts" subtitle="Host earnings for the current week; disbursed out of band, marked paid here." />
      {error && <Banner tone="danger" className="mb-4">{error.message}</Banner>}
      {actionErr && <Banner tone="danger" className="mb-4">{actionErr}</Banner>}
      {data === null ? (
        <Spinner label="loading…" className="py-20" />
      ) : data.payouts.length === 0 ? (
        <p className="text-sm text-muted">No payouts for this period.</p>
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>Host owner</Th>
              <Th>Amount</Th>
              <Th>Method</Th>
              <Th>Status</Th>
              <Th className="w-28" aria-label="actions" />
            </tr>
          </thead>
          <tbody>
            {data.payouts.map((p) => (
              <Tr key={p.account_id}>
                <Td className="text-[13px]">{p.email}</Td>
                <Td className="font-mono text-[13px] font-semibold">{usd(p.amount_usd)}</Td>
                <Td className="font-mono text-[13px] text-muted">{p.payout_method ?? "—"}</Td>
                <Td>
                  <div className="flex items-center gap-2">
                    <StatePill state={p.status} tone={p.status === "PAID" ? "ok" : p.status === "HELD" ? "danger" : "warn"} />
                    {p.hold_reason && <span className="text-[12px] text-danger">{p.hold_reason}</span>}
                  </div>
                </Td>
                <Td>
                  {p.status !== "PAID" && (
                    <Button size="sm" onClick={() => void markPaid(p.account_id)}>Mark paid</Button>
                  )}
                </Td>
              </Tr>
            ))}
          </tbody>
        </Table>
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
      <PageHeader eyebrow="Operations" title="Roles" subtitle="user = customer · support = read-only admin views · admin = everything" />
      {error && <Banner tone="danger" className="mb-4">{error.message}</Banner>}
      {actionErr && <Banner tone="danger" className="mb-4">{actionErr}</Banner>}

      <form onSubmit={grant} className="mb-6 flex flex-wrap items-end gap-3">
        <Field label="Email" type="email" required className="min-w-64" value={email} onChange={(e) => setEmail(e.target.value)} />
        <div>
          <label htmlFor="role" className="mb-1.5 block text-[13px] font-medium text-fg">Role</label>
          <select
            id="role"
            value={role}
            onChange={(e) => setRole(e.target.value)}
            className="cursor-pointer rounded-lg border border-line bg-bg px-3 py-2 text-sm text-fg focus:border-accent focus:outline-none"
          >
            <option value="user">user</option>
            <option value="support">support</option>
            <option value="admin">admin</option>
          </select>
        </div>
        <Button type="submit" variant="primary" loading={busy}>Set role</Button>
      </form>

      {data === null ? (
        <Spinner label="loading…" className="py-20" />
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>Email</Th>
              <Th>Role</Th>
            </tr>
          </thead>
          <tbody>
            {data.map((r) => (
              <Tr key={r.account_id}>
                <Td className="text-[13px]">{r.email}</Td>
                <Td>
                  <StatePill state={r.role.toUpperCase()} tone={r.role === "admin" ? "accent" : r.role === "support" ? "warn" : "neutral"} />
                </Td>
              </Tr>
            ))}
          </tbody>
        </Table>
      )}
    </>
  );
}

export function AdminGatewaysPage() {
  const { data, error } = usePoll<AdminGateway[]>(() => api.get<AdminGateway[]>("/v1/admin/gateways"), 30000);

  return (
    <>
      <PageHeader eyebrow="Operations" title="Gateways" subtitle="WireGuard edges customers SSH through. Provisioned via the ops runbook." />
      {error && <Banner tone="danger" className="mb-4">{error.message}</Banner>}
      {data === null ? (
        <Spinner label="loading…" className="py-20" />
      ) : data.length === 0 ? (
        <p className="text-sm text-muted">No gateways registered.</p>
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>Name</Th>
              <Th>Public host</Th>
              <Th>Region</Th>
              <Th>Hosts</Th>
              <Th>Active conns</Th>
              <Th>Last seen</Th>
            </tr>
          </thead>
          <tbody>
            {data.map((g) => (
              <Tr key={g.id}>
                <Td className="font-mono text-[13px]">{g.name}</Td>
                <Td className="font-mono text-[13px] text-muted">{g.public_host}</Td>
                <Td className="text-[13px] text-muted">{g.region ?? "—"}</Td>
                <Td className="font-mono text-[13px]">{g.hosts}</Td>
                <Td className="font-mono text-[13px]">{g.active_connections}</Td>
                <Td className="text-[13px] text-muted">{g.last_seen_at ? ageStr(g.last_seen_at) + " ago" : "never"}</Td>
              </Tr>
            ))}
          </tbody>
        </Table>
      )}
    </>
  );
}
