import { useMemo, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Plus, Server } from "lucide-react";
import {
  Banner,
  Button,
  Card,
  EmptyState,
  StatusTag,
  Table,
  TBody,
  TD,
  TH,
  THead,
  TR,
} from "@nodehive/ui";
import { api, type Billing, type InstanceSummary } from "../lib/api";
import { ageStr, shortID } from "../lib/format";
import { usePoll } from "../lib/usePoll";
import { PageHeader } from "../components/PageHeader";
import { StatePill } from "../components/StatePill";
import { Telemetry } from "../components/Telemetry";
import { SkeletonStats, SkeletonTable } from "../components/Loaders";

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

  // Calm, load-once billing read for the telemetry instrument (same /v1/billing
  // contract as the Billing page; not part of the instances poll cadence).
  const { data: billing } = usePoll<Billing>(() => api.get<Billing>("/v1/billing"), 0);

  const active = useMemo(() => data?.filter((r) => r.state !== "DESTROYED") ?? [], [data]);
  const destroyed = useMemo(() => data?.filter((r) => r.state === "DESTROYED") ?? [], [data]);
  const running = useMemo(() => active.filter((r) => r.state === "RUNNING"), [active]);
  const reachable = useMemo(
    () => running.filter((r) => r.host_reachable).length,
    [running],
  );

  const spendTrend = useMemo(
    () =>
      billing
        ? [...billing.invoices]
            .sort((a, b) => a.period_start.localeCompare(b.period_start))
            .map((i) => i.net_usd)
        : [],
    [billing],
  );

  return (
    <>
      <PageHeader
        eyebrow="Compute"
        title="Instances"
        subtitle="Whole-GPU VMs. Billed only for reachable hours."
        actions={
          <div className="flex items-center gap-3">
            {running.length > 0 && (
              <StatusTag state="live" className="max-sm:hidden">
                live
              </StatusTag>
            )}
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => nav("/instances/new")}>
              Create instance
            </Button>
          </div>
        }
      />
      {error && <Banner tone="danger" className="mb-4">{error.message}</Banner>}
      {data === null ? (
        <>
          <SkeletonStats count={4} />
          <SkeletonTable rows={4} cols={5} />
        </>
      ) : active.length === 0 ? (
        <EmptyState
          icon={Server}
          title="No instances yet"
          body="Create one and you'll be running nvidia-smi in a few minutes. No card required."
          action={
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => nav("/instances/new")}>
              Create instance
            </Button>
          }
        />
      ) : (
        <>
          <Telemetry
            monthToDate={billing?.month_to_date_usd ?? 0}
            creditBalance={billing?.credit_balance_usd ?? 0}
            cap={billing?.spend_cap_usd ?? null}
            spendTrend={spendTrend}
            reachable={reachable}
            running={running.length}
            active={active.length}
            live={reachable > 0}
            pending={billing === null}
          />
          <Card className="nh-reveal p-0">
            <Table>
              <THead>
                <TR className="hover:bg-transparent">
                  <TH className="pl-6">Name</TH>
                  <TH>State</TH>
                  <TH>Type</TH>
                  <TH>SSH port</TH>
                  <TH className="pr-6">Age</TH>
                </TR>
              </THead>
              <TBody>
                {active.map((r) => (
                  <TR key={r.id} className="cursor-pointer" onClick={() => nav(`/instances/${r.id}`)}>
                    <TD className="pl-6 font-mono text-[13px]">
                      <Link to={`/instances/${r.id}`} className="hover:text-amber-ink">
                        {r.name || shortID(r.id)}
                      </Link>
                    </TD>
                    <TD>
                      {/* One pill, not two: "running" + a separate "unreachable" chip
                          made the ambiguous case (is it up or not?) require reading
                          two labels. A single compound state removes the parsing
                          step — one glance, one unmistakable answer. */}
                      {r.state === "RUNNING" && !r.host_reachable ? (
                        <StatusTag state="warn">running · unreachable</StatusTag>
                      ) : (
                        <StatePill state={r.state} />
                      )}
                    </TD>
                    <TD className="font-mono text-[13px] text-muted">{r.instance_type}</TD>
                    <TD className="font-mono text-[13px] text-muted">{r.ssh_port ?? "-"}</TD>
                    <TD className="pr-6 text-[13px] text-muted">{ageStr(r.created_at)}</TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          </Card>
        </>
      )}
      {destroyed.length > 0 && (
        <details className="mt-6">
          <summary className="cursor-pointer font-mono text-[13px] text-faint hover:text-muted">
            {destroyed.length} destroyed instance{destroyed.length > 1 ? "s" : ""}
          </summary>
          <Card className="mt-3 p-0">
            <Table>
              <TBody>
                {destroyed.map((r) => (
                  <TR key={r.id} className="cursor-pointer" onClick={() => nav(`/instances/${r.id}`)}>
                    <TD className="pl-6 font-mono text-[13px] text-muted">{r.name || shortID(r.id)}</TD>
                    <TD>
                      <StatePill state={r.state} />
                    </TD>
                    <TD className="pr-6 text-[13px] text-faint">{ageStr(r.created_at)}</TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          </Card>
        </details>
      )}
    </>
  );
}
