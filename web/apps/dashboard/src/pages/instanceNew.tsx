import { type FormEvent, type ReactNode, useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Check, Cpu, HardDrive, MemoryStick } from "lucide-react";
import { Banner, Button, Field, Input, Select, Spinner, StatusTag, cn } from "@nodehive/ui";
import { api, ApiError, type InstanceType, type SSHKey } from "../lib/api";
import { PageHeader } from "../components/PageHeader";

function SpecChip({ icon: Icon, children }: { icon: typeof Cpu; children: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-1.5 rounded-control border border-line bg-panel-2 px-2 py-1 font-mono text-[11px] text-muted">
      <Icon className="size-3.5 text-faint" />
      {children}
    </span>
  );
}

function GpuCard({
  t,
  selected,
  onSelect,
}: {
  t: InstanceType;
  selected: boolean;
  onSelect: () => void;
}) {
  const soldOut = t.available_count === 0;
  return (
    <label
      className={cn(
        "group relative block rounded-card border p-5 transition-colors duration-[var(--dur-base)] ease-[var(--ease-expo)]",
        soldOut ? "cursor-not-allowed opacity-60" : "cursor-pointer",
        selected
          ? "border-amber bg-amber-dim"
          : "border-line bg-panel hover:border-line-strong",
      )}
    >
      <input
        type="radio"
        name="type"
        className="sr-only"
        checked={selected}
        disabled={soldOut}
        onChange={onSelect}
      />
      {selected && (
        <span
          aria-hidden="true"
          className="absolute right-4 top-4 grid size-5 place-items-center rounded-pill bg-amber text-on-amber"
        >
          <Check className="size-3.5" />
        </span>
      )}
      <div className="flex items-center gap-2.5">
        <span
          aria-hidden="true"
          className="grid size-9 shrink-0 place-items-center rounded-control border border-line text-amber-ink"
        >
          <Cpu className="size-4" />
        </span>
        <span className="font-mono text-body font-medium tracking-tight text-ink">{t.gpu_model}</span>
      </div>

      <div className="mt-4 flex items-end justify-between gap-3">
        <div className="flex flex-wrap gap-1.5">
          <SpecChip icon={Cpu}>{t.vcpus} vCPU</SpecChip>
          <SpecChip icon={MemoryStick}>{Math.round(t.ram_mb / 1024)} GB</SpecChip>
          <SpecChip icon={HardDrive}>{t.disk_gb} GB</SpecChip>
        </div>
        <div className="text-right">
          <div className="tnum font-mono text-h2 font-medium leading-none text-ink">
            ${t.price_usd_hour.toFixed(2)}
          </div>
          <div className="mt-1 font-mono text-[11px] text-faint">per hour</div>
        </div>
      </div>

      <div className="mt-4 flex items-center gap-2 border-t border-line pt-3">
        {soldOut ? (
          <span className="font-mono text-[12px] text-danger">sold out. waitlist: hello@nodehive.io</span>
        ) : (
          <StatusTag state="ok" className="text-[12px]">
            {t.available_count} available now
          </StatusTag>
        )}
      </div>
    </label>
  );
}

export function InstanceNewPage() {
  const nav = useNavigate();
  const [types, setTypes] = useState<InstanceType[] | null>(null);
  const [keys, setKeys] = useState<SSHKey[] | null>(null);
  const [typeID, setTypeID] = useState("");
  const [keyID, setKeyID] = useState("");
  const [name, setName] = useState("");
  const [disclosed, setDisclosed] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    void api.get<InstanceType[]>("/v1/instance-types").then((t) => {
      setTypes(t);
      const first = t.find((x) => x.available_count > 0) ?? t[0];
      if (first) setTypeID(first.id);
    });
    void api.get<SSHKey[]>("/v1/ssh-keys").then((k) => {
      setKeys(k);
      if (k[0]) setKeyID(k[0].id);
    });
  }, []);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const inst = await api.post<{ id: string }>("/v1/instances", {
        ssh_key_id: keyID,
        instance_type: typeID,
        name,
      });
      nav(`/instances/${inst.id}`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "create failed");
      setBusy(false);
    }
  }

  if (types === null || keys === null) {
    return (
      <div className="grid place-items-center py-20 text-muted">
        <Spinner size={20} label="Loading" />
      </div>
    );
  }

  return (
    <>
      <PageHeader eyebrow="Compute" title="Create instance" subtitle="One shape, one price, live availability." />
      {keys.length === 0 ? (
        <Banner tone="warn">
          You need an SSH key first.{" "}
          <Link to="/ssh-keys" className="underline">
            Add one here
          </Link>
          . (<span className="font-mono">ssh-keygen -t ed25519</span> if you don't have one.)
        </Banner>
      ) : (
        <form onSubmit={submit} className="max-w-2xl space-y-7">
          {error && <Banner tone="danger">{error}</Banner>}

          <fieldset>
            <legend className="mb-3 text-small font-medium text-ink">Instance type</legend>
            <div className="grid gap-3 sm:grid-cols-2">
              {types.map((t) => (
                <GpuCard key={t.id} t={t} selected={typeID === t.id} onSelect={() => setTypeID(t.id)} />
              ))}
            </div>
          </fieldset>

          <Field label="SSH key" htmlFor="sshkey">
            <Select id="sshkey" value={keyID} onChange={(e) => setKeyID(e.target.value)}>
              {keys.map((k) => (
                <option key={k.id} value={k.id}>
                  {k.name} ({k.fingerprint})
                </option>
              ))}
            </Select>
          </Field>

          <Field label="Name" htmlFor="name" helper="Lowercase letters, digits, hyphens. Max 63 chars.">
            <Input
              id="name"
              required
              placeholder="my-training-box"
              pattern="[a-z0-9-]{1,63}"
              className="font-mono"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </Field>

          <label className="flex cursor-pointer items-start gap-3 rounded-card border border-warn/40 bg-warn-dim p-4 text-small leading-relaxed text-ink">
            <input
              type="checkbox"
              required
              checked={disclosed}
              onChange={(e) => setDisclosed(e.target.checked)}
              className="mt-0.5 size-4 shrink-0 cursor-pointer accent-amber"
            />
            <span>
              I understand this instance runs on a curated, identity-verified person's machine, not a
              datacenter. A skilled host could inspect a running VM. Disks are NOT backed up.
              Interrupted hours are credited on your weekly statement but lost work is not recoverable.
            </span>
          </label>

          <div className="flex gap-3">
            <Button type="submit" variant="primary" size="lg" loading={busy} disabled={!disclosed}>
              Create instance
            </Button>
            <Button type="button" variant="ghost" size="lg" onClick={() => nav("/instances")}>
              Cancel
            </Button>
          </div>
        </form>
      )}
    </>
  );
}
