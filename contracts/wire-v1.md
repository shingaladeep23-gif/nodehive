# NodeHive wire contract v1 (FROZEN at S1.0)

Source of truth: UNIFIED_DESIGN.md §2.1 agent API tables, mirrored verbatim (R-08/R-22).
Any change to this file MUST land in the same PR as: mockhived update + TE-0 update + D5 docs
update (EXECUTION_CONTEXT shared-surface rule 1). Conventions: JSON; error envelope
`{"error":{"code":"<snake_case>","message":"<text>"}}`; IDs UUIDv7; timestamps UTC ISO-8601.

## Auth

| Principal | Token | Notes |
|---|---|---|
| enrolling agent | `nh_enroll_<32B base62>` | 72 h TTL, single-use, hash nulled at register |
| steady-state agent | `Bearer nh_host_<32B base62>` | token IS the host identity — no host_id params anywhere |

## POST /agent/register

Request:

| Field | Type | Notes |
|---|---|---|
| `enrollment_token` | string | `nh_enroll_...` |
| `wg_pubkey` | string | host WireGuard public key |
| `agent_version` | string | semver / git describe |
| `gpus` | array | `[{pci_address, model, vram_mb}]` |

Response 200:

| Field | Type | Notes |
|---|---|---|
| `host_id` | uuid | |
| `agent_token` | string | `nh_host_...`, shown once |
| `heartbeat_interval_s` | int | 15 |
| `port_block_start` | int | |
| `port_block_size` | int | 1000 |
| `tunnel` | object? | **Optional (WIN-1).** WireGuard parameters — see below. |

No `vm_shape`, no `image_version` (R-09). Host lands **DRAINING**, not ONLINE (R-12).
Errors: `401 bad_enrollment_token` (incl. expired >72 h), `409 already_registered`.

### `tunnel` (WIN-1) — optional, on register AND heartbeat

Before WIN-1 the control plane assigned a gateway shard and a WG IP at register and never told
the agent; the values reached the host only by an installer templating `wg0.conf` out-of-band,
with the founder pairing manually (R-21). A consumer self-serve host has no founder behind it, so
the control plane now serves what it assigns.

| Field | Type | Notes |
|---|---|---|
| `wg_ip` | string | host tunnel address, **bare** (`10.77.0.2`) — the agent composes the CIDR from `wg_prefix_len` |
| `wg_prefix_len` | int | 24 |
| `wg_mtu` | int | 1380 |
| `gateway_pubkey` | string | the assigned gateway's WireGuard public key |
| `gateway_endpoint` | string | `host:port`, e.g. `gw.nodehive.io:51820` |
| `gateway_allowed_ips` | string | `10.77.0.1/32` — the gateway /32 and nothing wider (§5.1) |
| `persistent_keepalive_s` | int | 25 |

**Two independently-optional halves, each ALL-OR-NOTHING.** The `wg_ip` half and the gateway half
are emitted separately: a host can have an IP before its gateway has registered a key. A
half-populated gateway (a pubkey with no endpoint) is **never** emitted — it would make an agent
write a broken config. When neither half is known the key is **omitted entirely**; an empty
`tunnel` object is not a legal payload.

**Absence is NORMAL and means "not yet provisioned" — never revocation.** A host may enrol before
any gateway exists. Agents MUST NOT tear down a running tunnel because the field is missing, or a
control-plane hiccup becomes a fleet-wide outage.

**Agents MUST validate `gateway_allowed_ips`** before applying it: a single `/32` inside
`10.77.0.0/16`, else refuse to configure rather than widen. The value is served centrally so one
authority defines it, but a compromised or misconfigured control plane must not be able to
instruct hosts to route each other's traffic.

**Refresh rides the heartbeat, not register.** Register fires exactly once per host — a second
attempt is `409 already_registered` — so a gateway re-key, a DNS change, or a host that enrolled
before its gateway existed can only converge via the heartbeat response (≤15 s).

**Backward compatibility.** Purely additive: agents predating WIN-1 ignore the field (no decoder in
this repo sets `DisallowUnknownFields`) and are unaffected. An agent that manages its own tunnel
opts in with `tunnel_managed: true` in `agent.yaml`; the default `false` means the agent reads its
tunnel and never writes it, which keeps every installer-managed Linux host untouched.

