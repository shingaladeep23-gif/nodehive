# Instance lifecycle

## States

`REQUESTED → SCHEDULED → PROVISIONING → RUNNING → DELETING → DESTROYED`, plus
`FAILED` for anything that ends badly.

| State | Meaning | What you can do |
|---|---|---|
| `REQUESTED` | Accepted; waiting for capacity. If no host has room within 10 minutes, it flips to `FAILED` (never billed). | Delete |
| `SCHEDULED` | Placed on a host; port and GPU allocated. | Delete (queued) |
| `PROVISIONING` | The host is cloning the image and booting your VM. | Delete (queued) |
| `RUNNING` | SSH-verified up. The command and fingerprints are on the instance page. Usually reached under 5 minutes from create. | SSH, reboot, delete |
| `DELETING` | Teardown in progress on the host. | Wait |
| `DESTROYED` | Gone, disk included. Terminal. | — |
| `FAILED` | Create or delete hit a terminal error; `error_message` says what. Never billed for a failed create. | Delete (clears the row) |

A delete requested while a create or reboot is still in flight is queued and
applied the moment the in-flight operation finishes — it is never lost.

## UNREACHABLE

`UNREACHABLE` is a badge, not a state: the host has stopped heartbeating or
its tunnel handshake is stale, so your RUNNING instance can't be reached right
now. Unreachable hours are credited on your weekly statement. If the host
comes back, the badge clears and your VM is as it was; if its hardware died,
see [Durability](durability.md).

## Reboot

Try `sudo reboot` inside the VM first — it's a clean shutdown.

The **Force reboot** button (or `POST /v1/instances/:id/reboot`) is a hard
reset, like pulling the power: for a hung VM you can't SSH into. The disk
survives (journaled filesystem recovery), unsaved work may not. SSH is
typically back within a few minutes; only one operation can be in flight at a
time, so a second request while one is pending returns `409`.

## Delete

Deleting is immediate and irreversible: the VM is destroyed and its disk
removed with it.

<!-- copy-ok:durability-negation -->
There is no backup, no undo, and no grace period — this is by design and
disclosed before you create. Billing stops at delete.

## No stop/pause

There is no stopped state. One VM owns one whole GPU; a stopped instance
would still block the GPU and cost the same, so we'd be faking a feature.
To stop paying, delete.
