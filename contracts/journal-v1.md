# NodeHive agent journal format v1 (FROZEN — CTO ruling HA-Q4)

Source: UNIFIED_DESIGN §2.3 journal contract (R-35). Consumers: the D17 DB-restore
journal-replay runbook and the QA CP-8 game-day. Any change to this file MUST land in the
same PR as the agent journal module + D17 + the CP-8 fixtures (same-PR tax as wire-v1).

## Location and lifecycle

- One file per command: `/var/lib/nodehive/journal/<command_id>.json`.
- Append-only. The agent NEVER rewrites or truncates a journal file.
- Retention: files whose last entry is older than **90 days** are GC'd.
- The `received` entry is written **and fsync'd before the first side-effecting step**
  of any pipeline. Journal write failure = command failure (never act un-journaled).

## File format

JSON Lines (one JSON object per line, `\n`-terminated, UTF-8). A crash may leave a
truncated final line; readers MUST ignore an unparsable trailing line. Each line:

| Field | Type | Notes |
|---|---|---|
| `v` | int | format version, `1` |
| `command_id` | string | UUID of the command (file name matches) |
| `type` | string | `CREATE_VM` \| `DELETE_VM` \| `REBOOT_VM` |
| `instance_id` | string | |
| `phase` | string | `received` \| `started` \| `step:<name>` \| `ok` \| `error` |
| `at` | string | UTC RFC3339Nano |
| `payload` | object | ONLY on `received`: the **full command payload** (R-35 — restore replay needs full CREATE_VM payloads) |
| `detail` | object | optional; on `ok` for CREATE: `{vm_ip, mac, host_key_fingerprints[]}` |
| `error` | string | only on `error`: message incl. failing step + stderr tail (≤4 KB) |

CREATE step names, in order: `preconditions`, `workspace`, `overlay`, `seed`, `nvram`,
`dhcp-reservation`, `define-start`, `dnat`, `ssh-ready`, `keyscan`, `report`.

## Replay semantics (what D17 relies on)

- A file whose last entry is `ok` for a CREATE_VM, with a `received` line carrying the
  full payload, is sufficient to reconstruct the instance row (vm_name = instance UUID,
  ssh_port, gpu_pci_address, shape) for the restore-window diff.
- A file ending in `error` means the agent ran the full DELETE body: zero residue is the
  contract; the instance is NOT live on this host.
- A file ending in `received`/`started`/`step:*` means the command was interrupted; the
  agent's reconcile resolves it on next start (probe-pass ⇒ journaled ok; else delete+rebuild).
