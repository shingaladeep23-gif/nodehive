# API reference — customer `/v1`

Base URL: `https://api.nodehive.io`. This page documents the customer API
only. Everything the dashboard does goes through these same endpoints.

## Conventions

- JSON request and response bodies; IDs are UUIDs; timestamps are UTC ISO-8601.
- Errors use one envelope everywhere:

```json
{"error": {"code": "quota_exceeded", "message": "instance quota reached; contact hello@nodehive.io to raise it"}}
```

## Authentication

Two ways in:

- **Session cookie** — set by `POST /v1/auth/login`; what the dashboard uses.
- **API key** — send `Authorization: Bearer <token>`. Create keys on the
  dashboard's API-keys page or via `POST /v1/api-keys` (session only). The
  token is shown once at creation; store it yourself.

Creating instances and SSH keys requires a verified email
(`403 email_unverified` otherwise).

## Auth

<!-- endpoint: POST /v1/auth/signup -->
### `POST /v1/auth/signup`

Body: `{"email": "...", "password": "..."}` — password minimum 10 characters.
`201` with `{"id", "email", "email_verified": false}`; a session cookie is set
and a verification email is sent. `409 email_taken` if the address exists.

<!-- endpoint: GET /v1/auth/verify-email -->
### `GET /v1/auth/verify-email?token=...`

Consumes the single-use token from the verification email (24 h validity).
`200 {"status": "verified"}` or `401 unauthorized` if invalid/expired. The
link in the email lands on the dashboard page, which uses the same token.

<!-- endpoint: POST /v1/auth/login -->
### `POST /v1/auth/login`

Body: `{"email", "password"}`. `200 {"status": "ok"}` and sets the session
cookie (30 days). `401 invalid_credential` on a bad pair.

<!-- endpoint: POST /v1/auth/logout -->
### `POST /v1/auth/logout`

Deletes the session. `200 {"status": "ok"}`.

## SSH keys

<!-- endpoint: POST /v1/ssh-keys -->
### `POST /v1/ssh-keys`

Body: `{"name", "public_key"}` — one line, `ssh-ed25519`, `ecdsa-sha2-*`, or
`ssh-rsa`. `201 {"id", "name", "fingerprint"}`. Limit 5 keys per account
(`422 too_many_keys`); the same key twice is `409 duplicate_key`.

<!-- endpoint: GET /v1/ssh-keys -->
### `GET /v1/ssh-keys`

`200` list of `{"id", "name", "fingerprint", "created_at"}`.

<!-- endpoint: DELETE /v1/ssh-keys/{id} -->
### `DELETE /v1/ssh-keys/{id}`

`200 {"status": "deleted"}`. Deleting a key never affects existing instances —
each instance keeps its own copy of the key text from create time.

## API keys

<!-- endpoint: POST /v1/api-keys -->
### `POST /v1/api-keys`

Session only — a request authenticated by an API key gets `403` (keys can't
mint keys). Body: `{"name"}` (optional). `201 {"id", "name", "token"}` — the
only time the token is ever returned.

<!-- endpoint: GET /v1/api-keys -->
### `GET /v1/api-keys`

`200` list of `{"id", "name", "last_used_at", "created_at"}`. Tokens are
never listed.

<!-- endpoint: DELETE /v1/api-keys/{id} -->
### `DELETE /v1/api-keys/{id}`

Revokes the key. `200 {"status": "revoked"}`.

## Instances

<!-- endpoint: POST /v1/instances -->
### `POST /v1/instances`

Body:

```json
{"name": "train-7", "ssh_key_id": "…", "instance_type": "rtx4090.1x", "trusted": false}
```

`name` matches `[a-z0-9-]`, max 63 chars. `instance_type` is optional while a
single class exists. `trusted` (optional, default `false`) places only on hosts
that pass continuous integrity checks and are in good standing. This raises the
bar against a host inspecting a running workload; it does not eliminate it. If
no such host has capacity, the request fails honestly with `no_capacity`.
`201` with the instance detail (below), starting in
`REQUESTED`. `403 quota_exceeded` at your instance limit;
`404 ssh_key_not_found` for a bad key id.

<!-- endpoint: GET /v1/instances -->
### `GET /v1/instances`

`200` list of summary rows:

```json
{"id", "name", "state", "instance_type", "ssh_port", "host_reachable", "created_at"}
```

<!-- endpoint: GET /v1/instances/{id} -->
### `GET /v1/instances/{id}`

`200` detail:

```json
{"id", "name", "state", "error_message", "instance_type", "ssh_port",
 "ssh_command", "image_version", "host_reachable", "host_key_fingerprints",
 "trusted", "data_disk_gb", "created_at", "updated_at"}
```

`ssh_command` is set while RUNNING. `host_key_fingerprints` is the list to
verify on first connect — see [SSH & fingerprints](ssh.md).

<!-- endpoint: DELETE /v1/instances/{id} -->
### `DELETE /v1/instances/{id}`

`202 {"status": "accepted"}`. Destroys the instance and its disk — see
[lifecycle](lifecycle.md) for exact semantics per state (a delete during an
in-flight create/reboot is queued, never lost). `409 already_destroyed` on a
destroyed instance.

<!-- endpoint: POST /v1/instances/{id}/reboot -->
### `POST /v1/instances/{id}/reboot`

Hard reset — try `sudo reboot` in-guest first. Only legal while RUNNING
(`409 not_running` otherwise); `409 command_in_flight` while another operation
is pending. `202 {"status": "accepted"}`.

## Instance types

<!-- endpoint: GET /v1/instance-types -->
### `GET /v1/instance-types`

The canonical availability endpoint:

```json
[{"id": "rtx4090.1x", "gpu_model": "RTX 4090", "vcpus": 28, "ram_mb": 49152,
  "disk_gb": 500, "price_usd_hour": 0.60, "available_count": 3}]
```
