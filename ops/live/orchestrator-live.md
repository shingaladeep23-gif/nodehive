# Orchestrator live bring-up (proven 2026-07-14)

The orchestrator engine was run **live end-to-end** on this dev machine using real binaries and
real Linux kernel networking — not a simulation. This records exactly what was proven and how to
reproduce it, and what changes to point it at a real public VPS.

## What ran live (all real, nothing mocked)

- **Control plane**: the real `nodehive-api` binary + Postgres.
- **Gateway**: a privileged Linux container running the real `gatewayd` binary, which enrolled,
  polled the control plane, and **auto-programmed a real WireGuard peer + real nft DNAT** — zero
  manual network config.
- **Host**: a privileged Linux container with a real WireGuard tunnel back to the gateway and an
  `sshd` bound to its WG IP:port (standing in for the guest VM — the only stand-in, and the
  separately hardware-gated piece).
- **Renter**: a third container connecting to the gateway's public IP:port.

### The proof

1. Renter → `gateway_public_ip:20000` → **real nft DNAT** → **real WireGuard (encrypted)** →
   host guest `sshd` → returned `SSH-2.0-OpenSSH_9.7`.
2. A **real full SSH login** (`ssh root@gateway -p 20000`) ran a command in the guest:
   `LOGGED-IN-AS root@… uname=Linux x86_64`.
3. `gatewayd` read the kernel **conntrack** table, reported connect/disconnect, and the renter's
   **live session ledger** (`GET /v1/instances/:id/sessions`) showed the session open (active,
   hashed source, real timestamp) and then closed with **duration_seconds = 10** — exactly the
   time the connection was held.

### Two real bugs this live run caught (would have shipped broken)

- `gatewayd` nft apply used a bare `flush table`, which errors on the first run before the table
  exists → fixed to the idempotent `add table; flush table; <ruleset>` idiom.
- `gatewayd` sampled `ss` (local sockets), but a DNAT gateway **forwards** connections and has no
  local socket for them → switched to the kernel **conntrack** table (`ParseConntrack`, tested).

## Reproduce (needs Docker with a WireGuard+nftables-capable kernel, e.g. WSL2)

Prereqs verified once: `docker run --rm --privileged alpine sh -c 'ip link add w type wireguard'`
and `nft add table inet t` both succeed.

1. Postgres + control plane (bound so containers reach it):
   `NH_DSN=... NH_ADDR=0.0.0.0:8088 nodehive-api` (Linux) or run on the host; containers use
   `http://host.docker.internal:8088`.
2. `docker network create nhnet`.
3. Admin bootstrap → `POST /v1/admin/gateways` (enroll token) and a host (enroll token).
4. **Host container** (privileged, nhnet): `wg genkey`; register via `POST /agent/register` with
   the real pubkey (assigns wg_ip); bring up `wg0` peered to the gateway; run `sshd` on
   `wg_ip:ssh_port`. Set the host ONLINE + a RUNNING instance on that port.
5. **Gateway container** (privileged, nhnet): bring up `wg0` (10.77.0.1/24, listen 51820, ip
   forwarding on); `apk add conntrack-tools nftables wireguard-tools`; run
   `gatewayd -api-url http://host.docker.internal:8088 -enroll-token <GW> -wg-iface wg0`.
6. **Renter**: `nc gateway_nhnet_ip 20000` → SSH banner; check `/v1/instances/:id/sessions`.

## To go PUBLIC (the only remaining step — founder-ops 1B, not code)

Same binaries, real infrastructure: a VPS with a public IP + `gw.nodehive.io` DNS, the gateway's
`wg0` on a public UDP port (51820), `gatewayd` under systemd (`gateway/systemd/gatewayd.service`),
and the control plane deployed (`ops/deploy/`). Multi-gateway sharding (per-gateway disjoint port
ranges) is the one deferred scale item; schema is ready (`gateways.port_range_*`,
`hosts.gateway_id`). Nothing above needs new code — it needs a paid VPS + DNS + accounts.
