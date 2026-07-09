# SSH & fingerprints

## Connecting

Every instance is reached through our gateway on a port dedicated to you:

```console
$ ssh ubuntu@gw.nodehive.io -p <your port>
```

The exact command is printed on your instance page once the instance is
RUNNING. The gateway forwards raw TCP — your SSH session is encrypted
end-to-end between your machine and your VM; the gateway cannot read it.

## Verify the host-key fingerprint (do this)

Your instance page shows the VM's SSH host-key fingerprints
(`SHA256:...`), captured when the VM was created. On first connect, SSH prints
the fingerprint of the key the server presented:

```text
The authenticity of host '[gw.nodehive.io]:20014' can't be established.
ED25519 key fingerprint is SHA256:mVYzT...
```

Compare it against the fingerprint on your instance page. **If they match**,
type `yes` — you now know you're talking to your VM, not something in the
middle. **If they don't match, type no and email <hello@nodehive.io>.** This
check is your protection against interception, and it's why we show it.

## "REMOTE HOST IDENTIFICATION HAS CHANGED"

You'll see this if you delete an instance and a later instance is assigned the
same gateway port — the new VM has a new host key. Expected in that case:
remove the old entry and re-verify the new fingerprint:

```console
$ ssh-keygen -R '[gw.nodehive.io]:20014'
```

If the warning appears for an instance you did **not** recreate, stop and
email <hello@nodehive.io> before typing anything.

## Keepalives for long sessions

The gateway drops idle TCP connections. For long-running sessions (training
runs under `tmux`, editors over SSH), turn on client keepalives — add to
`~/.ssh/config`:

```text
Host gw.nodehive.io
    ServerAliveInterval 60
    ServerAliveCountMax 3
```

Better still, run long jobs inside `tmux` or `screen` so a dropped connection
never kills the job.

## Ports and what's open

- Inbound to your VM: only your SSH port via the gateway. There is no way to
  expose other inbound ports in V1.
- Outbound from your VM: open, except port 25 (mail) — blocked for abuse
  prevention. Egress uses the host's own internet connection, so expect
  consumer-grade IP reputation.
