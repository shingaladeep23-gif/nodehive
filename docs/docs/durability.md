# Durability

This page is the canonical statement of what happens to your data. It is
deliberately blunt.

<!-- source: durability-statement design/deliverables/storage.md -->
<!-- copy-ok:locked-durability -->
**Your instance disk is ephemeral scratch space.** It lives as a single copy-on-write file on one consumer NVMe drive inside one prosumer machine. There is no replication, no RAID we control, no snapshots, and no backups — not optional, not hidden, none. If the host's disk dies, your data is permanently gone. If the host loses power, your disk usually survives (we configure crash-consistent caching) but we do not guarantee it. When you delete an instance, we immediately and irreversibly remove its disk; "removed" means unlinked from the host's filesystem, not forensically shredded — consistent with our standing disclosure that a skilled host could inspect a running VM, do not put data on NodeHive you cannot tolerate exposed. Treat every instance like a rented workbench: keep code in git, push checkpoints and artifacts to object storage you control, assume the machine can vanish. Interrupted hours are credited; lost work is not recoverable.
<!-- /source -->

## What each event means for your disk

<!-- copy-ok:durability-negation -->
| Event | Your disk |
|---|---|
| You delete the instance | Destroyed immediately. No undo, no backup. |
| `sudo reboot` in-guest / Force reboot button | Survives (equivalent to a power cycle; journaled fs recovers). |
| Host power/ISP outage | Usually survives; corruption possible; no guarantee. Hours credited. |
| Host hardware failure (disk/GPU/board) | Permanently lost. Hours credited. |
| Host offboarding | 7-day notice by email, then destroyed. |
| NodeHive control-plane outage | Unaffected — your VM keeps running; the SSH path doesn't touch our database. |

## The pattern that works

```console
# code lives in git
$ git push

# checkpoints and artifacts go to storage you control
$ pip install awscli   # or rclone — any S3-compatible bucket
$ aws s3 cp checkpoint-0042.pt s3://your-bucket/run7/
```

Anything on the instance that isn't pushed somewhere you control should be
work you can afford to redo.
