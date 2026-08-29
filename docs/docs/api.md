# API reference — customer `/v1`

Base URL: `https://api.nodehive.io`. This page documents the customer API
only. Everything the dashboard does goes through these same endpoints.

A machine-readable [OpenAPI 3.1 spec](openapi.yaml) is kept in lockstep with
this page (CI enforces it).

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

<!-- endpoint: GET /v1/me -->
### `GET /v1/me`

Session probe for the console SPA. Anonymous callers get `200
{"authenticated": false}` (never `401`), so client-side auth checks stay
quiet. Authenticated: `200`:

```json
{"authenticated": true, "account_id", "email", "is_admin", "role", "email_verified"}
```

<!-- endpoint: DELETE /v1/account -->
### `DELETE /v1/account`

Permanently erase your account (GDPR right-to-erasure). Body
`{"confirm": "delete my account"}` (exact). Dashboard session only. Your
instances are destroyed, your hosts retired, and all credentials and personal
details removed. Billing records (invoices, payouts) are kept as required for
financial/legal compliance, under an anonymized account. `200 {"status":
"deleted"}`; the session ends immediately.

<!-- endpoint: POST /v1/account/password -->
### `POST /v1/account/password`

Change your password and revoke all other sessions. Dashboard session only (API
keys cannot change passwords). Body: `{"current_password": "...",
"new_password": "..."}` — new password minimum 10 characters. Verifies the
current password first. On success, every OTHER session on the account is
destroyed server-side (the caller's session is spared) and the thief is evicted.
`200 {"status": "password_changed", "other_sessions_revoked": N}`. `401
invalid_credential` if current password is wrong.

<!-- endpoint: DELETE /v1/account/sessions -->
### `DELETE /v1/account/sessions`

Emergency button: revoke every session on this account except your own. No
password required. Dashboard session only (API keys cannot revoke sessions —
use `DELETE /v1/api-keys/{id}` to revoke a specific key). `200`:

```json
{"status": "revoked", "sessions_revoked": N, "api_keys_still_active": N}
```

Use this if you think someone else is logged into your account. All other
devices are signed out immediately; API keys remain active until explicitly
revoked.

## Device authorization

Signs a device (e.g. the NodeHive host app) into your account without your
password ever entering it: the app shows a pairing code, you approve it in
your browser, and the app receives its own API key.

<!-- endpoint: POST /v1/auth/device/start -->
### `POST /v1/auth/device/start`

No body, no auth. `201`:

```json
{"device_code": "nh_device_…", "user_code": "ABCD-EFGH",
 "verification_uri": "https://nodehive.io/activate", "interval": 10, "expires_in": 900}
```

Show `user_code` to the user and send them to `verification_uri`. Keep
`device_code` on the device — it is the poll secret, never shown.

<!-- endpoint: POST /v1/auth/device/token -->
### `POST /v1/auth/device/token`

Body `{"device_code": "nh_device_…"}`, polled every `interval` seconds.
`202 {"status": "authorization_pending"}` until approval; then — exactly once —
`200 {"token": "nh_live_…", "api_key_id": "…"}`. `403` if denied,
`410` once expired or already used, `404` for an unknown code.

<!-- endpoint: POST /v1/auth/device/approve -->
### `POST /v1/auth/device/approve`

Body `{"user_code": "ABCD-EFGH"}`. Dashboard session only (like API-key
creation — an API key cannot mint sibling keys). `200 {"status": "approved"}`;
`404` if the code is unknown, expired, or already handled. The `/activate`
page is the browser front end for this call.

## Hosts (earn with your machine)

Enroll your own machine as a NodeHive host. New hosts start in review: they
appear as `DRAINING` and receive no workloads until we approve them.

<!-- endpoint: POST /v1/hosts -->
### `POST /v1/hosts`

Body:

```json
{"name": "my-gaming-rig", "gpu_model": "RTX 4090"}
```

`name` matches `[a-z0-9-]`, max 63 chars; `gpu_model` is optional and
descriptive (the agent reports the authoritative inventory when it enrolls).
`201 {"host_id", "enrollment_token"}` — the token is shown once, expires in
72 hours, and is what you give the host agent. `403 quota_exceeded` at your
host limit; `409` for a duplicate name.

<!-- endpoint: GET /v1/hosts -->
### `GET /v1/hosts`

`200` list of your hosts:

```json
{"id", "name", "status", "agent_version", "last_heartbeat_at",
 "host_reachable", "active_instances", "created_at"}
```

<!-- endpoint: GET /v1/hosts/{id} -->
### `GET /v1/hosts/{id}`

`200` the same shape as the list row. `404` for hosts you do not own.

<!-- endpoint: DELETE /v1/hosts/{id} -->
### `DELETE /v1/hosts/{id}`

Retires the host and revokes its credentials. `409 has_active_instances`
while instances are on it; `409` while it is `ONLINE` (contact
hello@nodehive.io to drain it first). `200 {"status": "retired"}`.

<!-- endpoint: GET /v1/hosts/{id}/earnings -->
### `GET /v1/hosts/{id}/earnings`

Your weekly earnings for one of your hosts. `200`:

```json
{"host_id", "host_share_pct", "total_share_usd",
 "weeks": [{"period_start", "period_end", "gpu_seconds", "gross_usd", "host_share_usd"}]}
```

`host_share_usd` is your cut (`host_share_pct`) of the GPU-time your host served,
net of any hours the host was unreachable. `404` for hosts you don't own.

<!-- endpoint: PUT /v1/hosts/{id}/availability -->
### `PUT /v1/hosts/{id}/availability`

Set when your host serves (all times UTC). Body:

```json
{"windows": [{"dow": 1, "start": "20:00", "end": "23:59"}]}
```

`dow` is 0–6 (Sunday–Saturday); each window needs `end` > `start`. Send `null`
(or an empty body) to be available **always**; send `{"windows": []}` to
**pause** (serve nothing). Outside a window your host takes no new instances;
running instances are not interrupted. `200 {"status": "updated"}`; `404` for
hosts you don't own.

## Money

<!-- endpoint: GET /v1/billing -->
### `GET /v1/billing`

Your billing view. `200`:

```json
{"credit_balance_usd", "month_to_date_usd", "spend_cap_usd",
 "invoices": [{"period_start", "period_end", "gross_usd", "credits_applied_usd", "net_usd", "status"}]}
```

Invoices are weekly; `net_usd` is `gross_usd` minus any prepaid credit applied.
You are never charged for time a host was unreachable, or for boot time before
your instance is RUNNING.

<!-- endpoint: POST /v1/billing/topup -->
### `POST /v1/billing/topup`

Mint a payment order to add credit to your account. Requires verified email
(`403 email_unverified` otherwise). Body: `{"amount": 50}` — amount is in your
account's billing currency (USD or INR); no currency conversion occurs.
Alternatively, `{"amount_usd": 50}` is accepted for backward compatibility
(same field). The currency is determined from your account settings.

Returns payment details for checkout:

```json
{"payment_id": "...", "order_id": "...",
 "amount": 50, "amount_minor": 5000, "currency": "USD",
 "key_id": "pk_live_..."}
```

The credit is NOT granted here—it is granted only when the payment gateway's
signed webhook confirms capture. If you abort or your payment fails, nothing is
charged and no credit appears. Use `GET /v1/billing` to check your balance
after payment completes. `503 payments_unavailable` if payments are not yet
enabled.

<!-- endpoint: PUT /v1/billing/spend-cap -->
### `PUT /v1/billing/spend-cap`

Body `{"cap_usd": 50}` sets a monthly cap; `{"cap_usd": null}` removes it. Once
this month's metered usage reaches the cap, new instances are refused with
`spend_cap_reached` (running instances are not interrupted). `200 {"spend_cap_usd"}`.

<!-- endpoint: PUT /v1/payout-account -->
### `PUT /v1/payout-account`

Where your host earnings are paid. Body `{"method": "wise", "details": {…}}`;
`method` is one of `razorpayx`, `wise`, `mor`, `manual`. `200 {"method", "verified"}`
(`verified` becomes true after KYC review).

<!-- endpoint: GET /v1/payouts -->
### `GET /v1/payouts`

Your weekly payout records. `200` list of
`{"period_start", "period_end", "amount_usd", "status", "hold_reason", "paid_at"}`.
`status` is `PENDING`, `HELD` (e.g. a host under review), `PAID`, or `FAILED`.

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

<!-- endpoint: GET /v1/instances/{id}/sessions -->
### `GET /v1/instances/{id}/sessions`

Your connection history for this instance — when you connected, when you
disconnected, and for how long. `200`:

```json
{"instance_id", "total_connected_seconds",
 "sessions": [{"started_at", "ended_at", "duration_seconds", "active", "bytes_in", "bytes_out", "source"}]}
```

`active` is true while a session is open; `source` is a privacy-preserving hash
of the connecting IP (never the raw address). `404` for instances you don't own.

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
