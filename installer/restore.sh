#!/usr/bin/env bash
# OpenForum restore — rebuild a site from a backup archive.
#
#   ./installer/restore.sh backups/openforum-20260101-120000.tar.gz
#   ./installer/restore.sh <archive> --yes     # skip the confirmation prompt
set -Eeuo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

ARCHIVE="${1:-}"
[[ -n "$ARCHIVE" && -f "$ARCHIVE" ]] || { echo "usage: restore.sh <archive.tar.gz> [--yes]" >&2; exit 2; }
ASSUME_YES="${2:-}"

if [[ -f "$ARCHIVE.sha256" ]]; then
  echo "▸ verifying checksum"
  (cd "$(dirname "$ARCHIVE")" && sha256sum -c "$(basename "$ARCHIVE").sha256") || {
    echo "✗ checksum mismatch — refusing to restore" >&2; exit 1; }
fi

if [[ "$ASSUME_YES" != "--yes" ]]; then
  read -r -p "This overwrites the current database. Continue? [y/N]: " a
  [[ "$a" =~ ^[Yy]$ ]] || { echo "cancelled"; exit 1; }
fi

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
tar -C "$WORK" -xzf "$ARCHIVE"
[[ -f "$WORK/database.sql.gz" ]] || { echo "✗ archive has no database.sql.gz" >&2; exit 1; }

if [[ -f "$WORK/env.backup" && ! -f .env ]]; then
  cp "$WORK/env.backup" .env && echo "  ✓ restored .env"
fi
[[ -f .env ]] || { echo "✗ .env missing" >&2; exit 1; }
set -a; . ./.env; set +a

EDITION="${OF_APP_EDITION:-standard}"
[[ -f "$WORK/edition" ]] && EDITION="$(cat "$WORK/edition")"
COMPOSE=(docker compose -f deploy/compose/base.yml -f "deploy/compose/${EDITION}.yml" --profile "$EDITION")

echo "▸ stopping api so nothing writes mid-restore"
"${COMPOSE[@]}" stop api || true

echo "▸ recreating the database"
"${COMPOSE[@]}" exec -T postgres psql -U "${POSTGRES_USER:-openforum}" -d postgres -v ON_ERROR_STOP=1 \
  -c "DROP DATABASE IF EXISTS \"${POSTGRES_DB:-openforum}\";" \
  -c "CREATE DATABASE \"${POSTGRES_DB:-openforum}\";"

echo "▸ loading the dump"
gunzip -c "$WORK/database.sql.gz" | "${COMPOSE[@]}" exec -T postgres \
  psql -U "${POSTGRES_USER:-openforum}" -d "${POSTGRES_DB:-openforum}" -v ON_ERROR_STOP=1 >/dev/null

if [[ -d "$WORK/data" ]]; then
  echo "▸ restoring uploads"
  "${COMPOSE[@]}" cp "$WORK/data" "api:/app" >/dev/null 2>&1 || echo "  ! could not copy uploads"
fi

echo "▸ starting api"
"${COMPOSE[@]}" up -d

echo "✓ restore finished — check http://localhost:${HTTP_PORT:-8080}/api/v1/healthz"
