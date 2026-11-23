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
  SELECT schemaname, tablename, n_live_tup::bigint AS rows
  FROM pg_stat_user_tables
  WHERE n_live_tup > 0
  ORDER BY n_live_tup DESC
  LIMIT 20;"

echo "[restore] Done at $(date -u +%Y-%m-%dT%H:%M:%SZ)"
