#!/bin/sh
# Runs the production image like Kubernetes would (read-only root filesystem,
# no capabilities), adds a forge, and checks it serves the app and shuts down
# on SIGTERM.
set -eu
image=${1:-pullabel-annotate:dev}
port=${PORT:-18080}

fail=0
check() { # name, expected, actual
  if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1: want [$2] got [$3]"; fail=1; fi
}

# The one-container setup: no DATABASE_URL, data in a volume on /data.
vol=pullabel-smoke-$$
id=$(docker run -d --read-only --cap-drop ALL --security-opt no-new-privileges -p "$port:8080" \
  -v "$vol:/data" -e PUBLIC_URL="http://localhost:$port" "$image")
trap 'docker rm -f "$id" >/dev/null 2>&1 || true; docker volume rm "$vol" >/dev/null 2>&1 || true' EXIT

at=http://localhost:$port
i=0
until curl -fsS "$at/readyz" >/dev/null 2>&1; do
  i=$((i + 1))
  [ "$i" -lt 30 ] || { docker logs "$id"; echo "image did not become ready"; exit 1; }
  sleep 1
done

check healthz ok "$(curl -s "$at/healthz")"
check readyz ok "$(curl -s "$at/readyz")"
check "no forge at first" '[]' "$(curl -s "$at/api/forges")"
# More people may read a team's log than may add forges: it says how to make a
# link to the admin page, and never has one.
check "the log says how to add one" 1 "$(docker logs "$id" 2>&1 | grep -c 'command="pullabel-annotate admin"')"
check "admin needs no terminal" 1 "$(docker exec "$id" /pullabel-annotate admin | grep -cE "^ *$at/admin#[0-9a-f]{32}\$")"
check "no link in the log" 0 "$(docker logs "$id" 2>&1 | grep -c '/admin#')"
docker exec "$id" /pullabel-annotate forge add acme --name GitLab --kind gitlab \
  --url https://gitlab.example.com --client-id dummy --allowed-groups '*' >/dev/null
# The running server has it within 10 seconds.
front() { curl -s -o /dev/null -w '%{http_code} %{redirect_url}' "$at/"; }
i=0
until [ "$(front)" = "302 $at/acme/" ] || [ "$i" -ge 15 ]; do
  i=$((i + 1))
  sleep 1
done
check "/ leads to the one forge" "302 $at/acme/" "$(front)"
check "web app embedded" "<title>Pullabel Annotate" "$(curl -s "$at/acme/" | grep -o '<title>[^<]*')"
# The page names its script and styles, which browsers keep. Its policy allows
# no fonts inside the styles. The public website's own files aren't here.
built() { curl -s "$at/acme/" | sed -n "s/.*<$1[^>]* $2=\"\(\/assets\/[^\"]*\)\".*/\1/p" | head -1; }
cached() { curl -sI "$at$1" | tr -d '\r' | sed -n 's/^cache-control: //Ip'; }
status() { curl -s -o /dev/null -w '%{http_code}' "$at$1"; }
check "browsers keep the script" "public, max-age=31536000, immutable" "$(cached "$(built script src)")"
check "and ask for the page each time" no-cache "$(cached /acme/)"
check "fonts are files" "1 0" "$(curl -s "$at$(built link href)" | grep -c '\.woff2') $(curl -s "$at$(built link href)" | grep -c 'data:font')"
check "no website in it" "404 404" "$(status /home/label-dark.png) $(status /llms.txt)"
check config '"client_id":"dummy"' "$(curl -s "$at/acme/api/config" | grep -o '"client_id":"[^"]*"')"
check "sqlite in /data by default" 1 "$(docker logs "$id" 2>&1 | grep -c 'path=/data/pullabel.db')"
check "healthcheck command" 0 "$(docker exec "$id" /pullabel-annotate healthcheck >/dev/null 2>&1; echo $?)"
check "HEALTHCHECK set" '["CMD","/pullabel-annotate","healthcheck"]' "$(docker inspect -f '{{json .Config.Healthcheck.Test}}' "$id")"
check "runs as non-root" 65532 "$(docker inspect -f '{{.Config.User}}' "$id" | cut -d: -f1 | sed 's/nonroot/65532/')"
docker stop -t 25 "$id" >/dev/null
check "graceful shutdown" 1 "$(docker logs "$id" 2>&1 | grep -c 'shutting down')"
check "exit code" 0 "$(docker inspect -f '{{.State.ExitCode}}' "$id")"
check "access log" 1 "$(docker logs "$id" 2>&1 | grep 'msg=request' | grep -c 'path=/acme/api/config')"
check "without health checks" 0 "$(docker logs "$id" 2>&1 | grep 'msg=request' | grep -cE 'path=/(healthz|readyz)')"
check "version" 1 "$(docker run --rm "$image" version | grep -c .)"

# Built-in HTTPS: TLS_CERT_FILE and TLS_KEY_FILE, here a self-signed pair.
# (Inside the repository, so Docker Desktop and Colima can mount it.)
mkdir -p .cache
tls=$(mktemp -d "$PWD/.cache/tls.XXXXXX")
docker run --rm --user "$(id -u):$(id -g)" -v "$tls:/c" alpine/openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 \
  -nodes -keyout /c/key.pem -out /c/cert.pem -days 1 -subj /CN=localhost >/dev/null 2>&1
# The image runs as 65532: let it into the folder and read the key.
chmod 755 "$tls"
chmod 644 "$tls/key.pem"
tport=$((port + 1))
id2=$(docker run -d --read-only --cap-drop ALL -p "$tport:8443" -v "$tls:/tls:ro" \
  -e DATABASE_URL=sqlite::memory: -e LISTEN_ADDR=:8443 \
  -e TLS_CERT_FILE=/tls/cert.pem -e TLS_KEY_FILE=/tls/key.pem \
  -e PUBLIC_URL="https://localhost:$tport" "$image")
trap 'docker rm -f "$id" "$id2" >/dev/null 2>&1 || true; docker volume rm "$vol" >/dev/null 2>&1 || true; rm -rf "$tls"' EXIT
i=0
until curl -kfsS "https://localhost:$tport/readyz" >/dev/null 2>&1; do
  i=$((i + 1))
  [ "$i" -lt 30 ] || { docker logs "$id2"; echo "HTTPS image did not become ready"; break; }
  sleep 1
done
check "https readyz" ok "$(curl -ks "https://localhost:$tport/readyz")"
check "serves the given certificate" 1 "$(curl -kvs "https://localhost:$tport/healthz" 2>&1 | grep -c 'subject: CN=localhost')"
check "healthcheck command over https" 0 "$(docker exec "$id2" /pullabel-annotate healthcheck >/dev/null 2>&1; echo $?)"
# init writes into the mounted folder without -w: docker run -v "$PWD:/work" … init
check "init works in /work" /work "$(docker inspect --format '{{.Config.WorkingDir}}' "$image")"
exit $fail
