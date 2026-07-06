# NodeHive gateway (T22, §2.5/§5.3)

Cheap public-IP VPS (Hetzner CX22). WireGuard hub + static nft DNAT blocks. **No runtime
agent, no control-plane calls** — config is static, founder-edited at host onboarding only,
repo-first. Rebuildable < 30 min from this dir (the V1 "HA" story).

## Files
- `provision-gateway.sh` — one-shot provisioner (run as root on a fresh Ubuntu 24.04 VPS).
- `gateway.nft.tmpl` — static ruleset (§5.3); `__PUB_IF__` substituted at provision.
- `wg0.conf.tmpl` — WG hub interface (`__FROM_OFFLINE_KEYSTORE__` private-key placeholder, R-38).
- `add-host.sh` — append one host's WG `[Peer]` + ranged DNAT (repo-first onboarding, §3.4 step 6).
- `systemd/` — dead-man ping timer + 30-day conn-log retention timer.

## Bring-up
```
# on the VPS, as root, with the repo present:
NODEHIVE_GWPING_URL=https://hc-ping.com/<uuid> bash provision-gateway.sh
# record the printed WG public key (hosts use it as their peer).
```

## Add a host (repo-first)
1. Run `add-host.sh --port-block-start 20000 --host-pubkey <host wg pubkey>` (commits the peer +
   DNAT to the on-box config; also commit the same edits to this repo dir).
2. Host WG IP derives from the block: `10.77.0.(9 + (port_block_start-20000)/1000 + 1)` (§5.1).
3. Smoke: from the host `wg show` shows a handshake; `nc -vz <gateway> <first block port>`
   increments the host's nft counter.

## Secrets (R-38)
The gateway WG private key stays `__FROM_OFFLINE_KEYSTORE__` in git; the raw key lives only on-box
(`/etc/wireguard/wg0.key`, 0600) and in the founder offline keystore. Monthly drift diff:
`diff <(sed 's/PrivateKey.*/PrivateKey = __FROM_OFFLINE_KEYSTORE__/' /etc/wireguard/wg0.conf) wg0.conf.tmpl`.

## Validation (B3-independent)
- `nft -c -f` of the rendered ruleset (provision does this).
- Two-WSL2-distro WireGuard + DNAT + SSH-through-gateway e2e (host distro ↔ gateway distro).
- Lockout guard: provision seeds `admin_allowlist` with `$SSH_CLIENT`; verify before logout.
