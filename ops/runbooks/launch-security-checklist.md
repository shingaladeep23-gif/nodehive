# D19 — Launch security checklist

Pre-launch gate for the non-GPU platform. Every row is a control that exists in code/config, with
how to verify it. **LIVE** = enforced by shipped code; **config** = real artifact that takes effect
once applied on the production host; **gated** = B3/TE-2 (GPU) — out of non-GPU launch scope.
Sign off each `[ ]` before opening to real customer hosts.

## 1. Host hardening (H-rules)

- [ ] **H1 clean IOMMU group, no ACS override** — installer aborts if GPU+audio aren't alone in their group; preflight re-checks. *Verify:* `ls /sys/kernel/iommu_groups/<g>/devices/` = the two functions; no `pcie_acs_override` in cmdline. (`install-host.sh`, `preflight.go`) — LIVE *(gated for GPU hosts)*
- [ ] **H1b vfio-pci bind** — both functions bound to `vfio-pci` or install aborts; preflight re-asserts. *Verify:* `readlink /sys/bus/pci/devices/<dev>/driver` ends `vfio-pci`. — LIVE *(GPU hosts)*
- [ ] **H3 minimal virtual hardware** — `<video model='none'>`, no USB/VGA/balloon, virtio+SATA only. *Verify:* render a domain, no `<video>` other than none. (`domain.xml.tmpl`, `render_test.go`) — LIVE
- [ ] **H4 guests reach no host service but DHCP/DNS** — `inet nodehive_base` input chain drops all virbr0 except 67/53/established. *Verify:* from a guest `nc 192.168.122.1 22` times out; host→guest probe works. (`base.nft`, `basenft_test.go`) — LIVE
- [ ] **H5 guest egress = internet only** — forward chain drops tcp/25, wg0 pivot, RFC1918/link-local NEW. *Verify:* from guest `nc 10.77.0.1 22` fails, `nc <smtp> 25` fails, `curl https://` works. (`base.nft`) — LIVE
- [ ] **H6 VM↔VM blocked** — libvirt default net `<port isolated='yes'/>`; installer applies, preflight asserts. *Verify:* `virsh net-dumpxml default | grep "port isolated='yes'"`; peer-VM ping fails. — LIVE
- [ ] **H8 SSH key is the only guest-influenced string** — regex at API **and** agent rejects multiline / private-key paste. *Verify:* unit corpus; feed `PRIVATE KEY` → rejected both layers. (`domain.go`, `render.go`) — LIVE
- [ ] **memlock + disk headroom** — `<memoryBacking><locked/>`; scheduler rejects placement below the disk clause (R-15). — LIVE

## 2. Network isolation (two nft tables)

