# Quickstart — zero to SSH

Usually under 5 minutes once your email is verified. No card required.

## 1. Sign up and verify your email

Create an account at [api.nodehive.io/signup](https://api.nodehive.io/signup)
with an email and password, then click the verification link we send you.
You can't add keys or create instances until the email is verified.

## 2. Add an SSH key

If you don't have one:

```console
$ ssh-keygen -t ed25519
```

Paste the contents of `~/.ssh/id_ed25519.pub` (one line, starts with
`ssh-ed25519`) into **SSH keys → Add a key** on the dashboard. Password login
does not exist on NodeHive instances — the key is the only door.

## 3. Create an instance

One class at launch:

| Type | GPU | Shape |
|---|---|---|
| `rtx4090.1x` | NVIDIA RTX 4090, 24 GB VRAM | 28 vCPU / 48 GB RAM / 500 GB NVMe |

Pick a name, pick your key, read the host-visibility disclosure, and check the
box — it's required, and we mean it. Live availability is shown on the create
form; if the class is sold out, email <hello@nodehive.io> for the waitlist.

## 4. SSH in

Watch the instance page: `REQUESTED → SCHEDULED → PROVISIONING → RUNNING`,
usually under 5 minutes. When it's RUNNING, copy the SSH command shown:

```console
$ ssh ubuntu@gw.nodehive.io -p <your port>
```

On first connect, **verify the host-key fingerprint** against the one printed
on your instance page — see [SSH & fingerprints](ssh.md). Then:

```console
ubuntu@nh-3f2a91c4:~$ nvidia-smi
```

The whole GPU is yours: `sudo` is passwordless, `apt` and `pip` work normally,
outbound internet is open (except port 25).

## Before you put real work on it

<!-- copy-ok:durability-negation -->
Your instance disk is ephemeral scratch space — no backups, no snapshots.
Keep code in git and push artifacts to storage you control.
Read [Durability](durability.md) before you depend on anything.
