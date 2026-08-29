# Approving an agent build

NodeHive refuses attestation for any agent build that is not on the approved
list. This is deliberate (founder ruling, 2026-08-26): a host used to be able to
claim it was secure just by saying so, and the list was skipped entirely while
it was empty. It now **fails closed** — unknown build, no trust.

The practical consequence: **shipping a new agent build is now a deliberate act.
Someone has to approve it.** This page is how.

You do not need to read any Go, and you do not need psql.

---

## The short version

A host running an unapproved build tells you its hash. You approve the hash.
That's it — the next heartbeat (within ~15 seconds) clears.

```bash
# 1. See what is waiting for approval
curl -s https://api.nodehive.io/v1/admin/approved-agents \
     -b cookies.txt | jq .pending_approval

# 2. Approve a hash from that list
curl -s -X POST https://api.nodehive.io/v1/admin/approved-agents \
     -b cookies.txt -H 'Content-Type: application/json' \
     -d '{"sha256":"<the hash>","agent_version":"v1.4.0","note":"release v1.4.0, signed off by <you>"}'
```

You must be signed in to the dashboard as an admin. These endpoints reject API
keys on purpose — approving a build is not something a leaked key should do.

---

## Why there is no chicken-and-egg problem

The obvious worry: if nothing is approved, and nothing can run unapproved, how
does the *first* build ever get in?

**Because a refused host still reports its hash.** Refusal is not silence. A
host running an unapproved build:

- still enrols, still heartbeats, still runs ordinary (non-`trusted`) instances;
- records its hash on the host row, so it appears under `pending_approval`;
- is **not** quarantined and its payouts are **not** held — an unapproved build
  is paperwork, not misconduct (a host with its *firewall* off is a different
  matter and does get quarantined);
- loses only `trusted`-tier eligibility until you approve it.

So the flow is always: install → it appears in the pending list with its hash →
you approve it → done. The system tells you the answer.

---

## What each field means

| Field | Meaning |
|---|---|
| `sha256` | The agent binary's hash, exactly as the agent reported it. 64 lowercase hex characters. Copy it from `pending_approval`; do not type it by hand. |
| `agent_version` | Human label, e.g. `v1.4.0`. Optional but strongly recommended — it is what makes the list readable in six months. |
| `note` | Why this build is trusted, and who says so. Optional. This is your audit trail; a note like `"release v1.4.0, built from tag v1.4.0, signed off by Deep"` is worth writing. |

Approving the same hash twice is safe — it updates the note rather than erroring.

---

## Removing a build

If a release turns out to be bad, or you see a hash you do not recognise:

```bash
curl -s -X DELETE https://api.nodehive.io/v1/admin/approved-agents/<sha256> -b cookies.txt
```

Hosts running it lose attestation at their next heartbeat, which means they stop
receiving `trusted` placements. They keep running what they already have.

---

## ⚠️ One-time: the builds grandfathered at cutover

**This section is a decision record. Do not delete it until the list below is
empty.**

Migration `0017` copied every agent hash **already running in the fleet** into
the approved list, marked:

> `grandfathered at fail-closed cutover (migration 0017) — REVIEW: not independently verified`

**Why this exists.** Switching to fail-closed against an empty list would have
marked every honest host as failing attestation at its next heartbeat. That is
not just "hosts can't come online": the alerter turns a failed attestation into
a quarantine *and a payout hold*, cleared only by manual SQL, per host. Without
this seed, deploy day would have frozen the earnings of every honest host in the
fleet.

**What was decided, and by whom.** On 2026-08-26 the founder was shown this
trade-off explicitly and chose to keep the seed — accepting a one-time
grandfathering rather than a fleet-wide freeze.

**What that means now.** The seeded hashes were **never verified by anyone**.
They are trusted for exactly one reason: they were already inside the fleet when
the door closed. A row still carrying the `grandfathered` note is a build no
human has checked. This was accepted as a temporary state with a known expiry,
so please clear it:

```bash
curl -s https://api.nodehive.io/v1/admin/approved-agents -b cookies.txt \
  | jq '.approved[] | select(.note | test("grandfathered"))'
```

For each one, either confirm it matches a build you recognise (and update the
note), or delete it. On a fleet with no hosts at cutover this list is empty and
there is nothing to do.

---

## Where the hash comes from

The agent reports its own binary hash as `agent_sha256` in its heartbeat. Note
what that does and does not prove: it identifies **which build** a host claims
to run, so an unrecognised or tampered binary cannot quietly claim trust. It is
not a remote-attestation root of trust, and a sufficiently determined host
operator with physical access to their own machine can still lie to us about
what they are running. That ceiling is the honest one and it is stated in
`design/` — this mechanism raises the bar, it does not eliminate the problem.
