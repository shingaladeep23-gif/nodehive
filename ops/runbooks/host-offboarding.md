# D14 — Host offboarding (retire a curated host)

Graceful removal of a host from the fleet: stop placement → drain → retire → sever the
gateway → confirm halt → audit. Distinct from the **fast abuse-kill** (revoke-token, see
[tokens-and-secrets.md](tokens-and-secrets.md) / [incident-response.md](incident-response.md)).
Port block stays **RESERVED forever** (R-30) — never reassigned.

State machine (R-12): legal host transitions are `ONLINE→DRAINING`, `OFFLINE→DRAINING`,
`DRAINING→{ONLINE,RETIRED}`. RETIRE is only reachable from DRAINING and only with zero active
instances.

| # | Step | Action | Pass / evidence |
|---|------|--------|-----------------|
| 1 | Notice | Record host_id, reason, the 14-day Host-Agreement clock | ticket opened |
| 2 | Stop placement | `PATCH /v1/admin/hosts/:id {"status":"DRAINING"}` | 200; event **`host.draining`**; `GET /v1/admin/hosts` shows DRAINING; scheduler places nothing new on it |
| 3 | Drain instances | Let customer instances expire or delete them; delete any admin-pinned burn-in VMs (`DELETE /v1/instances/:id`) | fleet view `active_instances == 0` (state `NOT IN ('DESTROYED','FAILED')`) |
| 4 | Retire | `PATCH /v1/admin/hosts/:id {"status":"RETIRED"}` | 200; event **`host.retired`**; `agent_token_hash` nulled (agent will 401 next call); all `gpus.status='FAULTY'`. A 409 `has_active_instances` → go back to step 3 |
| 5 | Sever gateway | On the gateway VPS, **repo-first**: commit the wg0.conf + gateway.nft.tmpl removals, then `ops/gateway/remove-host.sh --port-block-start <N> --host-pubkey <key>` | `wg show` no longer lists the peer; `nc -vz <gateway> <block-start>` fails |
| 6 | Confirm halt | Agent's next heartbeat 401s and the process exits (R-18); founder wipes/returns the box | no fresh heartbeat in `GET /v1/admin/hosts` |
| 7 | Audit | The append-only `events` rows (`host.enrolling … host.retired`) are the permanent record; note GPU/IOMMU teardown | `host.retired` present; port block left reserved |

## Notes & gotchas

- **RETIRE nulls the agent token itself** (R-18), so an explicit `revoke-token` is redundant for a
  retired host (and returns 404 on a RETIRED host). Use `revoke-token` only for the *fast* path
  (compromise/abuse) where you cannot wait to drain.
- **`remove-host.sh` is precise**: it deletes only this host's `[Peer]` and DNAT rule (live, by nft
  handle — no table flush), so other hosts keep serving. It is idempotent and safe to re-run.
- **Port block is never recycled** (R-30) — leaving it reserved keeps historical DNAT/credit math
  unambiguous. Do not hand the block to a new host.
- If the host is already OFFLINE when you start, step 2 still applies (`OFFLINE→DRAINING` is legal).
