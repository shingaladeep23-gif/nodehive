# Orchestrator engine — encrypted renter↔host connectivity + session accounting

Date 2026-07-11. Owner: CTO. Status: increment 1 (control-plane + protocol + sessions, tested)
BUILDING; increment 2 (real Linux gatewayd + multi-gateway sharding) = next. Sits under
UNIFIED_DESIGN; additive — does not change the instance FSM or the `/agent/*` wire.

## 1. The connection, and why it is already end-to-end encrypted

```
renter ── SSH (host-key pinned, R-28) ─────────────────────────────────────┐
        └ over ─ WireGuard (Curve25519) gateway↔host ─┐                     │
gateway VPS :public_port ── nft DNAT ─► host WG-IP:ssh_port ── host DNAT ─► guest:22
```

Two independent encryption layers, neither of which the platform can read:
- **SSH** end-to-end from the renter's client to the guest sshd; the renter verifies the guest
  host key (fingerprint pinned at create, R-28). The gateway and host only forward ciphertext.
- **WireGuard** encrypts the gateway↔host hop (defence in depth on the transit network).

The orchestrator's job is to **stand up and tear down these tunnels automatically** and to
**account every connection** — never to see the plaintext.

## 2. What was missing (the gap this closes)

Today the gateway's WireGuard peer + DNAT rules are added **by hand** (the control plane only
emits a note; `ops/gateway/add-host.sh` is manual). And billing is by instance RUNNING time, not
by actual renter connections. This increment makes the control plane the **orchestrator**: it
computes the gateway's desired network state and records real connect/disconnect sessions.

## 3. Design — pull-based reconcile (scales to thousands)

Same proven pattern as the host agent: **outbound-only, pull-based, generation-gated**. A
gateway runs `gatewayd`, which:
1. `POST /gateway/register` (one-time enroll token) → `gateway_id` + `nh_gw_` token.
2. `GET /gateway/peers` every few seconds → the **desired state**: for every serving host on this
   gateway, its `{wg_pubkey, wg_ip}` peer + the `{public_port → wg_ip:ssh_port}` DNAT rules of
   its active instances, plus a **generation** hash. The gateway re-applies WireGuard + nft
   **only when the generation changes** → O(1) work in steady state, thousands of hosts fine.
3. `POST /gateway/connections` → batched connect/disconnect events sampled from conntrack, keyed
   by public port → recorded as `connection_sessions`.

Why this scales:
- **No push fan-out.** The control plane never pushes to N gateways; each polls. Control-plane
  work per poll is a single indexed query. Horizontally scalable (stateless behind Postgres).
- **Generation gate.** Steady state = "generation unchanged" → the gateway does nothing; the
  response is tiny. Re-apply only on real topology change (host up/down, instance placed/gone).
- **Sharding by gateway.** `hosts.gateway_id` assigns each host to one gateway; each gateway owns
  a public-port space. ~40 hosts/gateway at the frozen 1000-port block ⇒ thousands of hosts =
  tens of gateways. The orchestrator assigns a new host to a gateway with free port capacity.
- **Bounded session writes.** Connect/disconnect events are batched per poll; conntrack sampling
  is O(active connections on this gateway), not global.

## 4. Session accounting (the "hours connected" ledger)

`connection_sessions`: one row per renter TCP connection to an instance's SSH port —
`{instance_id, account_id, gateway_id, src_ip_hash, started_at, ended_at, bytes_in, bytes_out}`.
The gateway is the single ingress, so it is the source of truth for connect/disconnect. Source
IPs are **hashed** (privacy). Renters see their own sessions at
`GET /v1/instances/:id/sessions` (joined/left/duration). This is finer-grained than instance
lifetime — it answers "when did they connect, for how long" exactly.

Billing note: metering stays instance-RUNNING-time based (you pay for the reserved GPU, like every
GPU cloud), independent of connection sessions — a renter is billed whether or not they hold an
SSH session open. Sessions are for **accounting/observability/abuse**, not a second billing base.

## 5. Increment split

- **Increment 1 (this change, tested vs Postgres + a mock gateway):** the `gateways` table,
  `hosts.gateway_id` + `hosts.wg_ip` allocation at register, the `/gateway/*` protocol
  (register/peers/connections/heartbeat), `connection_sessions`, the renter session view, and a
  `mockgatewayd` fixture proving the loop end to end.
- **Increment 2 (Linux, needs a VPS to run):** the real `gatewayd` binary — nft/wg/conntrack
  shim reconcilers — and per-gateway port spaces for true multi-gateway sharding. Same shim
  pattern as the host agent; unit-testable, runnable only on a real gateway host.

## 6. Honest limits (unchanged, stated)

The orchestrator provisions and accounts the tunnels; it never sees SSH plaintext. It cannot
prove what runs inside the guest (that is the §2.1 live-memory ceiling). Multi-gateway sharding
+ per-gateway port spaces (increment 2) are required before a single gateway's ~40-host limit is
hit; increment 1 runs on one gateway and is schema-ready for many.
