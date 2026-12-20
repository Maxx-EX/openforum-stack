#!/usr/bin/env bash
# OpenForum installer — one command, pick an edition, get a running site.
#
#   curl -fsSL https://get.openforum.dev | bash            # interactive wizard
#   ./installer/install.sh --edition pro --domain forum.example.com --yes
#   ./installer/install.sh --edition lite --dry-run
#
# The installer never edits files outside DIR (default: ./openforum) and never
# prints generated secrets to stdout when --quiet is set.
set -Eeuo pipefail

VERSION="1.0.0"
DIR="${OPENFORUM_DIR:-$PWD/openforum}"
EDITION=""
DOMAIN=""
HTTP_PORT="8080"
EMAIL=""
ASSUME_YES=0
DRY_RUN=0
QUIET=0
SKIP_DOCKER_CHECK=0
REPO_URL="${OPENFORUM_REPO:-https://github.com/openforum/openforum.git}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"

# ---------------------------------------------------------------- presentation
if [[ -t 1 ]]; then
  B=$'\033[1m'; DIM=$'\033[2m'; GREEN=$'\033[32m'; YELLOW=$'\033[33m'; RED=$'\033[31m'; R=$'\033[0m'
else
  B=""; DIM=""; GREEN=""; YELLOW=""; RED=""; R=""
fi

say()  { [[ $QUIET -eq 1 ]] || printf '%s\n' "$*"; }
step() { say "\n${B}▸ $*${R}"; }
ok()   { say "  ${GREEN}✓${R} $*"; }
warn() { printf '%s\n' "  ${YELLOW}!${R} $*" >&2; }
die()  { printf '%s\n' "  ${RED}✗${R} $*" >&2; exit 1; }

trap 'die "installation aborted on line $LINENO"' ERR

usage() {
  cat <<USAGE
OpenForum installer ${VERSION}

Usage: install.sh [options]

  --edition <lite|standard|pro|full|enterprise|custom>   deployment profile (default: wizard)
  --domain <host>        public hostname, e.g. forum.example.com (default: localhost)
  --email <address>      contact address for TLS / admin account
  --port <n>             host port for the API (default: 8080)
  --dir <path>           install directory (default: ./openforum)
  --yes                  accept defaults, no prompts
  --dry-run              print the plan without touching the system
  --quiet                only print warnings and errors
  --skip-docker-check    continue even if docker/compose are missing
  -h, --help             this help

Environment:
  OPENFORUM_DIR, OPENFORUM_REPO
USAGE
}

# ------------------------------------------------------------------- arg parse
while [[ $# -gt 0 ]]; do
  case "$1" in
    --edition) EDITION="${2:-}"; shift 2 ;;
    --edition=*) EDITION="${1#*=}"; shift ;;
    --domain) DOMAIN="${2:-}"; shift 2 ;;
    --domain=*) DOMAIN="${1#*=}"; shift ;;
    --email) EMAIL="${2:-}"; shift 2 ;;
    --port) HTTP_PORT="${2:-}"; shift 2 ;;
    --dir) DIR="${2:-}"; shift 2 ;;
    --yes|-y) ASSUME_YES=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    --quiet|-q) QUIET=1; shift ;;
    --skip-docker-check) SKIP_DOCKER_CHECK=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) die "unknown option: $1 (try --help)" ;;
  esac
done

# ------------------------------------------------------------------- utilities
need() { command -v "$1" >/dev/null 2>&1; }

rand32() {
  if need openssl; then openssl rand -base64 48 | tr -d '\n=+/' | cut -c1-40
  else head -c 48 /dev/urandom | base64 | tr -d '\n=+/' | cut -c1-40
  fi
}

ask() {
  # ask <prompt> <default>
  local prompt="$1" def="${2:-}" answer=""
  if [[ $ASSUME_YES -eq 1 || ! -t 0 ]]; then
    printf '%s' "$def"; return
  fi
  read -r -p "  $prompt${def:+ [$def]}: " answer || true
  printf '%s' "${answer:-$def}"
}

