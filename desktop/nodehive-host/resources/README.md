# Bundled engine binaries

electron-builder copies everything in this folder to `resources/engine/` inside
the installed app (see `extraResources` in `electron-builder.yml`). The Electron
main process spawns them as the privileged datapath engine.

Drop the two Windows binaries here before `npm run dist`:

| File                     | Built from                      | Role                                            |
| ------------------------ | ------------------------------- | ----------------------------------------------- |
| `nodehived.exe`          | `./agent/cmd/nodehived`         | the agent: dial-out, Hyper-V DDA passthrough, VM |
| `nodehive-hostcheck.exe` | `./agent/cmd/nodehive-hostcheck` | read-only compatibility check (`--json`)        |

`nodehived.exe --version` and `nodehive-hostcheck.exe --json` are the two verbs
the desktop app calls. These are intentionally **git-ignored** — they're build
outputs, not source. CI (or your release script) builds them from the Go tree and
copies them in as a pre-`dist` step:

```bash
GOOS=windows GOARCH=amd64 go build -ldflags "-s -w" -o bin/nodehived.exe          ./agent/cmd/nodehived
GOOS=windows GOARCH=amd64 go build -ldflags "-s -w" -o bin/nodehive-hostcheck.exe ./agent/cmd/nodehive-hostcheck
cp bin/nodehived.exe bin/nodehive-hostcheck.exe desktop/nodehive-host/resources/
```

In `npm run dev` (unpackaged) the app falls back to the repo's `bin/` directory,
so you don't need to copy anything for local UI work.
