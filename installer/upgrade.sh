#!/usr/bin/env bash
# OpenForum upgrade — pull, rebuild, migrate, and keep a rollback point.
#
#   ./installer/upgrade.sh                    # upgrade in place (current edition)
#   ./installer/upgrade.sh --edition pro      # switch edition at the same time
#   ./installer/upgrade.sh --tag v1.2.0       # pin a release tag
#   ./installer/upgrade.sh --check            # only report what would change
set -Eeuo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

EDITION=""
TAG=""
CHECK_ONLY=0
BACKUP_FIRST=1

while [[ $# -gt 0 ]]; do
  case "$1" in
    --edition) EDITION="${2:-}"; shift 2 ;;
    --tag) TAG="${2:-}"; shift 2 ;;
    --check) CHECK_ONLY=1; shift ;;
    --no-backup) BACKUP_FIRST=0; shift ;;
    -h|--help)
      sed -n '2,9p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done

[[ -f .env ]] || { echo "✗ .env missing — run installer/install.sh first" >&2; exit 1; }
set -a; . ./.env; set +a

if [[ -z "$EDITION" ]]; then
  EDITION="${OF_APP_EDITION:-standard}"
  # Edition is recorded by the compose overlay on first install.
  if [[ -f .run/edition ]]; then EDITION="$(cat .run/edition)"; fi
fi
mkdir -p .run

COMPOSE=(docker compose -f deploy/compose/base.yml -f "deploy/compose/${EDITION}.yml" --profile "$EDITION")

echo "▸ edition: $EDITION"
"${COMPOSE[@]}" ps || true

if [[ $CHECK_ONLY -eq 1 ]]; then
  echo "▸ images currently in use:"
  "${COMPOSE[@]}" images || true
  echo "▸ would rebuild: api, ai and the web bundle"
  exit 0
fi

if [[ $BACKUP_FIRST -eq 1 ]]; then
  echo "▸ creating a safety backup"
  ./installer/backup.sh || { echo "✗ backup failed — aborting upgrade" >&2; exit 1; }
fi

# Remember what we are leaving behind so rollback has a target.
PREV="$(git -C "$ROOT_DIR" rev-parse --short HEAD 2>/dev/null || echo unknown)"
echo "$PREV" > .run/previous-revision
echo "$EDITION" > .run/edition

if [[ -n "$TAG" ]]; then
  echo "▸ checking out $TAG"
  git fetch --tags --depth 1 origin "refs/tags/${TAG}:refs/tags/${TAG}" 2>/dev/null || true
  git checkout -q "$TAG"
else
  echo "▸ pulling latest main"
  git pull --ff-only 2>/dev/null || echo "  ! not a git checkout, using files on disk"
fi

echo "▸ rebuilding images"
"${COMPOSE[@]}" build api ai

echo "▸ recreating containers (migrations run on boot)"
"${COMPOSE[@]}" up -d --remove-orphans

echo "▸ waiting for health"
for i in $(seq 1 90); do
  if curl -fsS "http://127.0.0.1:${HTTP_PORT:-8080}/api/v1/healthz" >/dev/null 2>&1; then
    echo "  ✓ healthy"
    break
  fi
  sleep 2
done

echo "▸ smoke check"
curl -fsS "http://127.0.0.1:${HTTP_PORT:-8080}/api/v1/healthz" | head -c 300; echo

cat <<DONE

✓ Upgraded to ${TAG:-latest} (edition ${EDITION}).
  Roll back with: ./installer/rollback.sh
DONE
