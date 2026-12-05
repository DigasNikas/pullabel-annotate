#!/bin/sh
# Starts the dev app container against dev Postgres, checks the endpoints a
# deployment depends on, then stops it with SIGTERM and shows the shutdown log.
set -eu
cd "$(dirname "$0")/.."

dc="docker compose -f dev/compose.yml"
id=$($dc run -d --service-ports \
  -e FORGE_URL=https://gitlab.example.com -e FORGE_CLIENT_ID=dummy -e ALLOWED_GROUPS='*' app)
trap 'docker rm -f "$id" >/dev/null 2>&1 || true' EXIT

i=0
until curl -fsS localhost:8080/readyz >/dev/null 2>&1; do
  i=$((i + 1))
  [ "$i" -lt 120 ] || { docker logs "$id"; echo "app did not become ready"; exit 1; }
  sleep 1
done

fail=0
check() { # name, expected, actual
  if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1: want [$2] got [$3]"; fail=1; fi
}
check readyz ok "$(curl -s localhost:8080/readyz)"
check healthz ok "$(curl -s localhost:8080/healthz)"
check config '{"forge":"gitlab","forge_url":"https://gitlab.example.com","client_id":"dummy"}' "$(curl -s localhost:8080/api/config)"
check "me without session" 401 "$(curl -s -o /dev/null -w '%{http_code}' localhost:8080/api/me)"
check "spa route" "<title>Pullabel Annotate" "$(curl -s localhost:8080/datasets/x | grep -o '<title>[^<]*')"
check "csp header" 1 "$(curl -sI localhost:8080/ | grep -ci '^content-security-policy:')"

docker stop -t 25 "$id" >/dev/null
check "graceful shutdown" 1 "$(docker logs "$id" 2>&1 | grep -c 'shutting down')"
exit $fail
