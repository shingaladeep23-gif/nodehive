# Encrypted data volume (`nodehive-datavol`)

Every NodeHive instance that ships with a **data volume** gives you a second disk
(`/dev/vdb`) that **you** encrypt with a passphrase only you know. NodeHive — the
host machine you rented *and* our platform — never sees that passphrase and stores
only ciphertext on disk.

## Why this exists

You are renting a GPU inside a VM on **someone else's physical machine**. We isolate
that VM strongly, but honesty first: the machine's owner has physical control. The
encrypted data volume closes the most realistic risk — **someone powering the machine
off later and reading your disk** — because without your passphrase the disk is
unreadable ciphertext.

What it does **not** do: while your job is actively running, its data is in memory
(RAM/VRAM). Consumer GPUs have no memory encryption, so a determined host with
physical access could in principle read *live* memory. For workloads where that is
unacceptable, use the **Trusted tier** (verified, attested hosts). See
`design/execution/marketplace-security-resilience.md` §2.1.

## Usage

```bash
sudo nodehive-datavol init     # first time: encrypt + format + mount at /data
sudo nodehive-datavol open     # after a reboot/resume: unlock + mount
sudo nodehive-datavol close    # unmount + lock
sudo nodehive-datavol status   # show state
```

- Put your work under **`/data`** — that is the encrypted volume.
- The passphrase is read **hidden from your terminal** (or piped on stdin). It is
  never taken from a command-line argument or environment variable, so it can't leak
  into shell history, the process list, or logs.
- **Under the hood:** LUKS2 with the memory-hard argon2id KDF.

## Important

- **If you lose the passphrase, the data is gone** — no one, including NodeHive, can
  recover it. That is the guarantee, not a limitation.
- After a reboot or a **resume on a new host**, the volume comes back locked. Run
  `open` and supply your passphrase again. (Seamless unattended resume, where the
  platform holds an escrowed key for you, is a future opt-in — see the design doc
  §8-Q1.)
- For batch jobs that must survive host loss, write checkpoints to `/data` so they are
  captured by the (encrypted) snapshot shuttle.
