import { useMemo, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Cpu, Plus, Server, Wifi } from "lucide-react";
import {
  AnimatedNumber,
  Banner,
  Button,
  EmptyState,
  Spinner,
  Stat,
  StatePill,
  StatusTag,
  Table,
  Td,
  Th,
  Tr,
} from "@nodehive/ui";
import { api, type InstanceSummary } from "../lib/api";
import { ageStr, shortID } from "../lib/format";
import { usePoll } from "../lib/usePoll";
import { PageHeader } from "../components/PageHeader";

const TRANSITIONAL = new Set(["REQUESTED", "SCHEDULED", "PROVISIONING", "DELETING"]);

export function pollFor(states: string[]): number {
  if (states.some((s) => TRANSITIONAL.has(s))) return 5000;
  if (states.includes("RUNNING")) return 60000;
  return 0;
}

export function InstancesPage() {
  const nav = useNavigate();
  const [interval, setPollInterval] = useState(5000);
  const { data, error } = usePoll<InstanceSummary[]>(async () => {
    const rows = await api.get<InstanceSummary[]>("/v1/instances");
    setPollInterval(pollFor(rows.map((r) => r.state)));
    return rows;
  }, interval);

  const active = useMemo(() => data?.filter((r) => r.state !== "DESTROYED") ?? [], [data]);
  const destroyed = useMemo(() => data?.filter((r) => r.state === "DESTROYED") ?? [], [data]);
  const running = useMemo(() => active.filter((r) => r.state === "RUNNING"), [active]);
  const reachable = useMemo(
    () => running.filter((r) => r.host_reachable).length,
    [running],
  );

  return (
    <>
      <PageHeader
        eyebrow="Compute"
        title="Instances"
        subtitle="Whole-GPU VMs. Billed only for reachable hours."
        actions={
          <div className="flex items-center gap-3">
            {running.length > 0 && <StatusTag label="live" tone="accent" pulse className="max-sm:hidden" />}
            <Button variant="primary" onClick={() => nav("/instances/new")}>
              <Plus className="size-4" /> Create instance
            </Button>
          </div>
        }
      />
      {error && <Banner tone="danger" className="mb-4">{error.message}</Banner>}
      {data === null ? (
        <Spinner label="loading instances…" className="py-20" />
      ) : active.length === 0 ? (
        <EmptyState
          icon={<Server />}
          title="No instances yet"
          body="Create one and you'll be running nvidia-smi in a few minutes. No card required."
          action={
            <Button variant="primary" onClick={() => nav("/instances/new")}>
              <Plus className="size-4" /> Create instance
            </Button>
          }
        />
      ) : (
        <>
          <div className="mb-6 grid gap-3 sm:grid-cols-3">
            <Stat label="Active" value={<AnimatedNumber value={active.length} />} icon={<Server />} />
            <Stat label="Running" value={<AnimatedNumber value={running.length} />} tone="accent" icon={<Cpu />} />
            <Stat
              label="Reachable now"
              value={<AnimatedNumber value={reachable} />}
              icon={<Wifi />}
              sub="these accrue billing"
            />
          </div>
          <Table>
          <thead>
            <tr>
              <Th>Name</Th>
              <Th>State</Th>
              <Th>Type</Th>
              <Th>SSH port</Th>
              <Th>Age</Th>
            </tr>
          </thead>
          <tbody>
            {active.map((r) => (
              <Tr key={r.id} clickable onClick={() => nav(`/instances/${r.id}`)}>
                <Td className="font-mono text-[13px]">
                  <Link to={`/instances/${r.id}`} className="hover:text-accent">
                    {r.name || shortID(r.id)}
                  </Link>
                </Td>
                <Td>
                  <div className="flex items-center gap-2">
                    <StatePill state={r.state} pulse={TRANSITIONAL.has(r.state)} />
                    {r.state === "RUNNING" && !r.host_reachable && (
                      <StatePill state="UNREACHABLE" tone="danger" />
                    )}
                  </div>
                </Td>
                <Td className="font-mono text-[13px] text-muted">{r.instance_type}</Td>
                <Td className="font-mono text-[13px] text-muted">{r.ssh_port ?? "—"}</Td>
                <Td className="text-[13px] text-muted">{ageStr(r.created_at)}</Td>
              </Tr>
            ))}
          </tbody>
          </Table>
        </>
      )}
      {destroyed.length > 0 && (
        <details className="mt-6">
          <summary className="cursor-pointer font-mono text-[13px] text-faint hover:text-muted">
            {destroyed.length} destroyed instance{destroyed.length > 1 ? "s" : ""}
          </summary>
          <div className="mt-3">
            <Table>
              <tbody>
                {destroyed.map((r) => (
                  <Tr key={r.id} clickable onClick={() => nav(`/instances/${r.id}`)}>
                    <Td className="font-mono text-[13px] text-muted">{r.name || shortID(r.id)}</Td>
                    <Td><StatePill state={r.state} /></Td>
                    <Td className="text-[13px] text-faint">{ageStr(r.created_at)}</Td>
                  </Tr>
                ))}
              </tbody>
            </Table>
          </div>
        </details>
      )}
    </>
  );
}
