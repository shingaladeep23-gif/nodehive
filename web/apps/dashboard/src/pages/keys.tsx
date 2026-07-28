import { type FormEvent, useState } from "react";
import { KeyRound, Plus, Terminal, Trash2 } from "lucide-react";
import {
  Banner,
  Button,
  Card,
  CodeBlock,
  EmptyState,
  Field,
  Input,
  Modal,
  Spinner,
  Table,
  TBody,
  TD,
  Textarea,
  TH,
  THead,
  TR,
} from "@nodehive/ui";
import { api, ApiError, type APIKey, type SSHKey } from "../lib/api";
import { ageStr } from "../lib/format";
import { usePoll } from "../lib/usePoll";
import { PageHeader } from "../components/PageHeader";

function Loading({ label }: { label: string }) {
  return (
    <div className="grid place-items-center py-20 text-muted">
      <Spinner size={20} label={label} />
    </div>
  );
}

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
          <Button
            variant="primary"
            icon={<Plus className="size-4" />}
            onClick={() => setOpen(true)}
            disabled={(data?.length ?? 0) >= 5}
          >
            Add key
          </Button>
        }
      />
      {data === null ? (
        <Loading label="Loading keys" />
      ) : data.length === 0 ? (
        <EmptyState
          icon={Terminal}
          title="No SSH keys"
          body={
            <>
              Generate one with <span className="font-mono text-ink">ssh-keygen -t ed25519</span> and paste
              the .pub contents here.
            </>
          }
          action={
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setOpen(true)}>
              Add key
            </Button>
          }
        />
      ) : (
        <Card className="p-0">
          <Table>
            <THead>
              <TR className="hover:bg-transparent">
                <TH className="pl-6">Name</TH>
                <TH>Fingerprint</TH>
                <TH>Added</TH>
                <TH className="w-16 pr-6" aria-label="actions" />
              </TR>
            </THead>
            <TBody>
              {data.map((k) => (
                <TR key={k.id}>
                  <TD className="pl-6 font-mono text-[13px]">{k.name}</TD>
                  <TD className="break-all font-mono text-[12px] text-muted">{k.fingerprint}</TD>
                  <TD className="text-[13px] text-muted">{ageStr(k.created_at)} ago</TD>
                  <TD className="pr-6">
                    <Button variant="ghost" size="sm" aria-label={`Delete ${k.name}`} onClick={() => void remove(k.id)}>
                      <Trash2 className="size-4" />
                    </Button>
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </Card>
      )}

      <Modal open={open} onClose={() => setOpen(false)} title="Add SSH key">
        <form onSubmit={add} className="space-y-4">
          {error && <Banner tone="danger">{error}</Banner>}
          <Field label="Name" htmlFor="key-name">
            <Input
              id="key-name"
              className="font-mono"
              placeholder="laptop"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </Field>
          <Field label="Public key" htmlFor="pubkey" helper="One line: ssh-ed25519, ssh-rsa, or ecdsa-sha2-*.">
            <Textarea
              id="pubkey"
              required
              rows={4}
              placeholder="ssh-ed25519 AAAA... you@laptop"
              value={pubKey}
              onChange={(e) => setPubKey(e.target.value)}
            />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="ghost" onClick={() => setOpen(false)}>
              Cancel
            </Button>
            <Button type="submit" variant="primary" loading={busy}>
              Add key
            </Button>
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
        subtitle="Bearer tokens for curl and scripts. Shown once at creation, so store them safely."
      />
      {error && <Banner tone="danger" className="mb-4">{error}</Banner>}
      {minted && (
        <Banner tone="ok" className="mb-6">
          <div className="space-y-2">
            <p>
              Key <span className="font-mono">{minted.name}</span> created. Copy it now, it will not be
              shown again.
            </p>
            <CodeBlock code={minted.token} />
          </div>
        </Banner>
      )}

      <form onSubmit={create} className="mb-6 flex items-end gap-3">
        <Field label="Name" htmlFor="apikey-name" className="w-56">
          <Input
            id="apikey-name"
            className="font-mono"
            placeholder="ci"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </Field>
        <Button type="submit" variant="primary" loading={busy} icon={<Plus className="size-4" />}>
          Create key
        </Button>
      </form>

      {data === null ? (
        <Loading label="Loading keys" />
      ) : data.length === 0 ? (
        <EmptyState icon={KeyRound} title="No API keys" body="Create one to use the /v1 API from scripts." />
      ) : (
        <Card className="p-0">
          <Table>
            <THead>
              <TR className="hover:bg-transparent">
                <TH className="pl-6">Name</TH>
                <TH>Created</TH>
                <TH>Last used</TH>
                <TH className="w-16 pr-6" aria-label="actions" />
              </TR>
            </THead>
            <TBody>
              {data.map((k) => (
                <TR key={k.id}>
                  <TD className="pl-6 font-mono text-[13px]">{k.name}</TD>
                  <TD className="text-[13px] text-muted">{ageStr(k.created_at)} ago</TD>
                  <TD className="text-[13px] text-muted">
                    {k.last_used_at ? ageStr(k.last_used_at) + " ago" : "never"}
                  </TD>
                  <TD className="pr-6">
                    <Button variant="ghost" size="sm" aria-label={`Revoke ${k.name}`} onClick={() => void revoke(k.id)}>
                      <Trash2 className="size-4" />
                    </Button>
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
