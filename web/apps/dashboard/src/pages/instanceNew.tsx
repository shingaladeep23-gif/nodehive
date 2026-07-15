import { type FormEvent, useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Banner, Button, Field, Spinner, cn } from "@nodehive/ui";
import { api, ApiError, type InstanceType, type SSHKey } from "../lib/api";
import { PageHeader } from "../components/PageHeader";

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
      <PageHeader title="Create instance" subtitle="One shape, one price, live availability." />
      {keys.length === 0 ? (
        <Banner tone="warn">
          You need an SSH key first — <Link to="/ssh-keys" className="underline">add one here</Link>. (
          <span className="font-mono">ssh-keygen -t ed25519</span> if you don't have one.)
        </Banner>
      ) : (
        <form onSubmit={submit} className="max-w-2xl space-y-6">
          {error && <Banner tone="danger">{error}</Banner>}

          <fieldset>
            <legend className="mb-2 text-[13px] font-medium text-fg">Instance type</legend>
            <div className="grid gap-3 sm:grid-cols-2">
              {types.map((t) => {
                const soldOut = t.available_count === 0;
                return (
                  <label
                    key={t.id}
                    className={cn(
                      "relative block cursor-pointer rounded-xl border p-4 transition-colors",
                      typeID === t.id ? "border-accent bg-accent/5" : "border-line bg-panel hover:border-line-strong",
                      soldOut && "opacity-60",
                    )}
                  >
                    <input
                      type="radio"
                      name="type"
                      className="sr-only"
                      checked={typeID === t.id}
                      onChange={() => setTypeID(t.id)}
                    />
                    <div className="flex items-baseline justify-between">
                      <span className="font-mono text-sm font-semibold">{t.gpu_model}</span>
                      <span className="font-mono text-sm text-accent">${t.price_usd_hour.toFixed(2)}/hr</span>
                    </div>
                    <p className="mt-1 text-[13px] text-muted">
                      {t.vcpus} vCPU · {Math.round(t.ram_mb / 1024)} GB RAM · {t.disk_gb} GB NVMe
                    </p>
                    <p className={cn("mt-2 font-mono text-[11px]", soldOut ? "text-red-400" : "text-green-400")}>
                      {soldOut ? "sold out — waitlist: hello@nodehive.io" : `${t.available_count} available now`}
                    </p>
                  </label>
                );
              })}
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
              className="w-full cursor-pointer rounded-lg border border-line bg-bg px-3 py-2 text-sm text-fg focus:border-accent focus:outline-none"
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