confirm() {
  local prompt="$1"
  [[ $ASSUME_YES -eq 1 ]] && return 0
  [[ ! -t 0 ]] && return 0
  local answer
  read -r -p "  $prompt [Y/n]: " answer || true
  [[ -z "$answer" || "$answer" =~ ^[Yy] ]]
}

# ------------------------------------------------------------------ pre-checks
step "Checking the host"
OS="$(uname -s)"; ARCH="$(uname -m)"
ok "$OS / $ARCH / $(hostname 2>/dev/null || echo host)"

if [[ $SKIP_DOCKER_CHECK -eq 0 ]]; then
  need docker || die "docker is required (use --skip-docker-check to bypass)"
  docker info >/dev/null 2>&1 || die "docker daemon is not reachable (is it running? are you in the docker group?)"
  ok "docker $(docker version --format '{{.Server.Version}}' 2>/dev/null || echo present)"
  if docker compose version >/dev/null 2>&1; then
    COMPOSE="docker compose"
    ok "compose $(docker compose version --short 2>/dev/null || echo v2)"
  elif need docker-compose; then
    COMPOSE="docker-compose"
    ok "docker-compose (legacy)"
  else
    die "docker compose v2 is required"
  fi
else
  COMPOSE="docker compose"
  warn "docker checks skipped"
fi

FREE_MB="$(df -Pm "$(dirname "$DIR")" 2>/dev/null | awk 'NR==2 {print $4}')"
if [[ -n "${FREE_MB:-}" && "$FREE_MB" -lt 4096 ]]; then
  warn "only ${FREE_MB} MB free on the target filesystem; 4 GB+ recommended"
fi

