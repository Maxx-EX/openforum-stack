#!/usr/bin/env bash
# Starts the whole OpenForum stack locally without Docker:
#   Go API (:8080) + FastAPI AI (:8000), SQLite + in-memory cache + local disk.
# Usage: deploy/dev/run-dev.sh [--with-ui]
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
RUN="$ROOT/.run"
mkdir -p "$RUN"

API_PORT="${API_PORT:-8080}"
AI_PORT="${AI_PORT:-8000}"

echo "→ starting AI service on :$AI_PORT"
(
  cd "$ROOT/backend-python"
  OF_AI_API_KEY="${OF_AI_API_KEY:-dev-ai-key}" \
  .venv/bin/python -m uvicorn app.main:app --host 127.0.0.1 --port "$AI_PORT" \
    >"$RUN/ai.log" 2>&1 &
  echo $! >"$RUN/ai.pid"
)

echo "→ starting Go API on :$API_PORT"
(
  cd "$ROOT/backend-go"
  OF_DB_DRIVER=sqlite \
  OF_APP_DATA_DIR="$ROOT/backend-go/data-dev" \
  OF_SECURITY_SECRET="${OF_SECURITY_SECRET:-dev-secret-0123456789abcdef0123456789}" \
  OF_APP_ENV=dev \
  OF_HTTP_ADDR=":$API_PORT" \
  OF_HTTP_STATIC_DIR="$ROOT/frontend/dist" \
  OF_SECURITY_CSRF_ENABLED=false \
  OF_AI_BASE_URL="http://127.0.0.1:$AI_PORT" \
  OF_AI_API_KEY="${OF_AI_API_KEY:-dev-ai-key}" \
  go run ./cmd/server >"$RUN/api.log" 2>&1 &
  echo $! >"$RUN/api.pid"
)

echo "→ logs: $RUN/api.log  $RUN/ai.log"
echo "→ open: http://localhost:$API_PORT/  (install wizard: /install)"
