#!/usr/bin/env bash
# End-to-end smoke test against a running OpenForum instance.
# Usage: tests/smoke.sh [base_url] [--admin-user U --admin-pass P]
# Exit 0 = every check passed. Any failure prints the response body.
set -uo pipefail

BASE="${1:-http://localhost:8080}"
shift || true
ADMIN_USER="${OF_ADMIN_USER:-admin}"
ADMIN_PASS="${OF_ADMIN_PASS:-Passw0rd!2345}"
PASS=0
FAIL=0

c_ok()   { printf '  \033[32m✓\033[0m %s\n' "$1"; PASS=$((PASS+1)); }
c_bad()  { printf '  \033[31m✗\033[0m %s\n' "$1"; [ -n "${2:-}" ] && printf '    %s\n' "$2"; FAIL=$((FAIL+1)); }

# code_of <json> -> prints envelope code
code_of() { printf '%s' "$1" | python3 -c 'import sys,json;
try: print(json.load(sys.stdin).get("code","?"))
except Exception: print("invalid")'; }

req() { # req METHOD PATH [TOKEN] [JSON]
  local m="$1" p="$2" t="${3:-}" b="${4:-}"
  local args=(-s -X "$m" "$BASE$p" -H 'Content-Type: application/json')
  [ -n "$t" ] && args+=(-H "Authorization: Bearer $t")
  [ -n "$b" ] && args+=(-d "$b")
  curl "${args[@]}"
}

echo "== OpenForum smoke: $BASE"

H=$(req GET /api/v1/healthz)
if [ "$(code_of "$H")" = "0" ]; then
  c_ok "healthz"
  printf '%s' "$H" | python3 -c 'import sys,json
d=json.load(sys.stdin)["data"]["checks"]
for k,v in d.items(): print(("  - %-9s %s" % (k, "ok" if v.get("ok") else "FAIL")))'
else
  c_bad "healthz" "$H"
fi

S=$(req GET /api/v1/install/status)
if [ "$(code_of "$S")" = "0" ]; then c_ok "install status"; else c_bad "install status" "$S"; fi
INSTALLED=$(printf '%s' "$S" | python3 -c 'import sys,json;print(str(json.load(sys.stdin)["data"]["installed"]).lower())' 2>/dev/null || echo false)

M=$(req GET /api/v1/modules)
if [ "$(code_of "$M")" = "0" ]; then
  N=$(printf '%s' "$M" | python3 -c 'import sys,json
d=json.load(sys.stdin)["data"]
m=d.get("modules",{})
print("%s/%s" % (sum(1 for v in m.values() if v), len(m)))')
  c_ok "modules ($N enabled)"
else c_bad "modules" "$M"; fi

if [ "$INSTALLED" != "true" ]; then
  echo "== site not installed yet: skipping authenticated checks"
  # Verification catalogue and the live security baseline must both be reachable.
CAT=$(req GET /api/v1/certification/types)
if [ "$(code_of "$CAT")" = "0" ] && printf '%s' "$CAT" | grep -q '"realname_provider"'; then
  c_ok "certification catalogue"
  printf '%s' "$CAT" | grep -q 'verified.doctor\|"code":"doctor"' && c_ok "catalogue has professional types" || c_bad "catalogue missing types" "$CAT"
else
  c_bad "certification catalogue" "$CAT"
fi

# Security headers must be present on API responses (nosniff + frame deny).
HDR=$(curl -s -D - -o /dev/null "$BASE/api/v1/settings")
printf '%s' "$HDR" | grep -qi 'x-content-type-options: nosniff' && c_ok "nosniff header" || c_bad "nosniff header" "$HDR"
printf '%s' "$HDR" | grep -qi 'x-frame-options: DENY' && c_ok "frame-ancestors header" || c_bad "frame header" "$HDR"

echo "== passed $PASS, failed $FAIL"
  [ "$FAIL" -eq 0 ]
  exit $?
fi

L=$(req POST /api/v1/auth/login "" "{\"identifier\":\"$ADMIN_USER\",\"password\":\"$ADMIN_PASS\"}")
TOK=$(printf '%s' "$L" | python3 -c 'import sys,json;print(json.load(sys.stdin).get("data",{}).get("access_token",""))' 2>/dev/null)
if [ -n "$TOK" ]; then c_ok "login as $ADMIN_USER"; else c_bad "login" "$L"; fi

if [ -n "$TOK" ]; then
  ME=$(req GET /api/v1/me "$TOK")
  [ "$(code_of "$ME")" = "0" ] && c_ok "/me" || c_bad "/me" "$ME"

  P=$(req GET "/api/v1/posts?page=1&size=5" "$TOK")
  [ "$(code_of "$P")" = "0" ] && c_ok "posts list" || c_bad "posts list" "$P"

  K=$(req GET /api/v1/push/key)
  [ "$(code_of "$K")" = "0" ] && c_ok "push key" || c_bad "push key" "$K"

  D=$(req GET /api/v1/admin/dashboard "$TOK")
  [ "$(code_of "$D")" = "0" ] && c_ok "admin dashboard" || c_bad "admin dashboard" "$D"

  # Missing permission must be refused, not silently allowed.
  A=$(req GET /api/v1/admin/audit "")
  [ "$(code_of "$A")" != "0" ] && c_ok "admin requires auth" || c_bad "admin requires auth" "$A"
fi

# PWA surface
MAN=$(curl -s -o /dev/null -w '%{http_code}' "$BASE/manifest.webmanifest")
[ "$MAN" = "200" ] && c_ok "manifest.webmanifest 200" || c_bad "manifest.webmanifest ($MAN)"
SW=$(curl -s -o /dev/null -w '%{http_code}' "$BASE/sw.js")
[ "$SW" = "200" ] && c_ok "service worker 200" || c_bad "service worker ($SW)"
ROOT=$(curl -s -o /dev/null -w '%{http_code}' "$BASE/")
[ "$ROOT" = "200" ] && c_ok "SPA index 200" || c_bad "SPA index ($ROOT)"

# Registration requirements must be readable before the form is filled.
CFG=$(req GET /api/v1/auth/config)
if [ "$(code_of "$CFG")" = "0" ]; then
  c_ok "auth config"
  printf '%s' "$CFG" | grep -q '"captcha_kind"' && c_ok "auth config exposes captcha kind" || c_bad "auth config missing captcha_kind" "$CFG"
else
  c_bad "auth config" "$CFG"
fi

# Both original captcha kinds must draw an SVG tile.
for KIND in glyph orbit; do
  CAP=$(req GET "/api/v1/captcha?kind=$KIND")
  if [ "$(code_of "$CAP")" = "0" ] && printf '%s' "$CAP" | grep -q 'data:image/svg+xml;base64,'; then
    c_ok "captcha $KIND"
  else
    c_bad "captcha $KIND" "$CAP"
  fi
done

# Verification catalogue and the live security baseline must both be reachable.
CAT=$(req GET /api/v1/certification/types)
if [ "$(code_of "$CAT")" = "0" ] && printf '%s' "$CAT" | grep -q '"realname_provider"'; then
  c_ok "certification catalogue"
  printf '%s' "$CAT" | grep -q 'verified.doctor\|"code":"doctor"' && c_ok "catalogue has professional types" || c_bad "catalogue missing types" "$CAT"
else
  c_bad "certification catalogue" "$CAT"
fi

# Security headers must be present on API responses (nosniff + frame deny).
HDR=$(curl -s -D - -o /dev/null "$BASE/api/v1/settings")
printf '%s' "$HDR" | grep -qi 'x-content-type-options: nosniff' && c_ok "nosniff header" || c_bad "nosniff header" "$HDR"
printf '%s' "$HDR" | grep -qi 'x-frame-options: DENY' && c_ok "frame-ancestors header" || c_bad "frame header" "$HDR"

echo "== passed $PASS, failed $FAIL"
[ "$FAIL" -eq 0 ]
