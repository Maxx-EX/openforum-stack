#!/usr/bin/env bash
# OpenForum backup — database dump + uploads + configuration in one archive.
#
#   ./installer/backup.sh                 # writes backups/openforum-<ts>.tar.gz
#   ./installer/backup.sh --dir /mnt/bak  # custom destination
#   ./installer/backup.sh --db-only       # skip uploads (fast, small)
set -Eeuo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"
[[ -f .env ]] || { echo "✗ .env missing" >&2; exit 1; }
set -a; . ./.env; set +a

OUT_DIR="$ROOT_DIR/backups"
DB_ONLY=0
while [[ $# -gt 0 ]]; do
  case "$1" in
    --dir) OUT_DIR="${2:-}"; shift 2 ;;
    --db-only) DB_ONLY=1; shift ;;
    -h|--help) sed -n '2,7p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done

TS="$(date +%Y%m%d-%H%M%S)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
mkdir -p "$OUT_DIR"
ARCHIVE="$OUT_DIR/openforum-${TS}.tar.gz"

COMPOSE=(docker compose -f deploy/compose/base.yml -f "deploy/compose/${OF_APP_EDITION:-standard}.yml")

echo "▸ dumping database"
"${COMPOSE[@]}" exec -T postgres \
  pg_dump --no-owner --no-privileges -U "${POSTGRES_USER:-openforum}" "${POSTGRES_DB:-openforum}" \
  | gzip -9 >"$WORK/database.sql.gz"

echo "▸ copying configuration"
cp .env "$WORK/env.backup" 2>/dev/null || true
cp -a editions "$WORK/editions" 2>/dev/null || true
[[ -f .run/edition ]] && cp .run/edition "$WORK/edition" || true

if [[ $DB_ONLY -eq 0 ]]; then
  echo "▸ archiving uploads"
  "${COMPOSE[@]}" cp "api:/app/data" "$WORK/data" >/dev/null 2>&1 \
    || echo "  ! uploads volume unavailable — continuing with database only"
fi

cat >"$WORK/manifest.txt" <<MANIFEST
openforum-backup
created_at=${TS}
edition=${OF_APP_EDITION:-standard}
site_url=${SITE_URL:-}
db_only=${DB_ONLY}
MANIFEST

tar -C "$WORK" -czf "$ARCHIVE" .
sha256sum "$ARCHIVE" >"$ARCHIVE.sha256"

echo "✓ $ARCHIVE"
echo "  $(du -h "$ARCHIVE" | cut -f1) · checksum written to $(basename "$ARCHIVE").sha256"
echo "  restore with: ./installer/restore.sh $ARCHIVE"
