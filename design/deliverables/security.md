# Security — Threat Model, Isolation, Authentication (V1)

Role: Security Architect. Status: V1 spec. Conforms to PROJECT_STATE.md (2026-06-10). Reviewed against control-plane.md, networking.md, host-agent.md, vm-infra.md, product-manager.md.

## Charter

Own the V1 threat model across all five trust boundaries; ratify or harden the isolation
design (honest about guest-from-host, real about host-from-guest); specify authentication
and the full token lifecycle; maintain the secrets inventory; define the disclosure copy
floor and the launch security checklist. Outputs: this document — tables, config templates,
real copy, pass/fail checks. Not mine: implementing controls (Agent/Infra roles), legal
drafting of the ToS (PM owns copy; I own the must-say list).

---

## V1 threat model

Boundaries: **C↔VM** (customer↔VM), **VM↔H** (VM↔host), **H↔CP** (host↔control-plane), **GW** (gateway), **CP** (control plane itself).

| # | Threat actor | Attack | Boundary | V1 mitigation | Accepted risk? |
|---|---|---|---|---|---|
| 1 | Malicious/curious host operator | Inspect/modify guest RAM or disk (`virsh dump`, qcow2 read, memory introspection) | VM↔H | None technical. Procedural: KYC'd invited hosts, signed Host Agreement, founder knows every host, small N | **YES — core disclosed posture** |
| 2 | Host operator | Backdoor the golden image on disk | VM↔H | sha256 verify at imagesync + `chattr +i`; host root can bypass → detection-grade only | YES (subsumed by #1) |
| 3 | Host operator | Read SSH session contents | C↔VM | SSH crypto is end-to-end; but host can read guest RAM incl. session keys → collapses into #1 | YES (disclosed) |
| 4 | Host operator | Forge heartbeats/results to control plane | H↔CP | Agent token scoped to own host_id; can only affect own instances; first-result-wins idempotency | Residual: host can lie about its own VMs — accepted |
| 5 | Malicious guest | VM escape via QEMU/KVM bug | VM↔H | Minimal device surface (no VGA, no balloon, no USB, virtio only), per-domain AppArmor (sVirt), qemu as `libvirt-qemu` user, seccomp sandbox on, host `unattended-upgrades` mandatory | Residual 0-day — accepted |
| 6 | Malicious guest | DMA attack via passthrough GPU | VM↔H | IOMMU mandatory (`iommu=pt` + VT-d/AMD-Vi verified); clean IOMMU group is a disqualifying hard gate; no ACS override ever | Residual — accepted |
| 7 | Malicious guest | Flash persistent malicious GPU firmware → hits next tenant | VM↔H | RTX 3000/4000 enforce signed firmware; qualification rejects modded vBIOS cards | YES (low likelihood) |
| 8 | Malicious guest | Read prior tenant's VRAM remanence | C↔VM (tenant↔tenant) | None feasible (host cannot touch a vfio-bound GPU). Disclose in ToS | **YES — must be disclosed** |
| 9 | Malicious guest | Attack host services via virbr0 (host sshd on 192.168.122.1, dnsmasq, agent) | VM↔H | `nodehive_base` nft input chain: guests reach DHCP+DNS only, all else dropped (see H4) | No — control ships |
| 10 | Malicious guest | Scan/attack host's home LAN through NAT | VM↔H | Forward drop virbr0→RFC1918/link-local, new connections (H5) | No — control ships |
| 11 | Malicious guest | Attack co-resident customer VM on same bridge | C↔VM | `<port isolated='yes'/>` on the libvirt network — VM↔VM L2 blocked (H6) | No — control ships |
| 12 | Malicious guest | Pivot into WG tunnel → gateway / other hosts | GW | Forward drop virbr0→wg0 `ct state new` (H5); host `AllowedIPs=10.77.0.1/32`; gateway drops wg0→wg0 | No — control ships |
| 13 | Abusive customer | Spam/scanning/illegal content egressing from host's **residential IP** | VM↔H (legal blast radius on host) | Outbound tcp/25 dropped (H5); AUP in ToS; signup quota 1; gateway conn logs attribute SSH access; founder kill = DELETE | Residual: no egress IDS — accepted, host-disclosed |
| 14 | Internet attacker | Brute-force SSH on gateway ports 20000–59999 | GW / C↔VM | Guest sshd key-only, `PermitRootLogin no`, no passwords exist (image + cloud-init belt-and-suspenders) | Noise accepted |
| 15 | Internet attacker | Credential stuffing / account takeover (→ delete victim's instance, see SSH port) | CP | argon2id (64MB, t=3), min length (≥10 customer, ≥16 admin), 10/min/IP on `/v1/auth/*`, sessions killed on password change | Residual: no 2FA in V1 — accepted |
| 16 | Internet attacker | Stolen `nh_live_` API key | CP | Prefix enables secret-scanning, shown once, hash at rest, revocable, `last_used_at` for triage | Residual — accepted |
| 17 | Internet attacker | DoS gateway or control plane | GW / CP | None. Gateway is cattle (rebuild <30 min runbook); accept downtime | YES |
| 18 | Compromised gateway / VPS provider | MITM customer's **first** SSH connection (pre-known_hosts) | GW | Per-instance host-key fingerprints shown in dashboard (agent keyscan at readiness); docs instruct first-connect verification | Residual — relies on customer diligence; disclosed |
| 19 | Compromised gateway | Harvest connection metadata (src IPs, timing) | GW | Hardened single-purpose box; 30-day log retention then delete; payload invisible (L3 forward only) | YES — metadata exposure disclosed |
| 20 | Attacker with leaked enrollment token | Register a rogue "host", receive real customer VMs | H↔CP | Single-use, **72 h TTL (new requirement)**, delivered out-of-band; rogue host never goes live — founder burn-in gates ONLINE→schedulable | Mitigated |
| 21 | Attacker compromising control plane | Total metadata access; schedule VMs with attacker keys | CP | Crown jewel, accepted concentration: one hardened Ubuntu box, key-only allowlisted SSH, HSTS/TLS-only, all tokens hashed at rest, append-only events, nightly **encrypted** backups, no inbound path to hosts (pull-only agents limit blast radius to future placements) | Residual — accepted at V1 scale |

---

## Isolation requirements

### Guest-from-host (honesty disclosure — there is none)

V1 ships **zero technical confidentiality from the host**. A root host operator can: dump and edit guest RAM, read/modify the qcow2 disk, pause/snapshot the VM, capture any secret that ever enters guest memory (SSH session keys included), and tamper with the image (checksum bypassable by root). Controls are exclusively procedural: invited supply, KYC at the curation call, signed Host Agreement with termination terms, founder personally knows every host, single-digit N. Binding rule for all marketing/UI: **no NodeHive surface may claim or imply encryption-at-rest, secure deletion, or host-blindness.** Disk encryption and secure scrub are correctly DEFERRED elsewhere (vm-infra, host-agent) — ratified: they would be theater against a root host.

### Host-from-guest (real, testable requirements)

| ID | Requirement | Mechanism | Pass test |
|---|---|---|---|
| H1 | IOMMU on, GPU+audio alone in their group; no ACS override ever | vm-infra runbook steps 6–8, disqualifying gate | `find /sys/kernel/iommu_groups …` shows clean group |
| H2 | Per-VM mandatory access control + qemu unprivileged | Ubuntu libvirt defaults: AppArmor/sVirt, `libvirt-qemu` user, seccomp. Never set `security_driver = "none"` | `aa-status` lists one profile per running `nh-*` domain |
| H3 | Minimal virtual hardware | Ratify vm-infra domain XML: no graphics, `<video type='none'/>`, no memballoon, no USB redirect, no host filesystem shares | domain XML diff vs template = empty |
| H4 | Guests reach NO host service except DHCP/DNS | `nodehive_base` nft input chain (template below) | From guest: `nc 192.168.122.1 22` times out; DHCP lease renews |
| H5 | Guest egress = internet only | Forward chain drops, from virbr0, `ct state new` to: RFC1918 + 169.254/16 (host LAN), wg0 (gateway pivot), tcp dport 25 (spam) | From guest: `ping 192.168.1.1` fails, `nc 10.77.0.1 22` fails, `nc -w3 smtp-host 25` fails, `curl https://example.com` works |
| H6 | VM↔VM blocked on shared bridge | `<port isolated='yes'/>` in the libvirt network definition (installer applies; same NAT/subnet semantics) | Two VMs on one host: `ping` peer VM IP fails; host→VM probe still passes |
| H7 | Guest cannot exhaust host | Shape reserves ≥2 cores + ≥8 GB RAM for host; `<memoryBacking><locked/>` pins explicitly; agent disk-headroom precheck; qcow2 virtual size caps guest disk | Already specced (vm-infra/host-agent) — ratified |
| H8 | No guest-controlled string reaches a shell | Only guest-influenced input is the SSH public key — validated single-line, known prefix (agent + control plane); all other template vars are server-generated UUIDs | Test case: key containing `\n#cloud-config` rejected with 422 |
| H9 | Host kernel/QEMU patched | `unattended-upgrades` mandatory (qualification check 10) | `apt-config dump APT::Periodic::Unattended-Upgrade` = 1 |

**Artifact — `/etc/nodehive/base.nft`** (written by installer, loaded by `nftables.service`, presence asserted by the agent's 5-minute audit; separate from the agent-owned dynamic table so neither owner clobbers the other):

```
table inet nodehive_base {
  chain input {
    type filter hook input priority filter; policy accept;
    iifname "virbr0" udp dport 67 accept                  # DHCP to dnsmasq
    iifname "virbr0" meta l4proto { tcp, udp } th dport 53 accept   # DNS to dnsmasq
    iifname "virbr0" counter drop                         # H4: nothing else on the host
  }
  chain forward {
    type filter hook forward priority filter - 2; policy accept;   # evaluates before agent's filter-1 accepts
    iifname "virbr0" tcp dport 25 counter drop                      # H5: spam brake
    iifname "virbr0" oifname "wg0" ct state new counter drop        # H5: no gateway pivot
    iifname "virbr0" ip daddr { 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 169.254.0.0/16 } ct state new counter drop   # H5: no LAN scan
  }
}
```

Return traffic for customer SSH (wg0→virbr0 DNAT) is established/related — unaffected.

---

## Auth requirements

Control-plane.md's auth design is **ratified** with the hardening deltas marked ◆.

| Principal | Mechanism | Requirements |
|---|---|---|
| Customer (dashboard) | `nh_session` cookie, 256-bit CSPRNG, SHA-256 at rest | HttpOnly/Secure/SameSite=Lax; 30 d expiry; ◆ all sessions invalidated on password change; HSTS on all hosts serving auth |
| Customer (API) | `Authorization: Bearer nh_live_<32B base62>` | Hash at rest, shown once, revocable, `last_used_at`; lookup by hash = constant-time by construction |
| Admin | Same accounts table, `is_admin=true` via SQL by founder | ◆ admin password ≥16 chars; ◆ exactly one admin account at launch; admin endpoints require session or API key like any account — no separate stack |
| Host agent | Enroll: one-time `nh_enroll_<32B>`; steady: `nh_host_<32B>` per host | ◆ enrollment token `expires_at = issued + 72 h`, reject after; single-use (hash nulled at register); agent token scoped to its host_id on every query |

**Token lifecycle table:**

| Token | Issued by | Raw lives | TTL | Revoke | Rotate |
|---|---|---|---|---|---|
| `nh_session` | POST /v1/auth/login | Browser cookie only | 30 d | Logout deletes row; password change deletes all rows for account | Re-login |
| `nh_live_` API key | POST /v1/api-keys (shown once) | Customer's environment | None | DELETE /v1/api-keys/:id (`revoked_at`) | Create new → move → delete old (overlap supported: multiple keys) |
| `nh_enroll_` | POST /v1/admin/hosts (shown once) | Founder's channel + host `agent.yaml` | **72 h**, single-use | Founder PATCHes host or re-issues; spent token is inert (hash nulled) | Re-issue via admin endpoint |
| `nh_host_` | POST /agent/register | `/var/lib/nodehive/agent.token`, 0600 root | None | Founder nulls hash → agent gets 401, halts executing (host-agent matrix) | Re-enrollment runbook (new enroll token, agent identity reset) |
| Password | Customer at signup | Nowhere (argon2id 64MB/t=3 hash only) | None | Founder manual reset (documented runbook with identity check: reply-from-registered-email) | Customer-driven |

All tokens: 256-bit CSPRNG, HTTPS-only transit (TLS ≥1.2), never logged (◆ logging filter requirement: `Authorization` header and `token` fields redacted in control-plane request logs).

---

## Secrets inventory

| Secret | At rest | Transit | Rotation | Compromise response |
|---|---|---|---|---|
| Customer password hashes | Postgres `accounts` | n/a | User-driven | Force-reset all + notify (argon2id buys time) |
| Session / API / agent / enroll token hashes | Postgres | n/a (hashes) | Per lifecycle table | Hashes alone are useless — no action |
| Raw agent token | Host `/var/lib/nodehive/agent.token` 0600 | HTTPS header | Re-enroll | Null hash; blast radius = one host's command queue |
| WG gateway private key | Gateway `/etc/wireguard/gw.key` 0600 + founder offline keystore | Never | On compromise | Re-key gateway, update every host's peer stanza (~5 min/host runbook) |
| WG host private keys | Host `/etc/wireguard/wg0.conf` 0600 | Never | On compromise / offboarding | Delete peer on gateway; regenerate at host |
| TLS keys (`api.`, `images.`, dashboard) | Monolith box / origin | n/a | Let's Encrypt auto, 90 d | Standard ACME re-issue |
| Postgres credentials | Env file on monolith, 0600 | Local socket preferred | Manual on compromise | Rotate + restart monolith |
| Postgres backup encryption key (age/GPG) | Founder offline keystore ONLY | Never | Never (loss = backups dead → checklist tests restore) | Re-encrypt next backup with new key |
| Founder break-glass SSH + gateway admin keys | Founder laptop, passphrase-protected | n/a | Annual or on laptop loss | Remove pubkey from gateway/hosts, re-issue |
| Golden image sha256 pins | `agent.yaml` (founder-written) | HTTPS | Per image release | Not secret — integrity pin; trust root is founder-writes-config |

Note: a spent enrollment token lingers in `agent.yaml` (agent never rewrites config). Accepted — single-use makes it inert; documented here so nobody "fixes" it with config-writing complexity.

---

## Disclosure copy requirements

The landing page trust section, the create-instance checkbox, and the ToS MUST collectively state (PM owns final wording; these are the non-negotiable content items):

1. A skilled host operator can inspect a running VM — memory and disk. Do not run data you cannot tolerate exposed. (Already in PM copy — keep.)
2. Instance disks are not encrypted at rest and not securely erased on delete; treat deletion as logical, not forensic.
3. GPU memory may retain residue from a previous renter and may be readable by the next; do not leave secrets in VRAM.
4. Your VM's internet traffic exits via the host's residential/business connection and IP address; expect consumer-grade IP reputation and geolocation.
5. The gateway logs connection metadata (your source IP, ports, timestamps, byte counts) for abuse attribution; retained 30 days, then deleted. Session contents are end-to-end encrypted and never visible to the gateway.
6. Verify the SSH host-key fingerprint shown on your dashboard on first connect; this is your protection against interception.
7. Acceptable use: no unlawful content, no attacking third parties or NodeHive infrastructure, no email spam (port 25 is blocked), no resale of access. Violation = instance deletion and account closure.
8. No SLA; interruption semantics per the pricing page (PM copy ratified as-is).

**Real copy — landing page trust box (ship-ready):**

> **Honest by design.** Your instance runs on a real person's machine — curated, identity-verified, and known to us, but not a datacenter. A skilled host could inspect a running VM, so don't put data on it that you couldn't tolerate exposed. Disks aren't encrypted at rest and aren't forensically wiped on delete. GPU memory may carry residue between renters. Your traffic exits through the host's own internet connection. We log connection metadata at our gateway for 30 days for abuse handling — never your session contents, which are encrypted end-to-end between you and your VM. If a vendor tells you their distributed cloud is as private as AWS, they're lying. We won't.

**Host Agreement must additionally state:** customer traffic egresses from the host's IP; NodeHive blocks outbound mail and enforces an AUP, but the host accepts residual abuse-complaint risk; NodeHive provides gateway attribution logs to support the host in any complaint.

---

## Launch security checklist (all must PASS before first paying customer)

| # | Check | Verification |
|---|---|---|
| 1 | IOMMU group clean on every live host | Runbook step 8 output archived per host |
| 2 | `nodehive_base` rules active on every host | H4/H5 pass tests run from a test VM |
| 3 | VM↔VM isolation | H6 two-VM ping test on a 2-GPU host (or 2 VMs, 1 GPU + stub on dev) |
| 4 | Guest sshd: key-only, no root | `sshd -T` inside throwaway instance shows `passwordauthentication no`, `permitrootlogin no` |
| 5 | AppArmor profile per domain | `aa-status` on each host |
| 6 | Gateway nftables: policy drop; only 51820/udp, allowlisted 22, `iif <pub-if>` 20000–59999 | External `nmap` of gateway from non-allowlisted IP shows nothing else |
| 7 | Gateway wg0 input accepts no new connections from hosts | `nc` from a host to 10.77.0.1:22 fails |
| 8 | Control plane HTTPS-only + HSTS; HTTP→redirect | curl headers |
| 9 | All token columns are hashes; no raw token in DB or logs | psql inspection + grep logs for `nh_live_`, `nh_host_` |
| 10 | Auth rate limit live | 11th login attempt in a minute → 429 |
| 11 | Enrollment token: single-use + 72 h expiry enforced | Replay register → 401; stale token → 401 |
| 12 | Agent token revocation halts host | Null a hash, observe agent `AUTH REVOKED` + stop |
| 13 | Session invalidation on password change | Change password, old cookie → 401 |
| 14 | SSH key injection guard | Multi-line / garbage key → 422 at API and agent precondition |
| 15 | Encrypted nightly Postgres backup + successful test restore | Restore drill performed once pre-launch |
| 16 | Secrets file permissions | `find` audit: gw.key, agent.token, env files = 0600 root |
| 17 | Dashboard shows host-key fingerprints; docs show verification step | Manual UI check |
| 18 | Disclosure checkbox blocks create; copy items 1–8 present on site/ToS | Manual review against the must-say list |
| 19 | Gateway log retention job (30-day delete) installed | Timer/cron present + dry-run |
| 20 | Founder offline keystore holds: WG gateway key, backup key, break-glass keys | Founder attestation |

---

## DEFERRED

- 2FA/TOTP (customer + admin) — tiny V1 user count; password + rate limit + session-kill suffices; revisit at 100 accounts.
- mTLS / per-host client certs — D7 locks static bearers; token-file indirection is the seam.
- Customer KYC — quota-1, AUP, and gateway attribution are the V1 abuse brake; KYC would kill signup conversion.
- Egress IDS / netflow on hosts — complaint-driven response acceptable at <10 hosts; port-25 block covers the dominant case.
- VRAM scrubbing between tenants — no host-side mechanism exists for a vfio-bound GPU; disclosed instead.
- Image signing (minisign/sigstore) — sha256 pinned in founder-written config is an equivalent trust root at V1 scale.
- Secrets manager (Vault etc.) — file permissions + offline keystore; a Vault is more attack surface than secret count justifies.
- SIEM / centralized security logging — heartbeat drift + events table + founder review is V1 observability.
- External penetration test — fund at first-revenue milestone; this checklist is the V1 substitute.
- DDoS protection — gateway is rebuildable cattle; accept downtime.
- Agent privilege separation (currently root) — required by virsh/nft/wg; sandboxing the agent is post-V1.
- Anomaly detection on logins / impossible-travel — out of proportion to V1 scale.

## Dependencies

- **Host Agent**: installer writes `/etc/nodehive/base.nft` + applies port-isolated network XML; extend the 5-min nft audit to assert `nodehive_base` exists; confirm host→VM probe passes with port isolation (test case in agent plan); SSH-key validation already specced — keep.
- **VM Infra**: add to host-prep runbook — network definition with `<port isolated='yes'/>` (replacing stock default-net XML, same subnet/NAT), `aa-status` verification step, and the H4/H5/H6 pass tests in the end-to-end probe (step 10).
- **Control Plane**: add `enrollment_token_expires_at` + 72 h enforcement; delete all sessions on password change; HSTS; admin password ≥16; redact tokens from request logs; encrypted-backup job ownership.
- **Networking**: qualify the gateway input accept for 20000–59999 with `iif <pub-if>`; drop new connections arriving on gateway wg0 (hosts only need the tunnel for forwarded customer traffic).
- **PM**: fold must-say items 2–7 into pricing/ToS/landing copy (items 1 and 8 already present); own AUP final text; add the host-egress clause to the Host Agreement.
- **Founder/Ops**: establish the offline keystore; run the backup restore drill; maintain the gateway admin IP allowlist; execute the checklist before launch.

## Conflicts

1. **With PROJECT_STATE: none.** One clarification: the locked shape says "libvirt default NAT (virbr0, 192.168.122.0/24 DHCP)" — H6 adds `<port isolated='yes'/>` to that network definition. Subnet, NAT, and DHCP semantics are unchanged; flagging because the word "default" could be read as "stock XML".
2. **networking.md** gateway input chain accepts `tcp dport 20000-59999` without an `iif` qualifier — a compromised host could reach that range on the gateway itself via wg0. Fix: `iif <pub-if>` (checklist #6/#7). Hardening fix, not a design dispute.
3. **control-plane.md** has no enrollment-token expiry and no session-invalidation-on-password-change — additive schema/logic deltas requested above; consistent with its own "Security role review" dependency.
4. Observed inconsistency outside my lane, flagged for PM: product-manager.md's create-screen wireframe shape (8 vCPU/32 GB/200 GB for an RTX 4090) does not match vm-infra.md's `gpu.c1` (28 vCPU/48 GB/500 GB); whichever wins, disclosure/pricing copy embeds it.
5. host-agent.md's plain-`rm` scrub and vm-infra's no-disk-encryption deferral are **ratified** here as consistent with the disclosed posture — recorded so they are not later "fixed" with theater.
