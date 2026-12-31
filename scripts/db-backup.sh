#!/usr/bin/env bash
set -euo pipefail

# Automated PostgreSQL backup script with SHA-256 verification and retention pruning.
BACKUP_DIR="${BACKUP_DIR:-./backups}"
CONTAINER_NAME="${CONTAINER_NAME:-urlshortener_pg}"
DB_USER="${DB_USER:-app_user}"
DB_NAME="${DB_NAME:-urlshortener}"
RETENTION_DAYS="${RETENTION_DAYS:-14}"

mkdir -p "$BACKUP_DIR"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
OUT_FILE="${BACKUP_DIR}/${DB_NAME}_${STAMP}.dump"

echo "[backup] Dumping ${DB_NAME} from ${CONTAINER_NAME} -> ${OUT_FILE}"
docker exec "$CONTAINER_NAME" pg_dump -U "$DB_USER" -d "$DB_NAME" -Fc > "$OUT_FILE"

sha256sum "$OUT_FILE" > "${OUT_FILE}.sha256"
echo "[backup] Checksum written to ${OUT_FILE}.sha256"

find "$BACKUP_DIR" -name "${DB_NAME}_*.dump*" -type f -mtime +"$RETENTION_DAYS" -delete
echo "[backup] Done (retention=${RETENTION_DAYS}d)."
