#!/usr/bin/env bash
# NodeHive hourly backup (T25). pg_dump -Fc -> integrity gate -> age-encrypt
# (founder PUBLIC key; private key NEVER on this VPS) -> rclone to R2 -> dead-man
# ping -> prune local. R2 retention is bucket-side lifecycle (48h/30d/12mo).
# Env (from /etc/nodehive/api.env): AGE_PUBKEY, HC_BACKUP_URL, rclone remote `r2`.
set -euo pipefail
DIR=/var/backups/nodehive
TS="$(date -u +%Y%m%dT%H%M%SZ)"
HOUR="$(date -u +%H)"; DAY="$(date -u +%d)"
DUMP="$DIR/nodehive-$TS.dump"; ENC="$DUMP.age"
mkdir -p "$DIR"

# 1. dump (custom format)
pg_dump -Fc nodehive > "$DUMP"

# 2. INTEGRITY GATE — abort before anything leaves the box (no ping -> alert fires)
pg_restore --list "$DUMP" >/dev/null || { echo "FAIL: integrity gate"; exit 1; }

# 3. encrypt to the founder age PUBLIC key
age -r "$AGE_PUBKEY" -o "$ENC" "$DUMP"
shred -u "$DUMP" 2>/dev/null || rm -f "$DUMP"   # keep only the encrypted copy at rest

# 4. ship to R2 (private bucket, separate token); daily/monthly copies
rclone copyto "$ENC" "r2:nodehive-backups/pg/hourly/$(basename "$ENC")"
[ "$HOUR" = 00 ] && rclone copyto "$ENC" "r2:nodehive-backups/pg/daily/$(basename "$ENC")" || true
[ "$HOUR" = 00 ] && [ "$DAY" = 01 ] && rclone copyto "$ENC" "r2:nodehive-backups/pg/monthly/$(basename "$ENC")" || true

# 5. dead-man ping (absence -> alert within the hour, R-36)
[ -n "${HC_BACKUP_URL:-}" ] && curl -fsS -m 10 "$HC_BACKUP_URL" >/dev/null || true

# 6. prune local copies >48h (R2 prune is bucket lifecycle)
find "$DIR" -name '*.age' -mtime +2 -delete
echo "backup ok: $(basename "$ENC")"
