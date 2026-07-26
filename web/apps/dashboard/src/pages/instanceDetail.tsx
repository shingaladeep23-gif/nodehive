import { useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { Activity, ArrowDownUp, Clock, RotateCcw, Trash2 } from "lucide-react";
import {
  AnimatedNumber,
  Banner,
  Button,
  Card,
  CardBody,
  CardHeader,
  CodeBlock,
  Sparkline,
  Spinner,
  Stat,
  StatePill,
  Stepper,
  Table,
  Td,
  Th,
  Tr,
  TypedConfirmModal,
} from "@nodehive/ui";
import { api, ApiError, type InstanceDetail, type SessionsResponse } from "../lib/api";
import { ageStr, bytes, duration, shortID } from "../lib/format";
import { usePoll } from "../lib/usePoll";
import { PageHeader } from "../components/PageHeader";
import { pollFor } from "./instances";

const STEPS = ["Requested", "Scheduled", "Provisioning", "Running"];
const STEP_INDEX: Record<string, number> = { REQUESTED: 0, SCHEDULED: 1, PROVISIONING: 2, RUNNING: 3 };

export function InstanceDetailPage() {
  const { id = "" } = useParams();
  const nav = useNavigate();
  const [interval, setPollInterval] = useState(5000);
  const [flash, setFlash] = useState("");
  const [actionErr, setActionErr] = useState("");
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [busy, setBusy] = useState(false);

  const { data: inst, error, reload } = usePoll<InstanceDetail>(async () => {
    const d = await api.get<InstanceDetail>(`/v1/instances/${id}`);
    setPollInterval(pollFor([d.state]));
    return d;
  }, interval, [id]);

  const { data: sessions } = usePoll<SessionsResponse>(
    () => api.get<SessionsResponse>(`/v1/instances/${id}/sessions`),
    60000,
    [id],
  );

  if (error) return <Banner tone="danger">{error.message}</Banner>;
  if (!inst) return <Spinner label="loading instance…" className="py-20" />;

  const displayName = inst.name || shortID(inst.id);
  const transitional = inst.state in STEP_INDEX && inst.state !== "RUNNING";

  // Real connection telemetry, all metadata-only (never session contents).
  const sess = sessions?.sessions ?? [];
  const totalIn = sess.reduce((a, s) => a + s.bytes_in, 0);
  const totalOut = sess.reduce((a, s) => a + s.bytes_out, 0);
  const activeSessions = sess.filter((s) => s.active).length;
  const durationTrend = [...sess]
    .sort((a, b) => a.started_at.localeCompare(b.started_at))
    .map((s) => s.duration_seconds);

  async function reboot() {
    setActionErr("");
    try {
      await api.post(`/v1/instances/${id}/reboot`);
      setFlash("Reboot requested. The VM will be back shortly — SSH is usually available again well under 4 minutes.");
      await reload();
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : "reboot failed");
    }
  }

  async function destroy() {
    setBusy(true);
    setActionErr("");
    try {
      await api.del(`/v1/instances/${id}`);
      setConfirmOpen(false);
      setFlash("Instance deletion is underway.");
      await reload();
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : "delete failed");
      setConfirmOpen(false);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader
        eyebrow="Compute"
        title={
          <span className="flex items-center gap-3">
            {displayName}
            <StatePill state={inst.state} pulse={transitional} />
            {inst.state === "RUNNING" && !inst.host_reachable && <StatePill state="UNREACHABLE" tone="danger" />}
          </span>
        }
        subtitle={`${inst.instance_type} · created ${ageStr(inst.created_at)} ago`}
        actions={
          <>
            {inst.state === "RUNNING" && (
              <Button onClick={() => void reboot()}>
                <RotateCcw className="size-4" /> Force reboot
              </Button>
            )}
            {inst.state !== "DESTROYED" && (
              <Button variant="danger" onClick={() => setConfirmOpen(true)}>
                <Trash2 className="size-4" /> Delete
              </Button>
            )}
          </>
        }
      />

      {flash && <Banner tone="ok" className="mb-4">{flash}</Banner>}
      {actionErr && <Banner tone="danger" className="mb-4">{actionErr}</Banner>}
      {inst.state === "RUNNING" && !inst.host_reachable && (
        <Banner tone="danger" className="mb-4">
          The host machine is currently unreachable. Unreachable hours are credited on your weekly
          statement. This page refreshes on its own.
        </Banner>
      )}
      {inst.state === "FAILED" && inst.error_message && (
        <Banner tone="danger" className="mb-4">{inst.error_message}</Banner>
      )}

      <div className="space-y-5">
        {transitional && (
          <Card>
            <CardBody>
              <Stepper steps={STEPS} current={STEP_INDEX[inst.state] ?? 0} />
              <p className="mt-3 text-[13px] text-muted">
                Usually under 5 minutes. This page refreshes on its own.
              </p>
            </CardBody>
          </Card>
        )}

        {inst.ssh_command && (
          <Card>
            <CardHeader title="Connect" subtitle="Verify the host-key fingerprint below on first connect — that's your protection against interception." />
            <CardBody className="space-y-4">
              <CodeBlock code={inst.ssh_command} label="ssh" />
              <p className="text-[13px] text-muted">
                Long session tip: add <span className="font-mono text-fg">-o ServerAliveInterval=60</span>{" "}
                to keep idle connections open. Inside the VM, <span className="font-mono text-fg">sudo reboot</span>{" "}
                works; the Force-reboot button above is the hard reset for a hung VM.
              </p>
              {inst.host_key_fingerprints && inst.host_key_fingerprints.length > 0 && (
                <div>
                  <div className="mb-1.5 font-mono text-[11px] font-medium uppercase tracking-wider text-muted">
                    Host-key fingerprints
                  </div>
                  <ul className="space-y-1">
                    {inst.host_key_fingerprints.map((fp) => (
                      <li key={fp} className="break-all font-mono text-[12px] text-fg">{fp}</li>
                    ))}
                  </ul>
                </div>
              )}
            </CardBody>
          </Card>
        )}

        <Card>
          <CardHeader title="Details" />
          <CardBody>
            <dl className="grid gap-x-8 gap-y-3 text-sm sm:grid-cols-2">
              <div>
                <dt className="font-mono text-[11px] uppercase tracking-wider text-muted">ID</dt>
                <dd className="mt-0.5 break-all font-mono text-[13px]">{inst.id}</dd>
              </div>
              <div>
                <dt className="font-mono text-[11px] uppercase tracking-wider text-muted">SSH port</dt>
                <dd className="mt-0.5 font-mono text-[13px]">{inst.ssh_port ?? "—"}</dd>
              </div>
              <div>
                <dt className="font-mono text-[11px] uppercase tracking-wider text-muted">Image</dt>
                <dd className="mt-0.5 font-mono text-[13px]">{inst.image_version ?? "—"}</dd>
              </div>
              {inst.data_disk_gb ? (
                <div>
                  <dt className="font-mono text-[11px] uppercase tracking-wider text-muted">Data disk</dt>
                  <dd className="mt-0.5 font-mono text-[13px]">
                    {inst.data_disk_gb} GB at <span className="text-muted">/data</span>
                  </dd>
                </div>
              ) : null}
            </dl>
          </CardBody>
        </Card>

        {sessions && sessions.sessions.length > 0 && (
          <div className="grid gap-3 sm:grid-cols-3">
            <Stat
              icon={<Clock />}
              tone="accent"
              label="Total connected"
              value={duration(sessions.total_connected_seconds)}
              sub={`${sess.length} session${sess.length === 1 ? "" : "s"} on record`}
            />
            <Stat
              icon={<ArrowDownUp />}
              label="Data in / out"
              value={
                <span>
                  {bytes(totalIn)} <span className="text-faint">/</span> {bytes(totalOut)}
                </span>
              }
              sub="metadata only, never contents"
            />
            <Stat
              icon={<Activity />}
              tone={activeSessions > 0 ? "ok" : "default"}
              label="Active now"
              value={<AnimatedNumber value={activeSessions} />}
              sub={activeSessions > 0 ? "live connection" : "no live connection"}
            />
          </div>
        )}

        {sessions && sessions.sessions.length > 0 && (
          <Card>
            <CardHeader
              title="Connection sessions"
              subtitle="Metadata only — session contents are never visible to us."
              actions={
                durationTrend.length >= 2 && (
                  <div className="flex items-center gap-2">
                    <span className="font-mono text-[11px] text-faint">session length</span>
                    <Sparkline data={durationTrend} tone="accent" ariaLabel="Length of each connection session over time" />
                  </div>
                )
              }
            />
            <CardBody className="p-0">
              <Table className="border-0">
                <thead>
                  <tr>
                    <Th>Started</Th>
                    <Th>Duration</Th>
                    <Th>In / Out</Th>
                    <Th>Source</Th>
                    <Th>Status</Th>
                  </tr>
                </thead>
                <tbody>
                  {sessions.sessions.slice(0, 20).map((s, i) => (
                    <Tr key={i}>
                      <Td className="text-[13px] text-muted">{new Date(s.started_at).toLocaleString()}</Td>
                      <Td className="font-mono text-[13px]">{duration(s.duration_seconds)}</Td>
                      <Td className="font-mono text-[13px] text-muted">
                        {bytes(s.bytes_in)} / {bytes(s.bytes_out)}
                      </Td>
                      <Td className="font-mono text-[13px] text-muted">{s.source}…</Td>
                      <Td>{s.active ? <StatePill state="ACTIVE" tone="ok" pulse /> : <span className="text-[13px] text-faint">ended</span>}</Td>
                    </Tr>
                  ))}
                </tbody>
              </Table>
            </CardBody>
          </Card>
        )}
      </div>

      <TypedConfirmModal
        open={confirmOpen}
        onClose={() => setConfirmOpen(false)}
        onConfirm={() => void destroy()}
        busy={busy}
        title="Delete instance"
        expected={displayName}
        description={
          <>
            Deleting destroys the disk <strong className="text-danger">immediately and permanently</strong>.
            There are no backups and no undo. Billing stops when deletion completes.
          </>
        }
      />

      <button
        type="button"
        onClick={() => nav("/instances")}
        className="mt-8 cursor-pointer font-mono text-[13px] text-faint transition-colors hover:text-muted"
      >
        ← all instances
      </button>
    </>
  );
}
