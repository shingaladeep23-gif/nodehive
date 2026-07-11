# Agent auto-update (Linux) — release runbook

The Linux agent (`nodehived`) self-updates from a **signed manifest** (Δ7 / 5.5).
It is OFF unless a host's `agent.yaml` sets both `update_manifest_url` and
`update_pubkey`. The agent polls the manifest hourly, verifies its ed25519
signature against the baked-in public key, downloads the new binary, verifies
its sha256 **and** that it runs and reports the manifest version, then
shadow-swaps the running binary (keeping a `.bak`) and exits so systemd restarts
into it. Any failure leaves the running binary untouched.

## One-time: create the release keypair

```bash
# Generate an ed25519 keypair (any tool; here with a tiny Go helper or openssl).
openssl genpkey -algorithm ed25519 -out nodehive-release.key
openssl pkey -in nodehive-release.key -pubout -outform DER 2>/dev/null | tail -c 32 | base64
#   -> put THIS base64 (32-byte raw ed25519 public key) in each host's
#      agent.yaml as `update_pubkey`. Keep nodehive-release.key OFFLINE.
```

The public key is safe to distribute (it only *verifies*). The private key
signs releases and must never touch a host.

## Per release

1. Build the new `nodehived`, note its version string (the `-ldflags -X
   main.agentVersion=` value, e.g. `v1.4.0`) and sha256:
   ```bash
   GOOS=linux GOARCH=amd64 go build -ldflags "-X main.agentVersion=v1.4.0" -o nodehived ./agent/cmd/nodehived
   sha256sum nodehived   # -> <SHA>
   ```
2. Upload the binary to a stable HTTPS URL (R2/CDN), e.g.
   `https://dl.nodehive.io/agent/v1.4.0/nodehived`.
3. Build the manifest and sign the exact `version\nurl\nsha256` message with the
   release key (the signer must match `selfupdate.SignedMessage`):
   ```
   message = "v1.4.0\nhttps://dl.nodehive.io/agent/v1.4.0/nodehived\n<SHA>"
   sig     = hex( ed25519_sign(release_key, message) )
   manifest.json = {"version":"v1.4.0","url":"...","sha256":"<SHA>","sig":"<hex>"}
   ```
4. Publish `manifest.json` at the URL every host has as `update_manifest_url`.
   Hosts pick it up within the hour, verify, and shadow-swap.

## Safety properties

- **Signed:** a tampered URL/sha/version invalidates the signature → refused.
- **Hash-checked:** a substituted or corrupt binary → refused.
- **Runs-check:** the new binary must execute and print the manifest version
  before it is swapped in (guards a broken build).
- **Rollback:** the previous binary is kept as `<bin>.bak`;
  `selfupdate.Rollback` restores it if a swapped-in binary won't stay up.
- **Staged rollout:** publish to a canary manifest URL for a subset of hosts
  first, then the fleet URL — same mechanism, different `update_manifest_url`.