- [ ] **`inet nodehive_base` loaded** (installer-owned, static H4/H5/H6 + R-21 wg0 drop, forward at `filter-2`). *Verify:* `nft list table inet nodehive_base`. — LIVE
- [ ] **virbr0 established/related accept precedes the H4 drop** (host-probe reply path, doesn't weaken H4). *Verify:* `go test ./agent/installer/` (TestBaseNFTInputAllowsEstablishedReplies / PreservesH4). — LIVE
- [ ] **`inet nodehive` (agent)** — per-VM DNAT + forward accept at `filter-1`, MSS clamp, atomic `nft -f -` rebuild, no disk persistence; PORT_CONFLICT guard. — LIVE
- [ ] **dual-table audit (F-HA-2)** — 5-min audit asserts `nodehive_base` still loaded (flushed isolation must not fail silent). — LIVE

## 3. Control-plane security

- [ ] **TLS + HSTS** at Caddy (auto cert, HSTS, Server header stripped, :80→:443). *Verify:* `curl -sI https://api…` shows HSTS. (`ops/deploy/Caddyfile`) — config
- [ ] **Auth rate limit 10/min/IP** on `/v1/auth/*` → 429. *Verify:* 11 rapid logins. (`httpx`, `server.go`) — LIVE
- [ ] **Enrollment rate limit 20/min/IP** on `/agent/register` → 429 (WS-4). *Verify:* `TestEnrollRegisterRateLimited`. — LIVE
- [ ] **Password hashing argon2id** (64 MB, t=3, p=1, 16-B salt, constant-time), min length 10. *Verify:* stored hash begins `$argon2id$v=19$m=65536,t=3,p=1$`. (`auth.go`) — LIVE
- [ ] **Session cookies** HttpOnly + Secure(prod) + SameSite=Lax, server-side revoke on logout. *Verify:* inspect Set-Cookie; `NH_COOKIE_SECURE=true` in prod. — LIVE *(Secure is config)*
- [ ] **API key prefix + no key→key escalation** — `nh_live_`; creating a key needs a session (bearer → 403). *Verify:* POST /v1/api-keys with bearer → 403. — LIVE
- [ ] **Admin only via SQL flip** — `is_admin` from DB; no self-promote endpoint; `requireAdmin` → 403. — LIVE
- [ ] **Email-verification gate** before first SSH key + instance create (403 `email_unverified`). — LIVE
- [ ] **Log hygiene** — Authorization never logged, `?token=` redacted; panics → generic 500. (`httpx.go`) — LIVE

## 4. Token & secret hygiene

- [ ] **Enrollment token**: sha256 at rest, 72 h TTL **enforced**, single-use burn in a `FOR UPDATE` tx, 409 on already-registered (WS-4). *Verify:* `qa/e2e` enroll tests. — LIVE
- [ ] **Agent token**: sha256 at rest, R-18 fast revoke nulls the hash → agent 401-halts. *Verify:* revoke → next heartbeat 401. — LIVE
- [ ] **Out-of-band delivery** — enrollment token returned once in 201; never re-readable; WG pubkey printed + R-21 event compare. — LIVE
- [ ] **Backup encryption** — pg_dump → integrity gate → age-encrypt to founder PUBLIC key (private key never on the VPS) → R2 → shred plaintext. *Verify:* only `.age` at rest. (`ops/backup/backup.sh`) — config
- [ ] **No secrets in repo** — CI greps for token prefixes / AWS keys / private keys. *Verify:* add a fake token → PR job fails. (`ops/ci/check-secrets.sh`, `.github/workflows/pr.yml`) — LIVE
- [ ] **Append-only events** — `REVOKE UPDATE, DELETE ON events` (R-30). *Verify:* as the runtime role, `UPDATE events` → permission denied. — LIVE *(effective once the runtime-role migration is applied)*

## 5. Gateway

- [ ] **WG hub, input policy drop** — only lo/established/ICMP/WG/allowlisted-SSH/customer-ports. — config
- [ ] **Static DNAT only + host→host blocked** (`iif wg ct state new drop`); repo-first `add-host.sh`/`remove-host.sh`. — config
- [ ] **Admin SSH allowlist** (tcp/22 from founder IP only). — config
- [ ] **30-day conn.log retention** (abuse attribution) + **dead-man ping** + **MSS clamp**. — config

## 6. Guest isolation

- [ ] **clean-traffic nwfilter (R-23)** anti-spoof + agent `domifaddr` mismatch reject. *Verify:* spoofed IP → probe `domifaddr mismatch`. — LIVE
- [ ] **whole-GPU passthrough**, both functions `managed='no'` on one multifunction slot; refuses GPU without audio. — LIVE *(vBIOS rom-file path B3-gated)*
- [ ] **OVMF secure-boot off + per-VM NVRAM + video none + error_policy='enospace'**. *Verify:* render. — LIVE

## Known gaps (tracked — address before real multi-tenant hosts)

These are design-mandated but **not yet enforced in code**. Tracked, off the current critical path:

- [ ] **H2 AppArmor/sVirt + seccomp confinement of qemu** — no preflight assertion of `aa-status` / `security_driver != none` (relies on Ubuntu defaults). → **task #9**
- [ ] **H9 host unattended-upgrades** — not enabled by the installer. → **task #10**
- [ ] **H7 explicit host core/RAM reservation** — memlock + disk headroom enforced; the core/RAM reserve is not gated. → **task #11**

## Config-applied confirmations (production hosts)

Areas 3/4/5 marked **config** are repo-mirrored but only active once applied. Before launch confirm each
was run on the live boxes: Caddy deployed (TLS/HSTS), backup timer enabled + a restore drill passed,
gateway provisioned (nft + WG + conn.log + dead-man), and the events-table `REVOKE` is in the applied
schema. The append-only `events` table is the audit system of record.