## POST /agent/heartbeat  (every 15 s)

Request:

| Field | Type | Notes |
|---|---|---|
| `agent_version` | string | |
| `running_vms` | string[] | all `nh-*` domains with libvirt state `running` |
| `wg_handshake_age_s` | int | feeds `host_reachable` (R-17) |
| `disk_free_gb` | number | `/var/lib/nodehive` volume |
| `disk_total_gb` | number | auto-corrects `disk_budget_gb` on first heartbeat (R-15) |
| `preflight_errors` | string[] | empty when healthy |
| `drift` | object[] | `{instance_id?, kind}`; kinds: `vm-shut-off`, `vm-missing`, `vm-unreachable`, `orphan-cleaned`, `port-conflict`, `mass-orphan-blocked` |
| `images_ok` | string[] | image filenames present + sha-verified |
| `attestation` | object? | Track S #5 measured config: `{agent_sha256, nft_base, nft_tenants}`. Optional — pre-#5 agents omit it and the CP leaves attestation state untouched. Unsigned by design: on consumer hardware with no root of trust, a host-held signing key adds nothing over the authenticated channel (drift detection + KYC deterrence, not tamper-proof). |

Response 200 — **MANDATORY full expectation list, never `{}`, never a delta** (R-08):

```json
{"expected_instances":[{"instance_id":"...","state":"...","ssh_port":20000,"gpu_pci_address":"0000:01:00.0"}]}
```

One entry per non-DESTROYED/non-FAILED instance placed on this host.

The response MAY also carry the optional **`tunnel`** sibling key (WIN-1, same object as the
register response above) — this is the tunnel-parameter refresh channel. R-08 is unchanged:
`expected_instances` remains the mandatory full list, and a response missing it is a protocol
error whether or not `tunnel` is present. Unlike `expected_instances`, an absent `tunnel` is **not**
an error — a control plane predating WIN-1 simply omits it.

## GET /agent/commands?wait=30  (long-poll)

204 = nothing. 200 = `[{"id","type","instance_id","payload"}]`.
Delivery marks the command ACKED and increments `attempts` (ACK-on-fetch).

Command payloads (self-contained; agent never queries other endpoints):

| Type | Payload |
|---|---|
| `CREATE_VM` | `{vm_name, image_version, ssh_public_key, gpu_pci_address, ssh_port, vcpus, ram_mb, disk_gb, data_disk_gb, restore_checkpoint?}` — `vm_name` = instance UUID = idempotency key. NO `hostname` field; agent derives `nh-<first-8-hex-of-vm_name>` (R-09, contract). `data_disk_gb` (0 = off) attaches the renter-LUKS data volume (vdb). `restore_checkpoint` (optional; resume re-place only, Track S #4) is the object-key prefix of the renter-encrypted checkpoints; v1 agent = accept + no-op (zero-knowledge restore is renter-driven in-guest; escrow tier will materialize it). |
| `DELETE_VM` | `{vm_name, ssh_port}` |
| `REBOOT_VM` | `{vm_name}` |

max_attempts: CREATE_VM=3 (R-14), DELETE_VM=5, REBOOT_VM=3.

## POST /agent/commands/:id/result

Request: `{"status":"ok"|"error","error_message":"...?","detail":{...}?}`
Response: `200 {"recorded":true}` ALWAYS; first-result-wins; repeats are no-ops.

CREATE ok detail: `{"vm_ip","mac","host_key_fingerprints":["SHA256:..."]}` —
control plane stores fingerprints on the instance row (R-28).

## Decisions recorded at S1.0 (EXECUTION_CONTEXT)

- `hosts.port_cursor int` stores the R-11 per-host port cursor (audit correction 1).
- D5-V1: hard reboot SHIPS (`POST /v1/instances/:id/reboot`, `REBOOT_VM`); stop/start DEFERRED.
- D7-V1: email+password (argon2id) + mandatory email verification + password-reset identity floor.
- `placement_attempts` increments exactly once per placement, at allocation time; sweeper/requeue
  rows test `>= 3` without double-incrementing (disambiguation of §4.1 side-effect notes; flagged
  to CTO, does not change observable semantics: three full placement attempts).
