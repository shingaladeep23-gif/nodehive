# NodeHive V1 — Networking: WireGuard Topology, SSH Routing, Gateway Architecture

Role: Networking Architect. Status: V1 design, conforms to PROJECT_STATE D1–D8 and locked system shape.

## Charter

- Own the customer SSH path end-to-end: customer → gateway → WireGuard → host → VM:22.
- Define WG topology, addressing, port blocks, and the gateway's one-time provisioning runbook.
- Specify the exact DNAT responsibility split: static-at-onboarding on gateway, agent-managed per-VM on host.
- Specify MTU/keepalive/reconnection engineering so SSH survives residential links.
- Outputs: this spec — topology + addressing tables, runbook, rule lifecycle, failure-mode table, hardening checklist.
- Non-goals: application code, billing, multi-region, HA gateway (all DEFERRED).

## Topology

```
                         INTERNET
 customer laptop                                residential NAT / CGNAT
 ssh ubuntu@gw.nodehive.io -p 20003                  (outbound only)
        |                                                  ^
        | TCP :20003                                       | UDP 51820 (host dials out,
        v                                                  | PersistentKeepalive=25s)
 +---------------------------+                             |
 |  GATEWAY (cheap VPS)      |   WireGuard hub  10.77.0.0/24
 |  pub IP: static IPv4      |<----------------------------+----------------------+
 |  wg0: 10.77.0.1/24        |                              |                      |
 |  UDP 51820 listen         |                       +-------------+        +-------------+
 |                           |                       | HOST 1      |        | HOST 2      |
 |  nft PREROUTING (static): |                       | wg0:        |        | wg0:        |
 |   dport 20000-20999       |                       |  10.77.0.10 |        |  10.77.0.11 |
 |     -> dnat 10.77.0.10    |                       | DNAT (AGENT-|        |             |
 |   dport 21000-21999       |                       |  managed):  |        |  (same      |
 |     -> dnat 10.77.0.11    |                       |  dport 20003|        |   pattern,  |
 |  nft POSTROUTING:         |                       |   -> dnat   |        |   block     |
 |   oif wg0 snat 10.77.0.1  |                       |  192.168.   |        |   21000-    |
 +---------------------------+                       |  122.100:22 |        |   21999)    |
                                                     |    |        |        +-------------+
                                                     | virbr0      |
                                                     | 192.168.    |
                                                     | 122.0/24    |
                                                     |    v        |
                                                     | +---------+ |
                                                     | | VM (GPU0)| |
                                                     | | .100:22 | |
                                                     | +---------+ |
                                                     +-------------+
```

### Addressing plan (all values are control-plane source-of-truth, columns on the `hosts` table)

| Thing | Value | Rule |
|---|---|---|
| WG subnet | `10.77.0.0/24` | avoids 10.0/10.8 (common VPN defaults) and 192.168.122/24 (libvirt) |
| Gateway WG IP | `10.77.0.1/24` | fixed forever |
| Host n WG IP | `10.77.0.(9 + n)`, where `n = (port_block_start − 20000)/1000 + 1` → host 1 = `.10`, host 2 = `.11` … | derived, never stored separately: the control plane's `port_block_start` (already `UNIQUE`, `% 1000 = 0`) is the single allocator for both numbers — no drift possible |
| Host n port block | `port_block_start … port_block_start+999` (assigned by control plane at `POST /v1/admin/hosts`; host 1: 20000–20999) | matches locked decision; cap V1 at n = 40 (ports ≤ 59999 = gateway input-chain accept range) |
| VM IP on host | `192.168.122.(100 + gpu_slot)` via libvirt DHCP **static reservation** (MAC→IP), gpu_slot = 0-based PCI-address-ordered GPU index | deterministic; never trust a dynamic lease |
| Customer-facing endpoint | `gw.nodehive.io` (A record, TTL 300) → gateway static IPv4 | port from instance record |
| WG MTU | `1380` on gateway wg0 and all host wg0 | see SSH path engineering |
| Gateway admin SSH | TCP 22, allowlisted source IPs only | never inside customer port range |

