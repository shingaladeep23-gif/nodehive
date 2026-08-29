# WGWIN-3 live run (2026-08-26) — first real WireGuard-for-Windows install seen

Every prior WGWIN test (WGWIN-1/2) ran against a machine with WireGuard for Windows **absent**.
The founder installed it on this dev box (`dhvm3` / this session's host) and god dispatched
WGWIN-3 to climb the live ladder as far as honesty allows. This records what was actually run and
what actually came back — not a summary, not an inference.

## Machine facts (checked, not assumed)

```
> Get-ComputerInfo -Property WindowsProductName,WindowsEditionId,OsHardwareAbstractionLayer
WindowsProductName         : Windows 10 Home Single Language
WindowsEditionId           : CoreSingleLanguage
OsHardwareAbstractionLayer : 10.0.26100.1

> whoami /groups | Select-String "Administrators"
BUILTIN\Administrators    Alias    S-1-5-32-544    Group used for deny only
```

This machine is **Windows Home** — Hyper-V is unavailable at the SKU level (not an elevation
question; Home cannot enable the Hyper-V feature at all). Separately, this session's token carries
Administrators only as "deny only" — i.e. this shell is not elevated, even though the account is
an admin. Two independent walls, not one: SKU caps rungs 3–4 permanently on this box; the
elevation wall caps rung 2 for this session only.

## Rung 1 — DetectInstalled / preflight blocker, against a real install

First-ever real-install run of `wgwin.DetectInstalled(nil)` (the actual `os.Stat` production
path, no fake `statFunc`):

```
> go test ./agent/internal/wgwin/ -run TestLiveDetectInstalled -v
=== RUN   TestLiveDetectInstalled
LIVE DetectInstalled(nil) => found=true path="C:\\Program Files\\WireGuard\\wireguard.exe"
--- PASS: TestLiveDetectInstalled (0.00s)
```

And `hostreport.Run()`'s blocker list, confirming `wgwin_not_installed` correctly stays silent
now that the dependency is actually present:

```
> go test ./agent/internal/hostreport/ -run TestLiveRunNoWgwinBlocker -v
=== RUN   TestLiveRunNoWgwinBlocker
LIVE Run() verdict=NEEDS_SETUP blockers=2
  blocker code=edition_no_hyperv detail=Windows edition has no Hyper-V (Home); upgrade to Pro/Enterprise/Education or Server
  blocker code=geforce_unlock detail=a consumer GeForce GPU was found — it's supported; the installer applies the standard consumer-GPU passthrough unlock (one automated step) and then it can serve
--- PASS: TestLiveRunNoWgwinBlocker (7.03s)
```

**Result: no bug.** `DetectInstalled` correctly returns `true` against a genuine installation, and
`wgwin_not_installed` correctly does not fire. This is the first empirical confirmation of code
that had only ever been exercised against the absent-case fixture. The two blockers that *do* fire
(`edition_no_hyperv`, `geforce_unlock`) are real and expected for this specific machine, unrelated
to WireGuard.

**Rung 1: CLEARED.**

## Rung 2 — ExeService against real wireguard.exe

First-ever invocation of `ExeService` against a real `wireguard.exe`, using a disposable interface
name (`nhtest0` — never the production default `wg0`, to guarantee no collision with the
founder's own network config) and a real generated X25519 keypair:

```
> go test ./agent/internal/wgwin/ -run TestLiveExeServiceInstallAndUninstall -v
=== RUN   TestLiveExeServiceInstallAndUninstall
    using real wireguard.exe at C:\Program Files\WireGuard\wireguard.exe
    real generated pubkey: R66kmAG3gFl4rFPfN+ofeQaSJjDQiREDcbP/sGWhZmY=
LIVE Configure() => confPath="[Interface]\nPrivateKey = 0AnA2QoDJBbOemhQY05HtmxhMOuVLQWjd8a9skOO+Xc=\nAddress = 10.99.99.2/32\nMTU = 1420\n\n[Peer]\nPublicKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\nEndpoint = 127.0.0.1:51820\nAllowedIPs = 10.99.99.1/32\nPersistentKeepalive = 25\n" err=wgwin: install tunnel service: wgwin: installtunnelservice: C:\Program Files\WireGuard\wireguard.exe /installtunnelservice C:\Users\...\wgwin3-live-2001450207\nhtest0.conf: exit status 1: 2026/08/26 23:55:51 [Error:  Access is denied.] ()
    cleanup Uninstall(WireGuardTunnel$nhtest0) => err=wgwin: uninstalltunnelservice: ... exit status 1: [Error:  Access is denied.] ()
--- FAIL: TestLiveExeServiceInstallAndUninstall (0.07s)
```

Post-run check confirms nothing was left behind (the failure happened before the service was
created, so cleanup had nothing to remove):

```
> sc.exe query "WireGuardTunnel$nhtest0"
[SC] EnumQueryServicesStatus:OpenService FAILED 1060:
The specified service does not exist as an installed service.
```

Everything up to the OS privilege check is real and correct: keypair generation (real
`crypto/rand` X25519), DPAPI persistence, config rendering, `Tunnel.Configure` writing the conf
file, `ExeService.Install`'s name-consistency check, and the actual shell-out to
`wireguard.exe /installtunnelservice <conf>` all ran against the genuine binary. It failed at the
one step that needs OS-level privilege: Windows service creation
(`/installtunnelservice`) requires an elevated token, and this automation session's token is
non-elevated (confirmed above). This is not a code bug — `wireguard.exe` itself refused the
operation and returned a real, specific error (`Access is denied.`), which `ExeService` surfaced
faithfully rather than swallowing or misreporting.

**Rung 2: mechanism proven correct up to the elevation boundary. Service install/uninstall
themselves NOT achieved this session — blocked by a real OS privilege check, not a guess or a
missing feature.**

### The exact command that needs elevation, and what it would prove

```
"C:\Program Files\WireGuard\wireguard.exe" /installtunnelservice <path-to-conf>
```

Run elevated (Administrator), this would create and start a real `WireGuardTunnel$<name>` Windows
service, closing rung 2 fully and unblocking rung 3 (a real handshake needs a running tunnel
service). Per the dispatch's instruction, this is reported rather than worked around — no UAC
bypass or workaround was attempted, since consent must be interactive and forcing it risked
hanging the automation session.

## Rung 3 — real handshake / the named-pipe UAPI question

Not reached — a running tunnel service is a prerequisite, and rung 2 stopped short of creating
one. However, one real, useful data point was gathered on the way, non-elevated:

```
> & 'C:\Program Files\WireGuard\wg.exe' show
(exit=0, empty output — no tunnels running)

> & 'C:\Program Files\WireGuard\wg.exe' show nhtest0 latest-handshakes
wg.exe : Unable to access interface: No such file or directory
(exit=1)
```

`wg.exe show` itself requires no elevation and returns clean, structured output/errors. This
partially de-risks WGWIN-1's flagged "unverified" concern about the Windows handshake-query
mechanism: it does **not** need a hand-rolled named-pipe UAPI client. It's reachable the same way
every other Windows exec-layer command in this codebase is built — shell out via `run.Runner` to
`wg.exe show <iface> latest-handshakes` and parse the output — consistent with how `HandshakeSource`
was always intended to be injected into `Tunnel`. What is still unverified: the actual output
format/units when a real handshake exists (never observed), and confirmation that this genuinely
matches wg's documented `latest-handshakes` semantics under a live peer. That remains a real gap,
not a guess dressed up as done.

**Rung 3: NOT reached. One real finding recorded (elevation-free `wg.exe show` CLI path), not a
handshake.**

## Rung 4 — renter SSH through the gateway (Kelly's ~80%, Windows analogue of orchestrator-live.md)

Not reached, and not reachable on this specific machine in this session for two independent,
verified reasons:

1. **Windows Home has no Hyper-V** (SKU-level, not elevation) — no guest VM can exist here at all,
   regardless of privilege.
2. Even setting (1) aside, rung 4 needs rung 3 (a live tunnel), which needs rung 2's elevation
   wall cleared first.

**Rung 4: NOT reached — blocked transitively, and additionally hard-blocked by SKU on this box.**

## VirtBackendMissing vs Kelly's five conditions — re-examined a third time

| # | Condition | Status after WGWIN-3 |
|---|---|---|
| 1 | Real Hyper-V VM lifecycle proven live | Still not cleared. Unreachable on this specific machine (Home edition, no Hyper-V) — this session cannot clear it regardless of elevation. |
| 2 | Real handshake age from a live tunnel | Still not cleared. Blocked by the elevation wall at rung 2; the query mechanism itself is now better understood (see rung 3) but never exercised against a real handshake. |
| 3 | Real portproxy carrying a real end-to-end connection | Still not cleared — no live tunnel, no portproxy to test yet. |
| 4 | WaitSSHReady succeeding against a real guest | Still not cleared — no guest exists on this SKU. |
| 5 | Guest isolation enforced (live-verified) | Still not cleared — same underlying dependency (a real guest) as #1/#4. |

**None of the five conditions were cleared this session.** What changed is confidence, not
completion: rung 1 (detection/preflight) is now empirically proven correct rather than only
fixture-tested, and rung 2 (service install mechanism) is proven correct up to a named, specific,
reportable OS wall instead of an assumption. `VirtBackendMissing` stays exactly as worded after
WGWIN-2 — "implemented but not yet live-validated" remains the honest description; nothing here
earns it being lifted or softened.

## Top rung reached

**Rung 1 of 4, fully cleared. Rung 2 attempted for real and stopped at a precise, reported OS
privilege wall — not stalled, not worked around.** Rungs 3 and 4 not reached, one blocked
transitively by rung 2 and one additionally hard-blocked by this machine's Windows SKU.

## Cleanup performed

- Deleted the temp state dir used for the live probe (`os.RemoveAll` in the test's own `defer`).
- Confirmed via `sc.exe query` that no `WireGuardTunnel$nhtest0` service exists on this machine.
- No changes made to the founder's own network configuration, services, or interfaces.
- Two throwaway probe test files were added under `agent/internal/wgwin/` and
  `agent/internal/hostreport/` (see below) — not part of the normal suite's required assertions,
  kept because they are exactly the "run it for real" evidence this task exists to produce, and
  because a future host with WireGuard actually installed benefits from having this exercised.
