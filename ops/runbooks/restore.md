# D17 — Control-plane DB restore runbook (ORDER IS LOAD-BEARING)

The hazard: agents reconcile against the heartbeat's `expected_instances`. A restored-but-stale
DB + a live API makes every instance created after the dump look like an **orphan**, and the
agent reconciler would run the full DELETE body on a paying customer's VM. The R1 cap (≤1
orphan-clean/pass, then `mass-orphan-blocked` + founder ack) is the technical backstop — **not**
the plan. The plan is this order. RPO 1 h / RTO 1 h.

## Steps (do them in order; do NOT skip step 4's gate)

1. **Restore the DB. DO NOT start nodehive-api.**
   - Provision Postgres 16. Fetch the newest `*.age` from `r2:nodehive-backups/pg/hourly/`.
   - Decrypt with the **offline** age private key (keystore / printed copy — never on the VPS):
     `age -d -i <offline.key> backup.age > nodehive.dump`
   - `pg_restore -d nodehive nodehive.dump`
   - Keep `nodehive-api` **stopped/masked** (`systemctl mask nodehive-api`).

2. **Measure the loss window.** `SELECT max(occurred_at) FROM events;` vs now() = the window of
   activity the dump is missing.

3. **Journal-replay the window** (R-35; full CREATE payloads, 90-day, published format). For each
   host over break-glass SSH/WG:
   - `virsh list --all --name` (what actually exists on the host).
   - Read `/var/lib/nodehive/journal/<command_id>.json` entries newer than the dump timestamp.
   - For each journaled CREATE `ok` not in the restored DB: insert the instance RUNNING
     (host/gpu/port/ssh_key/image_version from the `received` payload; account mapped by SSH-key
     fingerprint — manual at this scale). For journaled DELETE: mark DESTROYED. Fix `gpus.status`.
     Mark interrupted commands FAILED.

4. **VERIFY (hard gate).** For EVERY host: the journal-derived live set == the restored
   non-terminal instance set. Any mismatch → back to step 3. Only when they match exactly:

5. **Start the API.** `systemctl unmask --now nodehive-api`.

6. **Watch the first reconcile.** Expect **zero** `orphan-cleaned` drift. Any orphan-clean of an
   unknown id → **STOP the API immediately**, return to step 3. A `mass-orphan-blocked` drift
   means the R1 cap caught a discrepancy — investigate before founder-acking.

7. **Unreconstructible state** (e.g. an account created inside the loss window with no journal
   trace): email affected customers, credit hours, full honesty per the disclosure posture.

## Drills (the only proof this works)
- Monthly: 30-min scratch restore (Docker Postgres) following steps 1–2.
- Quarterly: journal-replay game-day with a deliberately stale restore + an R1 trip (T39 CP-8).
