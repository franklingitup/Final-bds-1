#!/usr/bin/env bash
# restore.sh — Restore a Postgres backup into a scratch/target database.
#
# Usage:
#   ./restore.sh <dump_file> [target_database_url]
#
# Examples:
#   # Restore into a scratch DB for verification:
#   ./restore.sh backups/platform_20261124_120000.dump postgres://localhost/platform_restore_test
#
#   # Restore into the actual database (DESTRUCTIVE — use with caution):
#   ./restore.sh backups/platform_20261124_120000.dump "$DATABASE_URL"
#
# The script:
#   1. Verifies the dump checksum (if .sha256 file exists alongside the dump)
#   2. Creates the target database if it does not exist
#   3. Runs pg_restore
#   4. Verifies row counts post-restore

set -euo pipefail

DUMP_FILE="${1:-}"
TARGET_URL="${2:-${DATABASE_URL:-}}"

if [[ -z "$DUMP_FILE" ]]; then
  echo "Usage: $0 <dump_file> [target_database_url]" >&2
  exit 1
fi

if [[ ! -f "$DUMP_FILE" ]]; then
  echo "ERROR: dump file not found: $DUMP_FILE" >&2
  exit 1
fi

if [[ -z "$TARGET_URL" ]]; then
  echo "ERROR: TARGET_URL (or DATABASE_URL) not set" >&2
  exit 1
fi

# Checksum verification
CHECKSUM_FILE="${DUMP_FILE}.sha256"
if [[ -f "$CHECKSUM_FILE" ]]; then
  echo "[restore] Verifying checksum..."
  sha256sum --check "$CHECKSUM_FILE"
  echo "[restore] Checksum OK."
else
  echo "[restore] WARNING: no checksum file found at ${CHECKSUM_FILE} — skipping verification"
fi

echo "[restore] Restoring ${DUMP_FILE} -> ${TARGET_URL}"
echo "[restore] Started at $(date -u +%Y-%m-%dT%H:%M:%SZ)"

# Create the target database when it does not exist. Keep URL query parameters
# (for example sslmode) on the maintenance connection.
TARGET_URL_BASE="${TARGET_URL%%\?*}"
TARGET_URL_QUERY=""
if [[ "$TARGET_URL" == *"?"* ]]; then
  TARGET_URL_QUERY="?${TARGET_URL#*\?}"
fi
TARGET_DB="${TARGET_URL_BASE##*/}"
ADMIN_URL="${TARGET_URL_BASE%/*}/postgres${TARGET_URL_QUERY}"

if [[ -z "$TARGET_DB" || "$TARGET_DB" == "postgres" ]]; then
  echo "ERROR: refusing to restore into the maintenance database" >&2
  exit 1
fi

if ! psql "$ADMIN_URL" -Atc "SELECT 1 FROM pg_database WHERE datname = :'db_name'" \
    --set=db_name="$TARGET_DB" | grep -qx 1; then
  echo "[restore] Creating target database ${TARGET_DB}..."
  createdb --maintenance-db="$ADMIN_URL" "$TARGET_DB"
fi

# pg_restore with --clean and --if-exists to allow re-running safely
pg_restore \
  --clean \
  --if-exists \
  --no-owner \
  --no-acl \
  --verbose \
  --dbname="$TARGET_URL" \
  "$DUMP_FILE"

echo "[restore] Restore complete. Verifying row counts..."
psql "$TARGET_URL" -c "
  SELECT schemaname, relname AS tablename, n_live_tup::bigint AS rows
  FROM pg_stat_user_tables
  WHERE n_live_tup > 0
  ORDER BY n_live_tup DESC
  LIMIT 20;"

echo "[restore] Done at $(date -u +%Y-%m-%dT%H:%M:%SZ)"
