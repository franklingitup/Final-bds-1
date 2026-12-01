#!/usr/bin/env bash
# backup.sh — Postgres backup with retention.
#
# Usage:
#   ./backup.sh                         # Uses DATABASE_URL from environment
#   DATABASE_URL=postgres://... ./backup.sh
#
# Environment variables:
#   DATABASE_URL     Postgres connection string (required)
#   BACKUP_DIR       Directory to write backups (default: ./backups)
#   RETENTION_DAYS   Number of days to keep backups (default: 30)
#
# Output:
#   $BACKUP_DIR/platform_<YYYYMMDD_HHMMSS>.dump   (custom format, compressed)
#   $BACKUP_DIR/platform_<YYYYMMDD_HHMMSS>.sha256 (checksum)

set -euo pipefail

BACKUP_DIR="${BACKUP_DIR:-./backups}"
RETENTION_DAYS="${RETENTION_DAYS:-30}"
TIMESTAMP=$(date +%Y%m%d_%H%M%S)
DUMP_FILE="${BACKUP_DIR}/platform_${TIMESTAMP}.dump"
CHECKSUM_FILE="${DUMP_FILE}.sha256"

if [[ -z "${DATABASE_URL:-}" ]]; then
  echo "ERROR: DATABASE_URL is not set" >&2
  exit 1
fi

mkdir -p "$BACKUP_DIR"

echo "[backup] Starting pg_dump at $(date -u +%Y-%m-%dT%H:%M:%SZ)"
pg_dump \
  --format=custom \
  --compress=9 \
  --no-owner \
  --no-acl \
  --file="$DUMP_FILE" \
  "$DATABASE_URL"

echo "[backup] Computing checksum..."
sha256sum "$DUMP_FILE" > "$CHECKSUM_FILE"
echo "[backup] Written: $DUMP_FILE"
echo "[backup] SHA256: $(cat "$CHECKSUM_FILE")"

# Row count verification (quick sanity check)
echo "[backup] Row counts:"
psql "$DATABASE_URL" -c "
  SELECT schemaname, relname AS tablename, n_live_tup::bigint AS rows
  FROM pg_stat_user_tables
  ORDER BY n_live_tup DESC
  LIMIT 20;" 2>/dev/null || echo "  (psql not available for row count — skip)"

# Apply retention policy
echo "[backup] Applying ${RETENTION_DAYS}-day retention to ${BACKUP_DIR}..."
find "$BACKUP_DIR" -name "platform_*.dump" -mtime +${RETENTION_DAYS} -print -delete
find "$BACKUP_DIR" -name "platform_*.dump.sha256" -mtime +${RETENTION_DAYS} -print -delete

echo "[backup] Done. $(find "$BACKUP_DIR" -name "platform_*.dump" | wc -l) backups retained."
