# NodeHive control-plane deploy (T23/T24)

VPS, Ubuntu 24.04: `caddy(443,TLS) → 127.0.0.1:8080 nodehive-api → Supabase (managed Postgres)`.
Releases under `/opt/nodehive/releases/<sha>` with a `current` symlink; rollback = symlink flip.

The database is **Supabase** — managed Postgres, so `nodehive-api` connects to it
with an unchanged connection string. No local Postgres to install, patch, or back
up. See `SUPABASE.md` for how the schema was applied and how future migrations run.

## One-time setup
- `useradd -r -s /usr/sbin/nologin nodehive`; `mkdir -p /opt/nodehive/releases /var/log/nodehive`.
- **Database:** already provisioned in Supabase (project `pamcagyfwqrssbvaxezd`, region
  ap-southeast-1). Grab the **Session pooler** connection string from Supabase →
  Project Settings → Database, with your DB password.
- `/etc/nodehive/api.env` (chmod 600): copy `api.env.example` and fill the `[SECRET]`
  values — most importantly `NH_DSN` (the Supabase connection string) and SMTP.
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
