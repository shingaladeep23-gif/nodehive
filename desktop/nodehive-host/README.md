# NodeHive Host (Windows desktop app)

The one app a consumer GPU host downloads from
[nodehive.io/start-hosting](https://nodehive.io/start-hosting/). It is the whole
host client — onboarding, compatibility check, earnings, **thermal auto-shutoff**,
start/stop — and it **bundles the proven Go agent as its privileged engine**
(WireGuard dial-out, Hyper-V DDA GPU passthrough, VM lifecycle). One install,
does everything; the heavy virtualization stays in Go, not JavaScript.

```
electron/         main process (Node): window, tray, agent supervisor, thermal guard, auto-update
  main.ts         hosting state machine + IPC + tray + updater
  preload.ts      contextIsolation-safe bridge exposed as window.nodehive
  agent.ts        spawns/supervises the bundled Go engine; runs the compat check
  thermal.ts      polls GPU (nvidia-smi) + CPU temps -> hot/cool with hysteresis
shared/ipc.ts     the typed IPC contract shared by main + preload + renderer
src/              renderer (React + Tailwind v4), design tokens mirror the website
resources/        the bundled Go binaries go here before packaging (git-ignored)
build/icon.ico    app + installer icon
electron-builder.yml   installer, publisher metadata, signing hooks, R2 publish
```

## Develop

```bash
cd desktop/nodehive-host
npm install
npm run dev          # Vite renderer on :5199 + Electron main (hot UI)
```

Unpackaged, the app looks for the Go binaries in the repo's `bin/` folder, so
`make agent hostcheck` once and you can exercise the real compatibility check.

## Build an installer

`npm run dist` builds the Go engine into `resources/` automatically (via
`npm run build:engine`, which cross-builds `nodehived.exe` +
`nodehive-hostcheck.exe` for Windows and stamps them with the app version), then
compiles the app and packages it:

```bash
cd desktop/nodehive-host
npm install
npm run dist         # -> release/NodeHive-Host-Setup-x64.exe (+ latest.yml)
```

Requires the Go toolchain on PATH; `build:engine` fails with guidance if it's
missing. (`make engine-win` from the repo root is the make-native equivalent.)

## How hosting runs: service (prod) vs console (dev)

The agent needs LocalSystem privileges for Hyper-V/DDA, so in a **packaged**
build the app drives it as a **Windows service**: enrollment writes
`%ProgramData%\NodeHive\agent.yaml` (no UAC — the per-machine installer pre-ACLs
that folder for the user), then a single elevated `nodehived service provision`
installs + starts the service, which registers with the machine-scoped DPAPI
token and hosts. Quitting the app (or closing to tray) leaves the service
running; **Pause** stops it (also elevated). In **dev** (`npm run dev`,
unpackaged) the app instead runs `nodehived` as a console child (no admin), so
the full enroll → register → earnings loop is testable without a service or UAC.

## The "Unknown publisher" warning — the honest version

Two different things are often conflated:

1. **The publisher _name_** shown in Explorer's Properties and installer dialogs.
   This is fixed by metadata — `productName`, `win.publisherName: NodeHive`, and
   the version fields in `electron-builder.yml`. Already done; builds identify as
   **NodeHive**, not "Unknown".

2. **The SmartScreen "Windows protected your PC" prompt.** This is _only_ removed
   by an **Authenticode signature** from a code-signing certificate issued to a
   verified legal entity. Metadata alone cannot remove it. There is no code trick;
   it is a purchase tied to identity. Until a cert exists, builds are unsigned and
   we ship an SHA-256 sidecar so users can verify the download, and the download
   page tells them to click **More info → Run anyway**.

### Wiring a certificate (removes the prompt)

electron-builder signs automatically when it sees the right env vars — no config
change needed:

```powershell
# OV/EV .pfx:
$env:CSC_LINK        = "C:\path\nodehive-codesign.pfx"   # or base64 of the file
$env:CSC_KEY_PASSWORD = "<pfx password>"
npm run dist

# — or Azure Trusted Signing (no hardware token; EV-equivalent reputation):
#   set AZURE_TENANT_ID / AZURE_CLIENT_ID / AZURE_CLIENT_SECRET and uncomment the
#   azureSignOptions block in electron-builder.yml.
```

> EV certificates (or Azure Trusted Signing) earn SmartScreen reputation fastest;
> a standard OV cert works too but may still warn until it accrues reputation.

### SHA-256 (interim + always)

`npm run dist` emits the installer; publish its SHA-256 next to it so users can
verify authenticity regardless of signing:

```powershell
Get-FileHash .\release\NodeHive-Host-Setup-x64.exe -Algorithm SHA256 |
  ForEach-Object { $_.Hash.ToLower() } |
  Out-File .\release\NodeHive-Host-Setup-x64.exe.sha256 -Encoding ascii -NoNewline
```

The website's download page already links to
`releases.nodehive.io/host/latest/NodeHive-Host-Setup-x64.exe.sha256`.

## Publish to Cloudflare R2 (`releases.nodehive.io`)

R2 is S3-compatible; electron-builder publishes installer + `latest.yml` (the
auto-update feed) in one step. Fill the account id + bucket in the `publish`
block of `electron-builder.yml`, then:

```powershell
$env:AWS_ACCESS_KEY_ID     = "<R2 access key id>"
$env:AWS_SECRET_ACCESS_KEY = "<R2 secret>"
npm run publish            # builds, signs (if cert env set), uploads to R2
```

Point a custom domain (`releases.nodehive.io`) at the `nodehive-releases` bucket
so the public download URL and the updater feed resolve. `electron-updater` in
`main.ts` reads `latest.yml` from that same path and self-updates the app.

## Security posture

- `contextIsolation: true`, `nodeIntegration: false`; the renderer only sees the
  allow-listed `window.nodehive` bridge (`preload.ts`).
- Strict CSP in `src/index.html` — no remote code, no inline scripts.
- `openExternal` refuses anything but `https://`.
- The app accepts **no inbound network connections**; the Go engine dials out.
