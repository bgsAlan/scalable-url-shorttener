#!/usr/bin/env bash
set -euo pipefail

# Safe PostgreSQL restore script with SHA-256 verification.
if [ $# -lt 1 ]; then
  echo "Usage: $0 <path-to-backup.dump>"
  exit 1
fi

DUMP_FILE="$1"
CONTAINER_NAME="${CONTAINER_NAME:-urlshortener_pg}"
DB_USER="${DB_USER:-app_user}"
DB_NAME="${DB_NAME:-urlshortener}"

if [ ! -f "$DUMP_FILE" ]; then
  echo "[restore] File not found: $DUMP_FILE"
  exit 1
fi

if [ -f "${DUMP_FILE}.sha256" ]; then
  echo "[restore] Verifying checksum..."
  sha256sum -c "${DUMP_FILE}.sha256"
fi

echo "[restore] Restoring ${DUMP_FILE} into ${DB_NAME} (${CONTAINER_NAME})..."
docker exec -i "$CONTAINER_NAME" pg_restore -U "$DB_USER" -d "$DB_NAME" --clean --if-exists --no-owner < "$DUMP_FILE"
echo "[restore] Completed successfully."
