# NodeHive Host Compatibility app (`nodehive-hostapp`)

A single `.exe` a prospective GPU host runs to see whether their Windows PC can
serve NodeHive (a whole, dedicated GPU via Hyper-V DDA) — and, if not, the exact
step-by-step fixes. It is the desktop shell over the `gpudetect` engine.

## What it does — and does not do (safe on any PC)

- **Read-only.** It only *queries* the machine (PowerShell CIM, `nvidia-smi -q`,
  `Get-VMHostAssignableDevice`). It writes **nothing** to disk or the registry and
  changes no settings. "Save report" is an ordinary browser download you trigger.
- **No admin.** Ships with an `asInvoker` manifest — it never requests elevation
  or triggers a UAC prompt. (Running it *as* admin only makes the Hyper-V/IOMMU
  read more definitive; it is never required.)
- **Loopback only.** The UI is served on `127.0.0.1` on an OS-chosen free port, so
  Windows Firewall shows **no inbound prompt** and nothing is exposed to the network.
- **Cross-origin safe.** The local server validates the `Host` header (defeats DNS
  rebinding) and requires a random per-session token on every `/api/*` call, with a
  strict Content-Security-Policy. A malicious website cannot read your hardware info.
- **No leftover process.** When you close the window the app exits immediately
  (`sendBeacon`), with a heartbeat fallback that shuts the server down within ~90s
  if the browser is hard-killed. Nothing lingers in the background.
- **No console window.** Built for the GUI subsystem, so double-clicking it does not
  flash a black console; it just opens the compatibility window in your browser.

## Verdicts

- **READY** — can serve GPU instances now.
- **NEEDS SETUP** — a few guided steps (Windows Pro, enable Hyper-V, a BIOS toggle,
  a host-display fallback, or the one-step consumer-GeForce passthrough unlock) get
  there. The app shows a numbered "How to get this machine ready" guide.
- **REJECT** — only when there is no discrete GPU at all to dedicate.

Exit codes (for the `--json` mode and the `nodehive-hostcheck` CLI): READY=0,
NEEDS_SETUP=2, REJECT=3, error=1.

## The one thing we can't fix in code: SmartScreen (unsigned)

Because the binary is **not code-signed**, the first time it is downloaded and run
Windows SmartScreen may say *"Windows protected your PC / unknown publisher"*. This
is expected for any unsigned executable and does **not** mean the app is unsafe.
Click **More info → Run anyway**. On Windows 11 with *Smart App Control* enabled,
unsigned apps can be blocked outright until they build reputation.

The only real fix is an Authenticode **code-signing certificate** (a purchase; a
standard cert now builds SmartScreen reputation as well as EV). That is a business
decision tracked separately — see `design/execution/m4a-hostapp-plan.md`. Until then:

- Verify the download with its published **SHA-256** before running. `make hostapp`
  writes `bin/nodehive-hostapp.exe.sha256` next to the binary; publish both together.
  A user checks it in PowerShell (no install needed):

  ```powershell
  (Get-FileHash .\nodehive-hostapp.exe -Algorithm SHA256).Hash
  # compare, case-insensitively, to the hash in nodehive-hostapp.exe.sha256
  ```

- For scripting/automation, prefer the console tool **`nodehive-hostcheck`** (same
  engine, console subsystem, captures stdout cleanly) over `nodehive-hostapp --json`.

## Build

```
make hostapp     # -> bin/nodehive-hostapp.exe  (GOOS=windows, -H windowsgui)
```

The app icon + version metadata + manifest come from the checked-in
`resource_windows_amd64.syso`. To regenerate it after changing the mark or version:

```
go run dev/icon/genicon.go agent/cmd/nodehive-hostapp/icon.ico
go run dev/icon/gensyso.go agent/cmd/nodehive-hostapp/icon.ico agent/cmd/nodehive-hostapp/resource_windows_amd64.syso
```

Both generators are pure stdlib (no external tools), so the build is reproducible.
