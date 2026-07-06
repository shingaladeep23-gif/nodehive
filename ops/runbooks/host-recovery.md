# Host recovery (crash / outage / reboot)

What happens when a host reboots or drops off, what self-heals, and the few manual steps.
Companion to [incident-response.md](incident-response.md) and [restore.md](restore.md).

## What the system does on its own

- **Agent restart** (`nodehived.service`, `Restart=always`): on boot the agent loads its identity
  (host_id + agent token) from the state dir. **If identity loads, it does NOT re-register** — it
  resumes heartbeating directly. Running VMs survive via libvirt autostart + the local journal.
- **Image re-verification**: the agent re-runs image sync at startup (the in-memory OK set is lost on
  restart), so `images_ok` re-populates before any CREATE precondition is checked.
- **Reconciler** (5-min cycle): compares libvirt reality vs the heartbeat's `expected_instances` and
  corrects drift, protected by the **R1 mass-orphan cap** (≤1 orphan-clean/pass; otherwise it emits
  `mass-orphan-blocked` drift and deletes nothing — see [restore.md](restore.md)).
- **Control plane during the gap**: the sweeper flips the host `ONLINE→OFFLINE` after 60 s of
  silence (event `host.offline`) and requeues only **un-ACKED** CREATE_VMs. The alerter emails the
  founder after OFFLINE > 5 min (`host.offline_alert`). R2 cleanup: instances stuck PROVISIONING
  > 30 min → FAILED `host_lost_mid_provision`; DELETING > 24 h → FAILED `host_lost_during_delete`
  (GPU → FAULTY).
- **Auto-return to ONLINE**: when the agent's heartbeat resumes, the control plane flips
  `OFFLINE→ONLINE` automatically and emits `host.online`. **No founder action is needed** for a host
  that was ONLINE before the outage.

## Manual procedure

| # | Situation | Action | Pass / evidence |
|---|-----------|--------|-----------------|
| 1 | Host rebooted, agent resumed | none — confirm `systemctl status nodehived` active; journal shows heartbeat resume | host flips back to ONLINE; fresh heartbeat; `wg show` handshake < 300 s |
| 2 | Host was **DRAINING** before the outage | it stays DRAINING (only ONLINE→OFFLINE auto-flips back). Re-run the go-live smoke, then `PATCH {"status":"ONLINE"}` | status ONLINE |
| 3 | **State dir lost** (disk wipe/reimage): agent logs `IDENTITY LOST — RE-ENROLL REQUIRED` and exits | reissue an enrollment token + re-run the installer ([tokens-and-secrets.md](tokens-and-secrets.md)); host returns as DRAINING (R-12), then onboard-gate → ONLINE | new `host.registered`; DRAINING → gate → ONLINE |
| 4 | Instances stuck PROVISIONING/DELETING after the host returns | the R2 sweeper already FAILED them at the 30-min/24-h marks; delete the FAILED rows | `state='FAILED'` then DESTROYED; GPU back to AVAILABLE/handled |
| 5 | `images_ok` empty / CREATE preconditions failing | wait one image-sync tick or restart `nodehived`; check disk + the image URL/sha in `agent.yaml` | `images_ok` populated in the heartbeat |

## Do NOT

- Do **not** mass-delete VMs to "clean up" a flapping host — that is exactly what the R1 cap guards
  against; a stale/empty expectation must never trigger bulk deletion.
- Do **not** PATCH `OFFLINE→ONLINE` directly (illegal transition); recovery is automatic via
  heartbeat, or via `OFFLINE→DRAINING→ONLINE` for a deliberately drained host.
