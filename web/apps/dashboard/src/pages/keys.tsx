import { type FormEvent, useState } from "react";
import { KeyRound, Plus, Terminal, Trash2 } from "lucide-react";
import {
  Banner,
  Button,
  CodeBlock,
  EmptyState,
  Field,
  Modal,
  Spinner,
  Table,
  Td,
  TextArea,
  Th,
  Tr,
} from "@nodehive/ui";
import { api, ApiError, type APIKey, type SSHKey } from "../lib/api";
import { ageStr } from "../lib/format";
import { usePoll } from "../lib/usePoll";
import { PageHeader } from "../components/PageHeader";

export function SSHKeysPage() {
  const { data, reload } = usePoll<SSHKey[]>(() => api.get<SSHKey[]>("/v1/ssh-keys"), 0);
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [pubKey, setPubKey] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function add(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api.post("/v1/ssh-keys", { name, public_key: pubKey });
      setOpen(false);
      setName("");
      setPubKey("");
      await reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "add failed");
    } finally {
      setBusy(false);
    }
  }

  async function remove(id: string) {
    await api.del(`/v1/ssh-keys/${id}`);
    await reload();
  }

  return (
    <>
      <PageHeader
        eyebrow="Access"
        title="SSH keys"
        subtitle="Injected into new instances at first boot. Max 5 per account; deleting a key never touches running instances."
        actions={
          <Button variant="primary" onClick={() => setOpen(true)} disabled={(data?.length ?? 0) >= 5}>
            <Plus className="size-4" /> Add key
          </Button>
        }
      />
      {data === null ? (
        <Spinner label="loading keys…" className="py-20" />
      ) : data.length === 0 ? (
        <EmptyState
          icon={<Terminal />}
          title="No SSH keys"
          body={
            <>
              Generate one with <span className="font-mono text-fg">ssh-keygen -t ed25519</span> and paste
              the .pub contents here.
            </>
          }
          action={
            <Button variant="primary" onClick={() => setOpen(true)}>
              <Plus className="size-4" /> Add key
            </Button>
          }
        />
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>Name</Th>
              <Th>Fingerprint</Th>
              <Th>Added</Th>
              <Th className="w-16" aria-label="actions" />
            </tr>
          </thead>
          <tbody>
            {data.map((k) => (
              <Tr key={k.id}>
                <Td className="font-mono text-[13px]">{k.name}</Td>
                <Td className="break-all font-mono text-[12px] text-muted">{k.fingerprint}</Td>
                <Td className="text-[13px] text-muted">{ageStr(k.created_at)} ago</Td>
                <Td>
                  <Button variant="ghost" size="sm" aria-label={`Delete ${k.name}`} onClick={() => void remove(k.id)}>
                    <Trash2 className="size-4" />
                  </Button>
                </Td>
              </Tr>
            ))}
          </tbody>
        </Table>
      )}

      <Modal open={open} onClose={() => setOpen(false)} title="Add SSH key">
        <form onSubmit={add} className="space-y-4">
          {error && <Banner tone="danger">{error}</Banner>}
          <Field label="Name" mono placeholder="laptop" value={name} onChange={(e) => setName(e.target.value)} />
          <TextArea
            label="Public key"
            required
            rows={4}
            placeholder="ssh-ed25519 AAAA… you@laptop"
            hint="One line: ssh-ed25519, ssh-rsa, or ecdsa-sha2-*."
            value={pubKey}
            onChange={(e) => setPubKey(e.target.value)}
          />
          <div className="flex justify-end gap-2">
            <Button type="button" variant="ghost" onClick={() => setOpen(false)}>Cancel</Button>
            <Button type="submit" variant="primary" loading={busy}>Add key</Button>
          </div>
        </form>
      </Modal>
    </>
  );
}

export function APIKeysPage() {
  const { data, reload } = usePoll<APIKey[]>(() => api.get<APIKey[]>("/v1/api-keys"), 0);
  const [name, setName] = useState("");
  const [minted, setMinted] = useState<{ name: string; token: string } | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function create(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const k = await api.post<{ id: string; name: string; token: string }>("/v1/api-keys", { name });
      setMinted({ name: k.name, token: k.token });
      setName("");
      await reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "create failed");
    } finally {
      setBusy(false);
    }
  }

  async function revoke(id: string) {
    await api.del(`/v1/api-keys/${id}`);
    await reload();
  }

  return (
    <>
      <PageHeader
        eyebrow="Access"
        title="API keys"
        subtitle="Bearer tokens for curl and scripts. Shown once at creation — store them safely."
      />
      {error && <Banner tone="danger" className="mb-4">{error}</Banner>}
      {minted && (
        <div className="mb-6 space-y-2 rounded-xl border border-ok/40 bg-ok-dim p-4">
          <p className="text-[13px] text-green-200">
            Key <span className="font-mono">{minted.name}</span> created. Copy it now — it will not be
            shown again.
          </p>
          <CodeBlock code={minted.token} prompt="" />
        </div>
      )}

      <form onSubmit={create} className="mb-6 flex items-end gap-3">
        <Field label="Name" mono placeholder="ci" className="w-56" value={name} onChange={(e) => setName(e.target.value)} />
        <Button type="submit" variant="primary" loading={busy}>
          <Plus className="size-4" /> Create key
        </Button>
      </form>

      {data === null ? (
        <Spinner label="loading keys…" className="py-20" />
      ) : data.length === 0 ? (
        <EmptyState icon={<KeyRound />} title="No API keys" body="Create one to use the /v1 API from scripts." />
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>Name</Th>
              <Th>Created</Th>
              <Th>Last used</Th>
              <Th className="w-16" aria-label="actions" />
            </tr>
          </thead>
          <tbody>
            {data.map((k) => (
              <Tr key={k.id}>
                <Td className="font-mono text-[13px]">{k.name}</Td>
                <Td className="text-[13px] text-muted">{ageStr(k.created_at)} ago</Td>
                <Td className="text-[13px] text-muted">{k.last_used_at ? ageStr(k.last_used_at) + " ago" : "never"}</Td>
                <Td>
                  <Button variant="ghost" size="sm" aria-label={`Revoke ${k.name}`} onClick={() => void revoke(k.id)}>
                    <Trash2 className="size-4" />
                  </Button>
                </Td>
              </Tr>
            ))}
          </tbody>
        </Table>
      )}
    </>
  );
}
