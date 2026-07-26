import { type FormEvent, type ReactNode, useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Check, Cpu, HardDrive, MemoryStick } from "lucide-react";
import { Banner, Button, Field, Spinner, cn } from "@nodehive/ui";
import { api, ApiError, type InstanceType, type SSHKey } from "../lib/api";
import { PageHeader } from "../components/PageHeader";

function SpecChip({ icon: Icon, children }: { icon: typeof Cpu; children: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-1.5 rounded-md border border-line bg-panel-2/60 px-2 py-1 font-mono text-[11px] text-muted">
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
        "group relative block overflow-hidden rounded-2xl border p-5 transition-all duration-200",
        soldOut ? "cursor-not-allowed opacity-60" : "cursor-pointer",
        selected
          ? "border-accent bg-accent/5 shadow-glow"
          : "border-line bg-panel hover:-translate-y-0.5 hover:border-line-strong",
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
          aria-hidden
          className="nh-gradient-bg-3 absolute right-4 top-4 grid size-5 place-items-center rounded-full text-accent-fg"
        >
          <Check className="size-3.5" />
        </span>
      )}
      <div className="flex items-center gap-2.5">
        <span
          aria-hidden
          className="grid size-9 shrink-0 place-items-center text-accent"
          style={{ clipPath: "polygon(50% 0%, 93% 25%, 93% 75%, 50% 100%, 7% 75%, 7% 25%)", background: "color-mix(in srgb, var(--color-accent) 16%, transparent)" }}
        >
          <Cpu className="size-4" />
        </span>
        <span className="font-mono text-base font-semibold tracking-tight text-fg">{t.gpu_model}</span>
      </div>

      <div className="mt-4 flex items-end justify-between gap-3">
        <div className="flex flex-wrap gap-1.5">
          <SpecChip icon={Cpu}>{t.vcpus} vCPU</SpecChip>
          <SpecChip icon={MemoryStick}>{Math.round(t.ram_mb / 1024)} GB</SpecChip>
          <SpecChip icon={HardDrive}>{t.disk_gb} GB</SpecChip>
        </div>
        <div className="text-right">
          <div className="nh-gradient-text font-mono text-xl font-semibold leading-none">
            ${t.price_usd_hour.toFixed(2)}
          </div>
          <div className="mt-1 font-mono text-[11px] text-faint">per hour</div>
        </div>
      </div>

      <div className="mt-4 flex items-center gap-2 border-t border-line/70 pt-3">
        {soldOut ? (
          <span className="font-mono text-[12px] text-danger">sold out — waitlist: hello@nodehive.io</span>
        ) : (
          <>
            <span className="relative flex size-2">
              <span className="absolute inline-flex size-full animate-ping rounded-full bg-ok opacity-60" />
              <span className="relative inline-flex size-2 rounded-full bg-ok" />
            </span>
            <span className="font-mono text-[12px] text-ok">{t.available_count} available now</span>
          </>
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

  if (types === null || keys === null) return <Spinner label="loading…" className="py-20" />;

  return (
    <>
      <PageHeader eyebrow="Compute" title="Create instance" subtitle="One shape, one price, live availability." />
      {keys.length === 0 ? (
        <Banner tone="warn">
          You need an SSH key first — <Link to="/ssh-keys" className="underline">add one here</Link>. (
          <span className="font-mono">ssh-keygen -t ed25519</span> if you don't have one.)
        </Banner>
      ) : (
        <form onSubmit={submit} className="max-w-2xl space-y-7">
          {error && <Banner tone="danger">{error}</Banner>}

          <fieldset>
            <legend className="mb-3 text-[13px] font-medium text-fg">Instance type</legend>
            <div className="grid gap-3 sm:grid-cols-2">
              {types.map((t) => (
                <GpuCard key={t.id} t={t} selected={typeID === t.id} onSelect={() => setTypeID(t.id)} />
              ))}
            </div>
          </fieldset>

          <div>
            <label htmlFor="sshkey" className="mb-1.5 block text-[13px] font-medium text-fg">
              SSH key
            </label>
            <select
              id="sshkey"
              value={keyID}
              onChange={(e) => setKeyID(e.target.value)}
              className="w-full cursor-pointer rounded-lg border border-line bg-bg px-3 py-2 text-sm text-fg transition-colors focus:border-accent focus:outline-none"
            >
              {keys.map((k) => (
                <option key={k.id} value={k.id}>
                  {k.name} — {k.fingerprint}
                </option>
              ))}
            </select>
          </div>

          <Field
            label="Name"
            mono
            required
            placeholder="my-training-box"
            hint="Lowercase letters, digits, hyphens. Max 63 chars."
            pattern="[a-z0-9-]{1,63}"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />

          <label className="flex cursor-pointer items-start gap-3 rounded-xl border border-warn/40 bg-warn-dim/60 p-4 text-[13px] leading-relaxed text-amber-100/90">
            <input
              type="checkbox"
              required
              checked={disclosed}
              onChange={(e) => setDisclosed(e.target.checked)}
              className="mt-0.5 size-4 shrink-0 cursor-pointer accent-amber-500"
            />
            <span>
              I understand this instance runs on a curated, identity-verified person's machine — not a
              datacenter. A skilled host could inspect a running VM. Disks are NOT backed up;
              interrupted hours are credited on your weekly statement but lost work is not recoverable.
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
