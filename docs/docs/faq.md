# FAQ & troubleshooting

## My instance has been PROVISIONING for a while

RUNNING usually lands under 5 minutes from create. The state flips only after
we've verified SSH actually answers, so a slow host image clone shows as a
longer PROVISIONING. If a create can't finish, the instance goes `FAILED` with
an `error_message` — failed creates are never billed. If it's been more than
10 minutes with no state change, email <hello@nodehive.io>.

## SSH says connection refused / times out

1. Check the instance page — is it RUNNING, and is there an UNREACHABLE badge?
   UNREACHABLE means the host is down; hours are credited on your weekly
   statement, and there's nothing to do but wait or delete.
2. Confirm the port: the command on the instance page is exact.
3. If the VM is hung (RUNNING, host reachable, SSH dead): try
   **Force reboot** on the instance page.

## SSH warns the host identification changed

Read [SSH & fingerprints](ssh.md#remote-host-identification-has-changed) —
expected if a new instance reuses a port you'd used before; suspicious
otherwise. When in doubt, don't connect; email <hello@nodehive.io>.

## Can I get my data back after deleting?

<!-- copy-ok:durability-negation -->
No. Delete destroys the disk; there are no backups or snapshots of instance
disks, ever. [Durability](durability.md) explains exactly what we do and
don't hold.

## Can I run Docker / CUDA / my own kernel modules?

It's a real VM: Docker works (install `nvidia-container-toolkit`), CUDA works
(driver is pre-installed; bring your own toolkit version via `pip` or `apt`),
and you have root, so kernel modules are your call. There's no agent inside
your VM and no NodeHive software watching it.

## Why can't I expose a web port?

V1 forwards only your SSH port. Tunnel anything else over SSH
(`ssh -L 8888:localhost:8888 …`) or push results out to storage you control.

## What are the limits?

- 1 instance per new account (email <hello@nodehive.io> to raise it after a
  quick chat).
- 5 SSH keys per account.
- Outbound port 25 is blocked. Everything else outbound is open.

<!-- copy-ok:sla-negation -->
## Is there an SLA?

<!-- copy-ok:sla-negation -->
No SLA. The honest deal is on the [pricing page](https://nodehive.io/pricing/):
hosts are real people's machines; interruptions can happen; interrupted hours
are credited on your weekly statement; lost work is yours to prevent (git +
object storage).
