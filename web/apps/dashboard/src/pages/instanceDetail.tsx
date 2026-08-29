import { useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { RotateCcw, Trash2 } from "lucide-react";
import {
  AnimatedNumber,
  Banner,
  Button,
  Card,
  CodeBlock,
  Sparkline,
  Stat,
  StatusTag,
  Stepper,
  Table,
  TBody,
  TD,
  TH,
  THead,
  TR,
} from "@nodehive/ui";
import { api, ApiError, type InstanceDetail, type SessionsResponse } from "../lib/api";
import { ageStr, bytes, dateTimeStr, duration, shortID } from "../lib/format";
import { usePoll } from "../lib/usePoll";
import { PageHeader } from "../components/PageHeader";
import { StatePill } from "../components/StatePill";
import { TypedConfirmModal } from "../components/TypedConfirmModal";
import { SkeletonStats, SkeletonTable } from "../components/Loaders";
import { pollFor } from "./instances";

const STEPS = [
  { label: "Requested" },
  { label: "Scheduled" },
  { label: "Provisioning" },
  { label: "Running" },
];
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
  if (!inst) {
    return (
      <>
        <SkeletonStats count={3} />
        <SkeletonTable rows={4} cols={5} />
      </>
    );
  }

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
      setFlash("Reboot requested. The VM will be back shortly, usually well under 4 minutes.");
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
          <span className="flex flex-wrap items-center gap-3">
            {displayName}
            {/* One pill, not two — same reasoning as the instances list: a
                separate "unreachable" chip next to "running" makes the reader
                reconcile two labels for one answer. The banner below already
                carries the detail; the title only needs the unmistakable
                compound state. */}
            {inst.state === "RUNNING" && !inst.host_reachable ? (
              <StatusTag state="warn">running · unreachable</StatusTag>
            ) : (
              <StatePill state={inst.state} />
            )}
          </span>
        }
        subtitle={`${inst.instance_type} · created ${ageStr(inst.created_at)} ago`}
        actions={
          <>
            {inst.state === "RUNNING" && (
              <Button variant="ghost" icon={<RotateCcw className="size-4" />} onClick={() => void reboot()}>
                Force reboot
              </Button>
            )}
            {inst.state !== "DESTROYED" && (
              <Button
                variant="ghost"
                icon={<Trash2 className="size-4" />}
                className="text-danger hover:border-danger"
                onClick={() => setConfirmOpen(true)}
              >
                Delete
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
            <Stepper steps={STEPS} current={STEP_INDEX[inst.state] ?? 0} />
            <p className="mt-3 text-small text-muted">
              Usually under 5 minutes. This page refreshes on its own.
            </p>
          </Card>
        )}

        {inst.ssh_command && (
          <Card className="space-y-4">
            <div>
              <h2 className="text-h3 font-medium text-ink">Connect</h2>
              <p className="mt-1 text-small text-muted">
                Verify the host-key fingerprint below on first connect. That's your protection against
                interception.
              </p>
            </div>
            <CodeBlock code={inst.ssh_command} label="ssh" />
            <p className="text-small text-muted">
              Long session tip: add <span className="font-mono text-ink">-o ServerAliveInterval=60</span>{" "}
              to keep idle connections open. Inside the VM, <span className="font-mono text-ink">sudo reboot</span>{" "}
              works; the Force reboot button above is the hard reset for a hung VM.
            </p>
            {inst.host_key_fingerprints && inst.host_key_fingerprints.length > 0 && (
              <div>
                <div className="eyebrow mb-1.5">Host-key fingerprints</div>
                <ul className="space-y-1">
                  {inst.host_key_fingerprints.map((fp) => (
                    <li key={fp} className="break-all font-mono text-[12px] text-ink">{fp}</li>
                  ))}
                </ul>
              </div>
            )}
          </Card>
        )}

        <Card>
          <h2 className="mb-4 text-h3 font-medium text-ink">Details</h2>
          <dl className="grid gap-x-8 gap-y-3 text-small sm:grid-cols-2">
            <div>
              <dt className="eyebrow">ID</dt>
              <dd className="mt-0.5 break-all font-mono text-[13px] text-ink">{inst.id}</dd>
            </div>
            <div>
              <dt className="eyebrow">SSH port</dt>
              <dd className="mt-0.5 font-mono text-[13px] text-ink">{inst.ssh_port ?? "-"}</dd>
            </div>
            <div>
              <dt className="eyebrow">Image</dt>
              <dd className="mt-0.5 font-mono text-[13px] text-ink">{inst.image_version ?? "-"}</dd>
            </div>
            {inst.data_disk_gb ? (
              <div>
                <dt className="eyebrow">Data disk</dt>
                <dd className="mt-0.5 font-mono text-[13px] text-ink">
                  {inst.data_disk_gb} GB at <span className="text-muted">/data</span>
                </dd>
              </div>
            ) : null}
          </dl>
        </Card>

        {sessions && sessions.sessions.length > 0 && (
          <div className="grid gap-3 sm:grid-cols-3">
            <Card>
              <Stat
                label="Total connected"
                value={duration(sessions.total_connected_seconds)}
                delta={`${sess.length} session${sess.length === 1 ? "" : "s"} on record`}
                deltaTone="muted"
              />
            </Card>
            <Card>
              <Stat
                label="Data in / out"
                value={
                  <span>
                    {bytes(totalIn)} <span className="text-faint">/</span> {bytes(totalOut)}
                  </span>
                }
                delta="metadata only, never contents"
                deltaTone="muted"
              />
            </Card>
            <Card>
              <Stat
                label="Active now"
                value={<AnimatedNumber value={activeSessions} />}
                delta={activeSessions > 0 ? "live connection" : "no live connection"}
                deltaTone={activeSessions > 0 ? "ok" : "muted"}
              />
            </Card>
          </div>
        )}

        {sessions && sessions.sessions.length > 0 && (
          <Card className="p-0">
            <div className="flex flex-wrap items-start justify-between gap-4 p-6 pb-4">
              <div>
                <h2 className="text-h3 font-medium text-ink">Connection sessions</h2>
                <p className="mt-1 text-small text-muted">
                  Metadata only. Session contents are never visible to us.
                </p>
              </div>
              {/* Two points can only draw a straight line, which reads as a
                  trend without being one. Wait for a third session. */}
              {durationTrend.length >= 3 && (
                <div className="flex items-center gap-2">
                  <span className="font-mono text-[11px] text-faint">session length</span>
                  <Sparkline data={durationTrend} tone="amber" />
                </div>
              )}
            </div>
            <Table>
              <THead>
                <TR className="hover:bg-transparent">
                  <TH className="pl-6">Started</TH>
                  <TH>Duration</TH>
                  <TH>In / Out</TH>
                  <TH>Source</TH>
                  <TH className="pr-6">Status</TH>
                </TR>
              </THead>
              <TBody>
                {sessions.sessions.slice(0, 20).map((s, i) => (
                  <TR key={i}>
                    <TD className="pl-6 text-[13px] text-muted">{dateTimeStr(s.started_at)}</TD>
                    <TD className="font-mono text-[13px]">{duration(s.duration_seconds)}</TD>
                    <TD className="font-mono text-[13px] text-muted">
                      {bytes(s.bytes_in)} / {bytes(s.bytes_out)}
                    </TD>
                    <TD className="font-mono text-[13px] text-muted">{s.source}</TD>
                    <TD className="pr-6">
                      {s.active ? <StatePill state="ACTIVE" /> : <span className="text-[13px] text-faint">ended</span>}
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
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
            Deleting destroys the disk{" "}
            <strong className="text-danger">immediately and permanently</strong>. There are no backups
            and no undo. Billing stops when deletion completes.
          </>
        }
      />

      <button
        type="button"
        onClick={() => nav("/instances")}
        className="mt-8 cursor-pointer font-mono text-[13px] text-faint transition-colors hover:text-muted"
      >
        all instances
      </button>
    </>
  );
}
