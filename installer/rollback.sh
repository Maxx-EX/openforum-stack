#!/usr/bin/env bash
# OpenForum rollback — return to the revision recorded before the last upgrade.
#
#   ./installer/rollback.sh            # back to .run/previous-revision
#   ./installer/rollback.sh --tag v1.1.0
set -Eeuo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

TAG=""
[[ "${1:-}" == "--tag" ]] && TAG="${2:-}"
if [[ -z "$TAG" ]]; then
  [[ -f .run/previous-revision ]] || { echo "✗ no rollback point recorded" >&2; exit 1; }
  TAG="$(cat .run/previous-revision)"
fi
[[ -f .env ]] || { echo "✗ .env missing" >&2; exit 1; }
set -a; . ./.env; set +a

EDITION="${OF_APP_EDITION:-standard}"
[[ -f .run/edition ]] && EDITION="$(cat .run/edition)"
COMPOSE=(docker compose -f deploy/compose/base.yml -f "deploy/compose/${EDITION}.yml" --profile "$EDITION")

echo "▸ rolling back code to $TAG"
if git -C "$ROOT_DIR" rev-parse --git-dir >/dev/null 2>&1; then
  git checkout -q "$TAG"
else
  echo "  ! not a git checkout; rebuild with the current files"
fi

echo "▸ rebuilding"
"${COMPOSE[@]}" build api ai
"${COMPOSE[@]}" up -d --remove-orphans

echo "▸ waiting for health"
for i in $(seq 1 60); do
  curl -fsS "http://127.0.0.1:${HTTP_PORT:-8080}/api/v1/healthz" >/dev/null 2>&1 && { echo "  ✓ healthy"; break; }
  sleep 2
done

cat <<DONE

✓ Rolled back to $TAG.
  If the database schema moved forward, restore the matching backup:
    ./installer/restore.sh backups/<archive>.tar.gz
DONE