# --------------------------------------------------------------------- edition
EDITIONS=(lite standard pro full enterprise custom)
if [[ -z "$EDITION" ]]; then
  say "\n${B}Choose an edition${R}"
  for i in "${!EDITIONS[@]}"; do
    name="${EDITIONS[$i]}"
    desc=""
    manifest="$ROOT_DIR/editions/$name/edition.yaml"
    [[ -f "$manifest" ]] && desc="$(sed -n 's/^  description: //p' "$manifest" | head -1)"
    printf '  %d) %-11s %s\n' "$((i + 1))" "$name" "${DIM}${desc}${R}"
  done
  choice="$(ask 'Edition number' '2')"
  if [[ "$choice" =~ ^[0-9]+$ ]] && (( choice >= 1 && choice <= ${#EDITIONS[@]} )); then
    EDITION="${EDITIONS[$((choice - 1))]}"
  else
    EDITION="$choice"
  fi
fi

case " ${EDITIONS[*]} " in
  *" $EDITION "*) ;;
  *) die "unknown edition '$EDITION' (expected: ${EDITIONS[*]})" ;;
esac
ok "edition: $EDITION"

[[ -z "$DOMAIN" ]] && DOMAIN="$(ask 'Public hostname' 'localhost')"
[[ -z "$EMAIL" ]] && EMAIL="$(ask 'Contact email' "admin@${DOMAIN/localhost/example.com}")"

if [[ "$DOMAIN" == "localhost" ]]; then
  SITE_URL="http://localhost:${HTTP_PORT}"
else
  SITE_URL="https://${DOMAIN}"
fi
ok "site: $SITE_URL"

# ----------------------------------------------------------------------- plan
step "Plan"
cat <<PLAN
  directory : $DIR
  edition   : $EDITION
  compose   : $COMPOSE -f deploy/compose/base.yml -f deploy/compose/${EDITION}.yml --profile ${EDITION}
  port      : ${HTTP_PORT} -> 8080
PLAN

if [[ $DRY_RUN -eq 1 ]]; then
  warn "dry run — nothing was changed"
  exit 0
fi

confirm "Proceed?" || die "cancelled by user"

# --------------------------------------------------------------- stage files
step "Preparing $DIR"
mkdir -p "$DIR"
if [[ -f "$ROOT_DIR/backend-go/go.mod" ]]; then
  # Running from a checkout: sync the deployment surface only.
  for item in backend-go backend-python deploy editions docs frontend installer; do
    [[ -e "$ROOT_DIR/$item" ]] && mkdir -p "$DIR/$item" && cp -a "$ROOT_DIR/$item/." "$DIR/$item/"
  done
  cp -a "$ROOT_DIR"/{Makefile,README.md} "$DIR"/ 2>/dev/null || true
  ok "copied project files"
elif [[ ! -f "$DIR/Makefile" ]]; then
  need git || die "git is required to fetch the project"
  git clone --depth 1 "$REPO_URL" "$DIR"
  ok "cloned $REPO_URL"
else
  ok "existing checkout reused"
fi

cd "$DIR"

# --------------------------------------------------------------------- secrets
step "Writing .env"
ENV_FILE="$DIR/.env"
if [[ -f "$ENV_FILE" ]]; then
  ok ".env already exists — keeping current secrets"
else
  SECRET="$(rand32)"
  PG_PASS="$(rand32)"
  MINIO_PASS="$(rand32)"
  AI_KEY="$(rand32)"
  sed \
    -e "s|^SITE_URL=.*|SITE_URL=${SITE_URL}|" \
    -e "s|^HTTP_PORT=.*|HTTP_PORT=${HTTP_PORT}|" \
    -e "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=${PG_PASS}|" \
    -e "s|^OF_SECURITY_SECRET=.*|OF_SECURITY_SECRET=${SECRET}|" \
    -e "s|^OF_AI_API_KEY=.*|OF_AI_API_KEY=${AI_KEY}|" \
    -e "s|^MINIO_ROOT_PASSWORD=.*|MINIO_ROOT_PASSWORD=${MINIO_PASS}|" \
    -e "s|^STORAGE_DRIVER=.*|STORAGE_DRIVER=$([[ "$EDITION" == "pro" || "$EDITION" == "full" || "$EDITION" == "enterprise" ]] && echo s3 || echo local)|" \
    -e "s|^OF_VIDEO_ENABLED=.*|OF_VIDEO_ENABLED=$([[ "$EDITION" == "lite" || "$EDITION" == "standard" ]] && echo false || echo true)|" \
    deploy/.env.example >"$ENV_FILE"
  chmod 600 "$ENV_FILE"
  ok "generated secrets in .env (mode 600)"
fi

# ------------------------------------------------------------------------- run
step "Building and starting containers (first run compiles Go and the PWA)"
$COMPOSE -f deploy/compose/base.yml -f "deploy/compose/${EDITION}.yml" --profile "$EDITION" --env-file "$ENV_FILE" up -d --build

step "Waiting for the API to answer"
HEALTH_URL="http://127.0.0.1:${HTTP_PORT}/api/v1/healthz"
for i in $(seq 1 90); do
  if curl -fsS "$HEALTH_URL" >/dev/null 2>&1; then
    ok "API is healthy"
    break
  fi
  sleep 2
  if [[ $i -eq 90 ]]; then
    warn "API did not become healthy in 180s — inspect with: $COMPOSE logs api"
  fi
done

if need "$COMPOSE"; then :; fi
$COMPOSE -f deploy/compose/base.yml -f "deploy/compose/${EDITION}.yml" --profile "$EDITION" --env-file "$ENV_FILE" ps || true

cat <<DONE

${GREEN}${B}OpenForum is installed.${R}

  1. Open ${B}${SITE_URL}/install${R} and finish the wizard
     (site name, administrator account, modules).
  2. Log in at ${B}${SITE_URL}/login${R}.
  3. Add it to your phone home screen from the browser menu — there is no
     native app, the PWA is the mobile experience.

  Logs     : $COMPOSE -f deploy/compose/base.yml -f deploy/compose/${EDITION}.yml logs -f api
  Upgrade  : ./installer/upgrade.sh --edition ${EDITION}
  Backup   : ./installer/backup.sh
  Docs     : ${SITE_URL}/docs or ./docs/README.md

  ${YELLOW}Secrets live in $ENV_FILE — back it up, never commit it.${R}
DONE
