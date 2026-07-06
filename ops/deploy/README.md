# NodeHive control-plane deploy (T23/T24)

CX32 VPS, Ubuntu 24.04: `caddy(443,TLS) → 127.0.0.1:8080 nodehive-api → Postgres 16 (localhost)`.
Releases under `/opt/nodehive/releases/<sha>` with a `current` symlink; rollback = symlink flip.

## One-time setup
- `useradd -r -s /usr/sbin/nologin nodehive`; `mkdir -p /opt/nodehive/releases /var/log/nodehive`.
- Postgres 16 localhost-only; create the `nodehive` db + role.
- `/etc/nodehive/api.env` (chmod 600):
  ```
  NH_DSN=postgres://nodehive@/nodehive            # unix socket / peer auth
  NH_ADDR=127.0.0.1:8080
  NH_MIGRATIONS_DIR=/opt/nodehive/current/migrations
  NH_GATEWAY_HOST=gw.nodehive.io
  NH_BASE_URL=https://api.nodehive.io
  NH_COOKIE_SECURE=true
  NH_MAIL_FILE=/var/log/nodehive/mail.log
  ```
- `cp nodehive-api.service /etc/systemd/system/ && systemctl enable nodehive-api`.
- `cp Caddyfile /etc/caddy/Caddyfile` (set `NODEHIVE_API_FQDN`); `systemctl reload caddy`.

## Deploy / rollback
- Deploy: CI stages `build/<sha>` → `/opt/nodehive/releases/<sha>` (forced-command deploy key),
  then `ops/deploy/deploy.sh <sha>` (atomic flip + restart + `/healthz` smoke + prune to 5).
  Prod is `workflow_dispatch` via a protected GitHub environment with a required reviewer (T24).
- Rollback (< 60 s): `ops/deploy/rollback.sh` (flip to `.previous` + restart + smoke).
- Migrations are **additive-only** (expand/contract); `nodehive-api` applies them on startup, so
  the previous binary runs against the current schema — rollback never touches the DB.

Staging = the same unit/Caddyfile with `api.staging.nodehive.io`; nightly full-path check; silence
> 3 days is itself an alert (R-36).