AllowedIPs: gateway peer stanza per host = that host's `/32` only (hosts cannot reach each other through the hub — gateway forward chain additionally drops wg0→wg0). Host side: `AllowedIPs = 10.77.0.1/32` only — the tunnel can never become a default route or reach the host's LAN.

Decision — **gateway does full NAT** (DNAT to host WG IP, then SNAT/masquerade to `10.77.0.1` on wg0 egress). Reason: without SNAT, VM replies to the customer's public IP exit via the host's residential default route → asymmetric routing, dead connection. SNAT keeps the whole flow inside the tunnel with zero policy-routing on hosts. Consequence: hosts and VMs see all SSH connections as coming from `10.77.0.1`; customer source IPs are visible only on the gateway (privacy-positive for customers; gateway keeps a connection log for abuse attribution — see Gateway security).

## Gateway provisioning spec (one-time runbook)

Target: Ubuntu 24.04 VPS, 1 vCPU / 1 GB / static IPv4 (e.g., Hetzner CX22-class, ~€4/mo, 20 TB traffic). Note: all customer SSH bytes transit this box; its uplink (~1 Gbps shared) is the V1 product bandwidth ceiling. Acceptable for SSH-interactive + scp of models at V1 scale.

1. Provision VPS, set DNS `gw.nodehive.io A <ip>` TTL 300.
2. Base hardening: non-root admin user; `PasswordAuthentication no`, `PermitRootLogin no`; enable `unattended-upgrades`.
3. `apt install wireguard nftables`; `sysctl net.ipv4.ip_forward=1` (persist in `/etc/sysctl.d/`).
4. `umask 077; wg genkey | tee /etc/wireguard/gw.key | wg pubkey > /etc/wireguard/gw.pub`.
5. `/etc/wireguard/wg0.conf`:
   ```ini
   [Interface]
   Address    = 10.77.0.1/24
   ListenPort = 51820
   MTU        = 1380
   PrivateKey = <gw.key>
   # one [Peer] stanza appended per host at onboarding:
   # [Peer]
   # PublicKey  = <host pubkey>
   # AllowedIPs = 10.77.0.10/32
   ```
6. `/etc/nftables.conf` (single file, version-controlled in the ops repo):
   - **input**: policy drop; accept lo, established/related, ICMP, `udp dport 51820`, `tcp dport 22 ip saddr @admin_allowlist`, `tcp dport 20000-59999`.
   - **forward**: policy drop; accept established/related; accept `iif <pub-if> oif wg0 ct state new tcp dport 20000-59999`; drop `iif wg0 oif wg0` (host isolation); MSS clamp: `tcp flags syn tcp option maxseg size set rt mtu`.
   - **prerouting (dnat)**: one ranged rule per host: `iif <pub-if> tcp dport 20000-20999 dnat to 10.77.0.10` (dport preserved through DNAT).
   - **postrouting**: `oif wg0 masquerade`.
   - **logging**: `ct state new tcp dport 20000-59999 log prefix "nh-conn " group 1` → ulogd2/journal; this is the abuse-attribution record (timestamp, customer src IP, dport).
7. `systemctl enable --now wg-quick@wg0 nftables`.
8. Smoke test with first host: handshake visible in `wg show`; `nc -vz gw.nodehive.io 20000` reaches host's nft counter.

**Host onboarding (repeated per host, founder-run, ~5 min, manual SSH — this is admin-time, not runtime; preserves "no control-plane→gateway calls"):** host agent installer generates the host keypair and prints the pubkey; founder appends the `[Peer]` stanza to `wg0.conf`, appends the one DNAT range rule to `nftables.conf`, then `wg syncconf wg0 <(wg-quick strip wg0); systemctl reload nftables`. The control plane already holds `port_block_start` (assigned at `POST /v1/admin/hosts`) and `wg_pubkey` (from agent register); the WG IP is derived from `port_block_start` — founder only confirms the peer stanza uses the matching address. Host removal = delete the same two stanzas + reload.

Host-side `/etc/wireguard/wg0.conf` (written by agent installer):
```ini
[Interface]
Address    = 10.77.0.<9+n>/32
MTU        = 1380
PrivateKey = <host key>
[Peer]
PublicKey           = <gateway pubkey>
Endpoint            = gw.nodehive.io:51820
AllowedIPs          = 10.77.0.1/32
PersistentKeepalive = 25
```

