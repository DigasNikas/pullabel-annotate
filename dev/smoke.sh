#!/bin/sh
# Starts the dev app container on an empty database in the dev Postgres, adds a
# forge, checks the addresses a deployment depends on, then stops it with
# SIGTERM and checks that it finished by itself.
set -eu
cd "$(dirname "$0")/.."

dc="docker compose -f dev/compose.yml"
# Made anew each time, so Pullabel starts with no forge.
$dc exec -T postgres psql -q -U pullabel -d pullabel \
  -c 'SET client_min_messages = warning' \
  -c 'DROP DATABASE IF EXISTS pullabel_smoke WITH (FORCE)' \
  -c 'CREATE DATABASE pullabel_smoke OWNER pullabel_dev'
id=$($dc run -d --service-ports \
  -e DATABASE_URL='postgres://pullabel_dev:pullabel_dev@postgres:5432/pullabel_smoke?sslmode=disable' app)
trap 'docker rm -f "$id" >/dev/null 2>&1 || true' EXIT

at=http://localhost:8080
i=0
until curl -fsS $at/readyz >/dev/null 2>&1; do
  i=$((i + 1))
  [ "$i" -lt 120 ] || { docker logs "$id"; echo "app did not become ready"; exit 1; }
  sleep 1
done

fail=0
check() { # name, expected, actual
  if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1: want [$2] got [$3]"; fail=1; fi
}
status() { curl -s -o /dev/null -w '%{http_code}' "$@"; }
front() { curl -s -o /dev/null -w '%{http_code} %{redirect_url}' $at/; }

check readyz ok "$(curl -s $at/readyz)"
check healthz ok "$(curl -s $at/healthz)"
check "no forge at first" '[]' "$(curl -s $at/api/forges)"
check "a page at / all the same" "200 " "$(front)"

docker exec "$id" /tmp/pullabel-annotate forge add acme --name GitLab --kind gitlab \
  --url https://gitlab.example.com --token-login --allowed-groups '*' >/dev/null
# The running server has it within 10 seconds.
i=0
until [ "$(front)" = "302 $at/acme/" ] || [ "$i" -ge 15 ]; do
  i=$((i + 1))
  sleep 1
done
check "/ leads to the one forge" "302 $at/acme/" "$(front)"
check config '{"slug":"acme","name":"GitLab","forge":"gitlab","forge_url":"https://gitlab.example.com","api_url":"https://gitlab.example.com/api/v4","client_id":"","token_login":true}' \
  "$(curl -s $at/acme/api/config | sed 's/"id":"[^"]*",//')"
check "me without session" 401 "$(status $at/acme/api/me)"
check "the web app, at the forge's address" '/acme' "$(curl -s $at/acme/datasets/x | sed -n 's/.*name="pullabel-base" content="\([^"]*\)".*/\1/p')"
check "its script" 200 "$(status "$at$(curl -s $at/acme/ | sed -n 's/.*<script[^>]* src="\([^"]*\)".*/\1/p')")"
check "personal token login reaches gitlab" 502 "$(status -X POST -H 'Content-Type: application/json' -H "Origin: $at" -d '{"access_token":"x","kind":"personal"}' $at/acme/api/session)"
check "the browser may connect to that gitlab" 1 "$(curl -sI $at/acme/ | grep -ci "^content-security-policy:.*connect-src 'self' https://gitlab.example.com;")"
check "no such forge" 404 "$(status $at/other/)"
check "row-level security applies" 0 "$(docker logs "$id" 2>&1 | grep -c BYPASSRLS)"

docker stop -t 25 "$id" >/dev/null
check "graceful shutdown" 1 "$(docker logs "$id" 2>&1 | grep -c 'shutting down')"
check "exit code" 0 "$(docker inspect -f '{{.State.ExitCode}}' "$id")"
exit $fail
