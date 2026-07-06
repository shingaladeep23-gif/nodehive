# D12 — Incident response

Severity ladder + first-15-minutes per incident class. Pair with [host-recovery.md](host-recovery.md),
[restore.md](restore.md), [tokens-and-secrets.md](tokens-and-secrets.md). Customer comms wording is
PM-approved before sending.

## Severity

- **SEV1** — fleet-wide outage or data-loss risk: gateway down, control-plane DB lost/corrupt, API down.
- **SEV2** — single host or single instance impaired; customers on other hosts unaffected.
- **SEV3** — cosmetic / no customer impact (a stuck metric, a noisy alert).

## First 15 minutes by class

| Class | Signal | First actions | Escalate to |
|-------|--------|---------------|-------------|
| **Gateway down** | gwping dead-man fires; no customer SSH fleet-wide; tunnels stale | rebuild the VPS from `ops/gateway/provision-gateway.sh` (<30 min, idempotent) then re-add every peer (`add-host.sh` per host, repo state is the source of truth) | SEV1 |
| **Control-plane DB lost** | API 5xx; healthz fails | STOP the API; follow [restore.md](restore.md) **in order** (restore → journal replay → verify gate → start). Do not let agents reconcile against an empty DB | SEV1 |
| **Host offline** | `host.offline` then `host.offline_alert` (>5 min) | do **nothing destructive** — VMs keep running, `host_reachable:false` is honest. Follow [host-recovery.md](host-recovery.md). R2 auto-FAILs stuck PROVISIONING/DELETING | SEV2 |
| **Tunnel down, heartbeats fine** | `host.tunnel_down` (control fresh, WG handshake stale, R-17) | diagnose WG on the host/gateway (`wg show` handshake age); customers can't SSH though the host looks "up" — this is a credited outage window | SEV2 |
| **SSH broken, VMs running** | customers report SSH hangs; instances RUNNING | check MTU/MSS clamp on the gateway DNAT path; do not evict VMs | SEV2 |
| **Stuck / FAILED delete** | instance won't leave DELETING; GPU not freed | let R2 (24 h) FAIL it, or investigate the agent; the GPU is quarantined `FAULTY` until cleared | SEV2 |
| **Disk watermark** | `host.disk_low` (warn/critical) or `disk_emergency` every cycle | stop placement (`DRAINING`); a guest hitting ENOSPC pauses (error_policy=enospace) — free space then `virsh resume` | SEV2 |
| **Abuse / compromised host** | report / anomalous egress | **fast kill**: `POST /v1/admin/hosts/:id/revoke-token` (immediate 401-halt regardless of active instances) + sever gateway peer (`remove-host.sh`); 30-day `conn.log` on the gateway is the attribution source | SEV1/2 |

## Standing rules

- **Never auto-evict VMs** because a host looks unreachable — heartbeat-fresh ≠ tunnel-up, and the
  reconciler's R1 cap exists precisely to prevent bulk deletion on a stale view.
- **Status stays ONLINE on a tunnel-only failure** — the correct signal is the alerter's
  `host.tunnel_down` event (credit window), not a status flip.
- The append-only `events` table is the incident timeline; cite event rows in the postmortem.