## Port allocation scheme

- **Allocator: control plane, and only the control plane.** At REQUESTED→SCHEDULED it picks `ssh_port` from the chosen host's block inside the allocation transaction and stamps it on the instance row; the CREATE_VM command payload carries it verbatim to the agent. The gateway needs nothing (its rule is the whole range). The agent never invents ports.
- **Selection rule:** sequential cursor per host within the block (20000, 20001, …), skipping any port held by an active instance on that host; wrap at block end. Rationale: cursor instead of lowest-free so a recycled port (→ new SSH host key → scary `REMOTE HOST IDENTIFICATION HAS CHANGED` for a returning customer) recurs only after ~1000 instances per host, not on the very next create. Note: control-plane.md currently specifies lowest-free — flagged under Conflicts; the cursor is a one-line change (`max(ssh_port)+1` wrap-around scan) inside the same transaction.
- **Collision rules:** the control plane's partial unique index `(host_id, ssh_port) WHERE state NOT IN ('DESTROYED','FAILED')` makes double-allocation a constraint violation, not a silent bug. One VM per GPU bounds concurrent instances per host ≤ GPU count, so exhaustion of a 1000-port block is impossible. If the agent ever finds an existing DNAT rule for its assigned port pointing at a different VM IP (reconcile), it fails the command with `PORT_CONFLICT` — control plane is wrong, human investigates; agent never "fixes" by picking another port. Add CHECK `port_block_start <= 59000` to match the gateway accept range (raise both together when host 41 exists).
- **Reclamation:** port is free the instant the instance row reaches DESTROYED or FAILED (the agent guarantees full cleanup — DNAT rule removed — before either terminal result). No quarantine period in V1; the cursor already provides natural cooldown.

## DNAT rule lifecycle

Two layers, two owners, never overlapping:

| Layer | Rule | Installed by | When | Removed by | Persistence |
|---|---|---|---|---|---|
| Gateway | `tcp dport <block> dnat to <host wg ip>` (one per host, ranged) | Founder, manually | Host onboarding | Founder | `/etc/nftables.conf` + `nftables.service`; survives reboot; never touched at runtime |
| Host | per-VM rule pair: nat PREROUTING `-i wg0 -p tcp --dport <ssh_port> -j DNAT --to <vm_ip>:22` + FORWARD accept for `<vm_ip>:22`, both tagged `-m comment --comment nh:<instance_id>` | Host agent | CREATE pipeline, after the DHCP-**reserved** VM IP is confirmed, before readiness probe | Host agent, DELETE pipeline (and on CREATE-failure cleanup) | **None on disk — deliberate.** Rules are runtime-only; the agent's reconcile (on start, post-reboot, and after connectivity gaps) is the persistence mechanism, re-deriving every rule from control-plane `expected_instances`. One owner, one source of truth, no stale rule file to fight |

The host layer's mechanism is the Host Agent role's choice (it picked iptables-nft with `nh:<id>` comments; native nftables is its deferred item). Either satisfies this spec **iff three invariants hold**:
1. The DNAT rule matches **only** `-i wg0` — never the host's LAN interface. Customer traffic enters VMs exclusively through the tunnel.
2. The FORWARD accept must evaluate **before** libvirt's own FORWARD rules, which reject unsolicited traffic into `virbr0`. With iptables-nft that means `iptables -I FORWARD 1 …`, not `-A` — an appended rule sits below libvirt's reject and never matches. Symptom of getting this wrong: gateway DNAT counters increment, host DNAT counters increment, customer gets `Connection refused`/timeout. This is the #1 trap on this path and must be a named test case in the agent test plan (host-agent.md step 7 currently uses `-A` — flagged under Conflicts).
3. MSS clamp on forwarded SYNs (`-t mangle … --clamp-mss-to-pmtu`), paired with the gateway-side clamp — see SSH path engineering.

Rule mutations are idempotent: install = "delete-if-exists then insert"; removing a non-existent rule is success. Host reboot: rules are gone by design; libvirt autostarts domains, then agent reconcile reinstalls the rule pairs from control-plane truth before re-probing SSH (host-agent.md reconcile step 6 already specifies exactly this).

