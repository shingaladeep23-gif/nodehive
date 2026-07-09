# Locked-copy registry of record (R-26 — Docs Lead owns arbitration)

Each locked block is recorded once, with its design-source citation. Every
public surface that carries a block embeds it wrapped in
`<!-- source: <block-id> <design-file> -->` … `<!-- /source -->`;
`check-verbatim.py` normalizes (tags/bold stripped, whitespace collapsed) and
fails CI on any drift between a surface and this registry. Editing a block
here without a PM ruling is itself the bug the machinery exists to catch.

## trust-box
Source: design/deliverables/security.md — "Real copy — landing page trust box (ship-ready)".
Required on: site `/` and `/pricing` (launch checklist #5).

```
**Honest by design.** Your instance runs on a real person's machine — curated, identity-verified, and known to us, but not a datacenter. A skilled host could inspect a running VM, so don't put data on it that you couldn't tolerate exposed. Disks aren't encrypted at rest and aren't forensically wiped on delete. GPU memory may carry residue between renters. Your traffic exits through the host's own internet connection. We log connection metadata at our gateway for 30 days for abuse handling — never your session contents, which are encrypted end-to-end between you and your VM. If a vendor tells you their distributed cloud is as private as AWS, they're lying. We won't.
```

## interruption-semantics
Source: design/deliverables/landing-page.md — PM interruption-semantics block (LOCKED).
Required on: site `/pricing` (launch checklist #3).

```
**What "Standard tier" means.** Your instance runs on a curated, identity-verified third-party machine — not a datacenter. A skilled host could inspect a running VM; do not run data you cannot tolerate exposed. Hosts commit to 24 hours' notice before planned maintenance; we email you and you should save your work. Unplanned interruptions (power, ISP, hardware) can and will occasionally happen — interrupted hours are credited, lost work is not recoverable. Instance disks have no backups and no durability guarantee. Treat every instance as ephemeral: keep code in git, push artifacts to object storage you control.
```

## durability-statement
Source: design/deliverables/storage.md — canonical customer durability statement.
Required on: docs `/durability`.

```
**Your instance disk is ephemeral scratch space.** It lives as a single copy-on-write file on one consumer NVMe drive inside one prosumer machine. There is no replication, no RAID we control, no snapshots, and no backups — not optional, not hidden, none. If the host's disk dies, your data is permanently gone. If the host loses power, your disk usually survives (we configure crash-consistent caching) but we do not guarantee it. When you delete an instance, we immediately and irreversibly remove its disk; "removed" means unlinked from the host's filesystem, not forensically shredded — consistent with our standing disclosure that a skilled host could inspect a running VM, do not put data on NodeHive you cannot tolerate exposed. Treat every instance like a rented workbench: keep code in git, push checkpoints and artifacts to object storage you control, assume the machine can vanish. Interrupted hours are credited; lost work is not recoverable.
```
