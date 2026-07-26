# NodeHive on Supabase (managed Postgres)

**Supabase is Postgres.** NodeHive's control plane (`nodehive-api`) talks to it
with the same pgx connection it always used — no code changed to "move to
Supabase", only the `NH_DSN` connection string. You get managed hosting, backups,
and no Postgres to operate.

Project: **NodeHIve** · ref `pamcagyfwqrssbvaxezd` · region ap-southeast-1 · Postgres 17.

## What was provisioned (2026-07-24)

- All **16 repo migrations** (`migrations/0001…0016`) applied to the Supabase DB
  (23 tables, incl. the `rtx4090.1x` seed + the 9-class catalog, and all four
  partial-unique constraints).
- The app's own `public.schema_migrations` table was populated with those 16
  filenames, so `nodehive-api` sees the schema as already-applied and **no-ops**
  its boot-time migrator (it will still auto-apply any *future* migration file).
- **Security lockdown:** every `public` table has RLS enabled (no policies) and
  the `anon`/`authenticated` roles have had their grants revoked. The control
  plane connects as the `postgres` owner, which **bypasses RLS**, so it is
  unaffected — but Supabase's auto REST API (PostgREST) can read/write **nothing**.
  Verified: `has_table_privilege('anon','public.accounts','SELECT') = false`.
  The remaining `rls_enabled_no_policy` advisories are INFO-level and expected for
  a service-owned schema that is never meant to be reached via PostgREST.

## Connecting the control plane

Set `NH_DSN` in `/etc/nodehive/api.env` (see `api.env.example`). Use the
**Session pooler** string from Supabase → Project Settings → Database:

```
postgresql://postgres.pamcagyfwqrssbvaxezd:<DB_PASSWORD>@<session-pooler-host>:5432/postgres?sslmode=require
```

- **Session pooler (:5432)** is recommended: IPv4-friendly and compatible with
  pgx's prepared statements.
- The **direct** host `db.pamcagyfwqrssbvaxezd.supabase.co:5432` is IPv6-only.
- **Do not** use the **transaction** pooler (:6543) — it breaks pgx prepared
  statements unless you disable statement caching.

## Future schema changes

Migrations stay additive-only (expand/contract). Two equivalent ways to apply a
new `migrations/00NN_*.sql`:

1. **Automatic (preferred):** ship it in the release; `nodehive-api` applies it on
   boot via its own migrator (records it in `public.schema_migrations`).
2. **Manual:** apply it to Supabase directly (dashboard SQL editor or the Supabase
   MCP `apply_migration`), then `INSERT` its filename into `public.schema_migrations`
   so the app's migrator doesn't try to re-run it.

Keep both trackers in sync: our app reads `public.schema_migrations`; Supabase's
dashboard reads its own `supabase_migrations.schema_migrations`.

## Tests are deliberately NOT on Supabase

The E2E + load harness (`desktop/nodehive-host/tests`, `qa/e2e`) spins up a
throwaway **local** `postgres:16` container and `DROP SCHEMA`s it between runs.
That isolation is the whole point — never point the test harness at the shared
Supabase project, or a run will wipe it. Production and dev use Supabase; CI uses
ephemeral local Postgres.