## SSH path engineering

**Path:** customer TCP → gateway (DNAT+SNAT, conntrack #1) → WG UDP tunnel → host wg0 (DNAT, conntrack #2) → virbr0 → VM:22. Two NAT layers, both stateful; SSH crypto is end-to-end customer↔VM — neither gateway nor host terminates TLS/SSH.

**MTU budget (decision: WG MTU 1380 everywhere + MSS clamp at both forward hops).** Worst realistic underlay: residential PPPoE = 1492; WG IPv4 overhead = 60 → 1432 safe max; we set 1380 for margin (also covers some CGNAT/IPv6-in-access-network weirdness) and clamp TCP MSS to route MTU on the gateway and host forward chains. SSH is pure TCP, so MSS clamping fully neutralizes PMTU blackholes; effective MSS ≈ 1340. Symptom signature if this ever regresses: SSH TCP connects, banner exchanges, session hangs the moment a full-size packet flows (e.g., `ls` of a big dir). Diagnostic: `ping -M do -s 1352 10.77.0.1` from host.

**Keepalives & idle (three layers, each with a decided value):**
- WG: `PersistentKeepalive = 25` on hosts only (keeps residential NAT/CGNAT mapping alive; gateway never initiates).
- Guest sshd (baked into golden image — dependency on Agent/Image role): `ClientAliveInterval 60`, `ClientAliveCountMax 10` → dead customer connections reaped after 10 min; idle-but-alive sessions live forever (no network-layer idle timeout in V1).
- Docs tell customers: `ServerAliveInterval 30` in their ssh config (real copy for the dashboard, Product can lift verbatim): *"Add `ServerAliveInterval 30` to your SSH config to keep sessions alive across brief network blips."*
- Conntrack established-TCP timeouts stay at distro defaults (days) on both gateway and host — no tuning.

**Host public IP changes (residential reality):** WireGuard roams natively — the gateway updates a peer's endpoint on the first authenticated packet from the new address, and the host's 25 s keepalive sends that packet. Expected blip: 25–75 s; established SSH sessions survive (TCP retransmits ride it out because neither conntrack entry keys on the host's public IP). DNS for `Endpoint` is resolved by the host only at `wg-quick up`; safe because the gateway IP is static — DNS is a convenience, not a dependency.

**Reconnection watchdog (host agent duty):** every 60 s read `wg show wg0 latest-handshakes`; if age > 180 s, `wg-quick down wg0 && wg-quick up wg0` (also re-resolves the endpoint). Watchdog state is reported in the agent heartbeat (`wg_handshake_age_s`) so the control plane sees tunnel health without talking to the gateway.

**Readiness:** per the locked rule, readiness = SSH banner answers. The agent probes `192.168.122.<vmip>:22` for the `SSH-2.0-` banner from the host. At banner-OK, the agent also runs `ssh-keyscan` against the VM and includes the host-key fingerprints in the CREATE result; the dashboard shows them so customers can verify on first connect (this is the only defense against a MITM-capable gateway — see below). Full external path probing (control plane dials `gw:port`) is DEFERRED; the onboarding smoke test covers the static gateway layer.

## Failure modes table

| # | Symptom | Cause | Detection | Recovery |
|---|---|---|---|---|
| 1 | `Connection refused` on customer port | Host DNAT/FORWARD rule missing (agent crash mid-pipeline, reboot, manual flush) — or FORWARD accept appended below libvirt's reject (invariant 2) | Agent reconcile on start/reboot/reconnect-gap diffs rules vs `expected_instances` (continuous auditing is the agent's deferred item — accepted) | Agent reinstalls rule pairs from control-plane truth |
| 2 | SSH connects, hangs on first big output | MTU blackhole (MSS clamp lost) | Signature above; `ping -M do -s 1352` fails | Restore clamp rules (part of reconcile rule set); if underlay <1380, drop WG MTU to 1280 on that host |
| 3 | `Connection timed out` on customer port, all VMs on one host | Host WG tunnel down | Gateway `wg show` handshake age (founder spot-check); agent heartbeat carries `wg_handshake_age_s` | Watchdog bounces wg0; if heartbeats also stop, host is offline → instances marked per control-plane host-down policy |
| 4 | 25–75 s stall, then sessions resume | Host public IP changed (DHCP/PPPoE renew) | Heartbeat blip + handshake age sawtooth | None needed — WG roaming + keepalive auto-heals; watchdog catches the stuck cases |
| 5 | All customers drop simultaneously, recover in ~1 min | Gateway reboot (provider maintenance) | External uptime ping on `gw.nodehive.io:51820`/admin SSH | `wg-quick@wg0` + `nftables` enabled at boot; sessions re-establish; no state lost (all rules static) |
| 6 | Customer reaches the **wrong** VM | Port collision / stale rule pointing at recycled VM IP | Agent `PORT_CONFLICT` check (existing rule with different target = hard fail); DB partial unique index | Human investigates; agent never silently overwrites a conflicting rule |
| 7 | VM unreachable though domain runs | VM got non-reserved DHCP lease | Agent compares `virsh domifaddr` to reserved IP before installing DNAT | CREATE fails with cleanup; fix reservation; deterministic MAC→IP prevents in practice |
| 8 | Host never completes initial handshake | ISP blocks/throttles UDP, or double-CGNAT with broken UDP timeout | Onboarding smoke test (mandatory before host goes live) | Reject the host (supply is curated); TCP fallback transport DEFERRED |
| 9 | Brute-force noise on 20000–59999 | Internet background radiation | Gateway conn log volume per src IP | Guest sshd is key-only (`PasswordAuthentication no` in golden image) — noise is harmless; per-src rate limit DEFERRED |
| 10 | `REMOTE HOST IDENTIFICATION HAS CHANGED` | Port recycled to a new instance | Customer report | Expected behavior; cursor allocation makes it rare; docs explain + dashboard shows current fingerprint |

## Gateway security

**What the gateway CAN see:** customer source IPs, connection timestamps/durations, byte counts, which port (→ which instance/host/customer via control-plane join). It stores: WG private key, all host public keys, the host↔port mapping.

**What it CANNOT see:** SSH session plaintext, customer keys, credentials, any VM data — SSH crypto is end-to-end. One honest caveat (feed to the trust/copy owner, fits the no-theater posture): a *compromised* gateway could MITM a customer's **first** connection before the host key is pinned in `known_hosts`. Mitigation shipped in V1: per-instance host-key fingerprints displayed in the dashboard (agent ssh-keyscans at readiness); docs tell customers to compare on first connect.

**Hardening checklist (one-time, part of provisioning):**
- [ ] SSH: key-only, root login off, admin port allowlisted to founder IPs in nftables input chain
- [ ] nftables input policy drop; only 51820/udp, allowlisted 22/tcp, 20000–59999/tcp
- [ ] wg0 `AllowedIPs` per peer = single /32; forward chain drops wg0→wg0 (compromised host cannot reach other hosts)
- [ ] No services besides sshd, wireguard, nftables, ulogd2, unattended-upgrades; no web server, no agent, no DB
- [ ] WG private key mode 0600, owned root; backed up once to founder's offline keystore (loss = re-key every host)
- [ ] Connection metadata log retention 30 days then delete (abuse attribution vs data minimization); payload logging structurally impossible (L3 forwarding only)
- [ ] IPv6 disabled on wg0/forwarding until explicitly designed (DEFERRED)
- [ ] `/etc/wireguard` + `/etc/nftables.conf` mirrored in private ops repo → gateway is cattle: rebuild from runbook in <30 min on a fresh VPS (this is the V1 "HA" story)

## DEFERRED

- Second/HA gateway and regional gateways — one VPS rebuildable in 30 min is acceptable V1 blast radius.
- Automated gateway peer provisioning (API/agent on gateway) — host onboarding is rare and founder-attended; automation violates "no runtime gateway agent" for negligible savings.
- IPv6 anywhere on the path — zero customer demand at V1 scale, real testing cost.
- TCP/udp2raw/443 fallback transport for UDP-hostile ISPs — curated supply lets us reject those hosts instead.
- Per-customer bandwidth shaping/accounting on the gateway — leave a seam (nft counters per port exist for free); billing automation is out of scope anyway.
- Control-plane external path probe (dial `gw:port` to verify full chain) — onboarding smoke test + layered detection covers V1.
- Per-src-IP rate limiting / fail2ban on customer ports — key-only sshd makes brute force inert.
- Customer source-IP passthrough to VMs (PROXY-protocol-style) — incompatible with raw TCP DNAT + SNAT design; revisit only if abuse handling demands it.

## Dependencies

- **Host Agent role:** keep the per-VM rule pair tagged `nh:<id>`, but (a) FORWARD accept must be insert-at-top (invariant 2), (b) add the mangle-table MSS clamp, (c) DNAT target = the DHCP-**reserved** IP (deterministic MAC per vm-infra), lease polling demoted to a boot-liveness check, (d) `PORT_CONFLICT` semantics on reconcile; WG watchdog (bounce wg0 at handshake age > 180 s) + extend heartbeat `wg_up` to `wg_handshake_age_s`; `ssh-keyscan` host-key fingerprints in the CREATE result `details`; installer writes host `wg0.conf` and prints the pubkey for onboarding.
- **Control Plane role:** `port_block_start` (UNIQUE, %1000), `wg_pubkey`, `ssh_port` + partial unique index in control-plane.md already match this spec. Additionally: adopt cursor port selection (see Conflicts), add CHECK `port_block_start <= 59000`, store host-key fingerprints from the CREATE result and surface them on `GET /v1/instances/:id`.
- **VM Infrastructure role:** add `ClientAliveInterval 60` + `ClientAliveCountMax 10` to the golden image's sshd drop-in (build step 5 already sets `PasswordAuthentication no`, `PermitRootLogin no`); deterministic-MAC DHCP reservation confirmed as the DNAT target (vm-infra asked for this confirmation — answer: yes, never lease-sniffing).
- **Product/PM:** pricing/docs copy for first-connect fingerprint verification, `ServerAliveInterval 30` tip, host-key-changed explanation; PM sign-off on 30-day gateway log retention (privacy disclosure).
- **Founder/ops:** execute gateway runbook once; run the per-host onboarding append + smoke test; keep ops repo mirror of gateway configs.

## Conflicts

**With PROJECT_STATE: none.** Two clarifications recorded, not conflicts: (1) "bulk bytes never transit the control plane" — correct, but they DO transit the gateway; the gateway VPS uplink is the V1 bandwidth ceiling and is accepted here explicitly. (2) "Static DNAT port blocks per host" is interpreted as the gateway's ranged rule being static; the *specific* port within a block is allocated dynamically by the control plane — the gateway still never changes at runtime, which is the constraint's intent.

**Cross-deliverable (PM arbitrates; none touch locked constraints):**
1. **host-agent.md CREATE step 7 uses `iptables -A FORWARD`** — appended rules land below libvirt's reject rules and never match; SSH will fail end-to-end despite both DNAT counters incrementing. Must be `-I FORWARD 1`. Functional bug, not a design dispute.
2. **host-agent.md DNATs to a lease-polled IP**; vm-infra.md and this spec require the deterministic-MAC DHCP **reservation** as the DNAT target (lease poll is fine as a "VM booted" check only). Otherwise the DNAT target can change across guest reboots.
3. **control-plane.md picks the lowest free port; this spec specifies a per-host cursor** to avoid immediate port recycling (SSH `REMOTE HOST IDENTIFICATION HAS CHANGED` for returning customers). Recommend cursor; lowest-free is livable if PM prefers zero scheduler changes — then expect failure mode #10 frequently.
4. **host-agent.md heartbeat carries `wg_up` (bool)**; the watchdog story needs `wg_handshake_age_s` — a bool cannot distinguish "interface up but tunnel stale" from healthy. Additive field, no protocol break.
5. Traceability note: an earlier draft of this spec mandated an agent-owned native-nftables table (`inet nodehive`, priority `filter − 1`); **withdrawn** — host-agent.md's iptables-nft choice is accepted, with the three invariants in "DNAT rule lifecycle" as the binding contract.
