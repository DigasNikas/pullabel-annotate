#!/bin/sh
# Runs the production image like Kubernetes would (read-only root filesystem,
# no capabilities) and checks it serves the app and shuts down on SIGTERM.
set -eu
image=${1:-pullabel-annotate:dev}
port=${PORT:-18080}

id=$(docker run -d --read-only --cap-drop ALL --security-opt no-new-privileges -p "$port:8080" \
  -e FORGE_URL=https://forge.example.com -e FORGE_CLIENT_ID=dummy -e ALLOWED_GROUPS='*' \
  -e PUBLIC_URL="http://localhost:$port" -e DATABASE_URL=sqlite::memory: "$image")
trap 'docker rm -f "$id" >/dev/null 2>&1 || true' EXIT

i=0
until curl -fsS "localhost:$port/readyz" >/dev/null 2>&1; do
  i=$((i + 1))
  [ "$i" -lt 30 ] || { docker logs "$id"; echo "image did not become ready"; exit 1; }
  sleep 1
done

fail=0
check() {
  if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1: want [$2] got [$3]"; fail=1; fi
}
check healthz ok "$(curl -s "localhost:$port/healthz")"
check readyz ok "$(curl -s "localhost:$port/readyz")"
check "web app embedded" "<title>Pullabel Annotate" "$(curl -s "localhost:$port/" | grep -o '<title>[^<]*')"
check "healthcheck command" 0 "$(docker exec "$id" /pullabel-annotate healthcheck >/dev/null 2>&1; echo $?)"
check "HEALTHCHECK set" '["CMD","/pullabel-annotate","healthcheck"]' "$(docker inspect -f '{{json .Config.Healthcheck.Test}}' "$id")"
check "runs as non-root" 65532 "$(docker inspect -f '{{.Config.User}}' "$id" | cut -d: -f1 | sed 's/nonroot/65532/')"
docker stop -t 25 "$id" >/dev/null
check "graceful shutdown" 1 "$(docker logs "$id" 2>&1 | grep -c 'shutting down')"
check "exit code" 0 "$(docker inspect -f '{{.State.ExitCode}}' "$id")"
check "access log, without health checks" 1 "$(docker logs "$id" 2>&1 | grep -c 'msg=request')"

# The one-container trial: no DATABASE_URL, data in a volume on /data.
vol=pullabel-smoke-$$
id2=$(docker run -d --read-only --cap-drop ALL -p "$port:8080" -v "$vol:/data" \
  -e FORGE_URL=https://forge.example.com -e ALLOW_TOKEN_LOGIN=true -e ALLOWED_GROUPS='*' \
  -e PUBLIC_URL="http://localhost:$port" "$image")
trap 'docker rm -f "$id" "$id2" >/dev/null 2>&1 || true; docker volume rm "$vol" >/dev/null 2>&1 || true' EXIT
i=0
until curl -fsS "localhost:$port/readyz" >/dev/null 2>&1; do
  i=$((i + 1))
  [ "$i" -lt 30 ] || { docker logs "$id2"; echo "trial image did not become ready"; exit 1; }
  sleep 1
done
check "sqlite in /data by default" 1 "$(docker logs "$id2" 2>&1 | grep -c 'path=/data/pullabel-gitlab.db')"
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
id3=$(docker run -d --read-only --cap-drop ALL -p "$tport:8443" -v "$tls:/tls:ro" \
  -e FORGE_URL=https://forge.example.com -e ALLOW_TOKEN_LOGIN=true -e ALLOWED_GROUPS='*' \
  -e DATABASE_URL=sqlite::memory: -e LISTEN_ADDR=:8443 \
  -e TLS_CERT_FILE=/tls/cert.pem -e TLS_KEY_FILE=/tls/key.pem \
  -e PUBLIC_URL="https://localhost:$tport" "$image")
trap 'docker rm -f "$id" "$id2" "$id3" >/dev/null 2>&1 || true; docker volume rm "$vol" >/dev/null 2>&1 || true; rm -rf "$tls"' EXIT
i=0
until curl -kfsS "https://localhost:$tport/readyz" >/dev/null 2>&1; do
  i=$((i + 1))
  [ "$i" -lt 30 ] || { docker logs "$id3"; echo "HTTPS image did not become ready"; break; }
  sleep 1
done
check "https readyz" ok "$(curl -ks "https://localhost:$tport/readyz")"
check "serves the given certificate" 1 "$(curl -kvs "https://localhost:$tport/healthz" 2>&1 | grep -c 'subject: CN=localhost')"
check "healthcheck command over https" 0 "$(docker exec "$id3" /pullabel-annotate healthcheck >/dev/null 2>&1; echo $?)"
# init writes into the mounted folder without -w: docker run -v "$PWD:/work" … init
check "init works in /work" /work "$(docker inspect --format '{{.Config.WorkingDir}}' "$image")"
exit $fail
