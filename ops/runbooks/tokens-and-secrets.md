# D18 — Tokens & secrets

Enrollment tokens, agent tokens, re-enroll, and manual password reset. Grounded in the actual
auth surface (control-plane `adminapi.go` / `agentapi.go`).

## Token model

- **Enrollment token** `nh_enroll_…` — minted on `POST /v1/admin/hosts`, **single-use**, **72 h TTL**,
  stored only as a sha256 hash + `enrollment_token_expires_at`. Burned (hash nulled) at successful
  register. Shown to the founder **once** in the create response; deliver out-of-band.
- **Agent token** `nh_host_…` — issued at register, is the host identity (per-host bearer). Stored as
  a sha256 hash. Revoking it nulls the hash → the agent 401s on its next call (R-18 fast halt).

## Procedures

| Task | Action | Result / evidence |
|------|--------|-------------------|
| **Issue enrollment token** (new host) | `POST /v1/admin/hosts {name,instance_type,port_block_start,disk_budget_gb}` | 201 with `enrollment_token` (once); event `host.enrolling`; row ENROLLING, 72 h TTL |
| **Expired enrollment token** (agent gets 401 `enrollment token expired`) | the TTL is enforced at register; re-issue: create a fresh host record (or, if keeping the row, re-mint is a deliberate manual SQL step — flag for product if a re-mint endpoint is wanted) | new token; agent registers → DRAINING |
| **Rejected token** (`401 ENROLLMENT TOKEN REJECTED`) | token is wrong/burned/expired — reissue out-of-band and re-run the installer | register → 200 |
| **Already-registered** (`409 already_registered`) | the host already holds an agent token; **re-enroll is manual** (no self-serve endpoint by design). To re-enroll: revoke the agent token, then issue a new enrollment token and re-run the installer | host returns via DRAINING |
| **Revoke agent token** (compromise / abuse / fast kill) | `POST /v1/admin/hosts/:id/revoke-token` | 200; event `host.token_revoked`; `agent_token_hash` NULL; agent halts. (404 if host already RETIRED) |
| **Re-enroll after lost state dir** | agent logs `IDENTITY LOST — RE-ENROLL REQUIRED` → issue a new enrollment token + re-run installer | new `host.registered`; DRAINING → gate → ONLINE |
| **Manual password reset** (customer) | founder-driven only, after out-of-band identity verification; no self-serve reset endpoint at launch | reset performed; recorded in the ticket |

## Hardening properties (WS-4)

- TTL is **enforced at register**, not merely stored (expired → 401).
- Single-use burn is atomic with the DRAINING flip (same tx, `FOR UPDATE`).
- `/agent/register` is **rate-limited per IP** (enroll-spray guard); a real agent registers once.
- The `host.registered` event echoes the agent's `wg_pubkey` (R-21) for founder compare against the
  gateway peer — verify they match during onboarding.

## Out of scope (deliberate, do not "fix")

- No automated re-enroll endpoint — re-enroll is manual (the 409 guard is a defensive backstop).
- The spent enrollment token is intentionally left in `agent.yaml` (it is already burned server-side).
- Whoever presents a valid enrollment token first wins — an accepted property, not a bug.
