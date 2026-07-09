# Encrypted checkpoint shuttle (`nodehive-checkpoint`)

Ships a tar of your checkpoint directory, **encrypted on this VM with your age
public key**, to durable storage on a cadence. Only ciphertext ever leaves the
guest; only you hold the decryption identity. If your host drops, a resumed VM
restores from the **last shipped checkpoint** — work since that checkpoint is
not recoverable. The cadence *is* the exposure window.

## Why this exists

Consumer hosts can go away — power, network, the owner's choice. NodeHive's
resume orchestration re-places your instance on a compatible host, but it can
only restore data that left the original machine beforehand. This tool is that
shuttle, built so that neither the host nor the NodeHive platform can read what
it ships (see `design/execution/marketplace-security-resilience.md` §4).

## Setup (once per instance)

```bash
# On YOUR machine (never on the VM): generate an age keypair, keep key.txt safe.
age-keygen -o key.txt        # prints: Public key: age1...

# On the VM:
sudo nodehive-datavol init          # or `open` — config lives on /data
nodehive-checkpoint init            # writes /data/.nodehive/checkpoint.conf
echo 'age1...' >> /data/.nodehive/recipients
# Edit /data/.nodehive/checkpoint.conf: set REMOTE (any rclone target, e.g.
# Cloudflare R2 via its S3 API). No REMOTE = local spool only, which does NOT
# survive host loss.
sudo nodehive-checkpoint enable 30  # every 30 min (default; tune it)
```

Point your job's checkpoint output at **`/data/checkpoint`** (batch training
frameworks already write periodic checkpoints — this is that convention).

## After a resume

```bash
sudo nodehive-datavol init            # fresh volume on the new host
nodehive-checkpoint init              # re-create config + recipients + REMOTE
scp key.txt ubuntu@gw.nodehive.io:... # bring your identity over your SSH session
NH_AGE_IDENTITY=./key.txt nodehive-checkpoint restore   # latest, or name one
```

## Commands

```bash
nodehive-checkpoint save            # encrypt + ship one checkpoint now
nodehive-checkpoint restore [name]  # fetch + decrypt (default: latest)
nodehive-checkpoint list            # local + remote checkpoints
sudo nodehive-checkpoint enable [m] # periodic save via systemd timer
sudo nodehive-checkpoint disable
nodehive-checkpoint status
```

## Honest limits

- **Batch-only.** A live SSH session cannot be teleported; resume is a restart
  from your last checkpoint, not a live migration.
- **Retention is keep-last-K** (default 8), pruned by this tool on both sides —
  timestamped names, no reliance on bucket versioning (R2 has none).
- **Bandwidth costs are real** on home uplinks: checkpoints are GB-scale.
  Shorter cadence = smaller loss window = more upload. You choose.
- If you lose your age identity, shipped checkpoints are unrecoverable by
  anyone, including NodeHive. That is the guarantee, not a limitation.
