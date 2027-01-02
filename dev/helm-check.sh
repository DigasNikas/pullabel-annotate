#!/bin/sh
# Lints and renders the Helm chart, and checks it refuses broken settings.
# Runs helm from a container so nothing needs installing.
set -eu
cd "$(dirname "$0")/.."
helm() { docker run --rm -v "$PWD/deploy/helm:/charts:ro" -w /charts alpine/helm:3.19.0 "$@"; }

chart=pullabel-annotate
helm lint "$chart" -f ci-values.yaml
render() { out=$(helm template t "$chart" -f ci-values.yaml "$@"); }
fail() { echo "FAIL $name: $1"; exit 1; }
# What the chart rendered has a line matching this, or hasn't. (Not "! grep":
# under set -e, a command after "!" may fail.)
has() { echo "$out" | grep -qE -e "$1" || fail "no line has $1"; }
hasnt() { if echo "$out" | grep -E -e "$1"; then fail "a line has $1"; fi; }
ok() { echo "ok   $name"; }

name="renders with ci values"
render; ok

expect_fail() { # name, message fragment, helm args...
  name=$1 msg=$2
  shift 2
  if out=$(helm template t "$chart" -f ci-values.yaml "$@" 2>&1); then fail "rendered but should have failed"; fi
  echo "$out" | grep -q "$msg" || fail "wrong error: $out"
  ok
}
expect_fail "sqlite with 3 replicas" "single replica" --set database.url=sqlite:///data/p.db --set replicaCount=3
expect_fail "no database" "database.url or database.existingSecret" --set database.url=
expect_fail "no address" "config.publicUrl is required" --set config.publicUrl=

name="sqlite with 1 replica renders"
render --set database.url=sqlite:///data/p.db --set replicaCount=1; ok

# The forges people sign in with are in the database, and the notes say how to
# get to the page that adds one, with the command Pullabel's own messages suggest
# too.
name="no forge settings; the notes say how to add one"
command='kubectl exec --namespace team deploy/t-pullabel-annotate -- /pullabel-annotate'
render --namespace team
settings=$(echo "$out" | sed -n 's/^ *- name: \([A-Z_]*\)$/\1/p' | xargs)
[ "$settings" = "PUBLIC_URL PULLABEL_COMMAND DATABASE_URL" ] || fail "the pod's settings are $settings"
has "value: \"$command\"\$"
# helm shows the notes only when it installs on a cluster, so this renders them
# from a copy of the chart that has them as a manifest.
out=$(docker run --rm -v "$PWD/deploy/helm:/charts:ro" --entrypoint sh alpine/helm:3.19.0 -c '
  cp -r /charts/pullabel-annotate /tmp/chart && cd /tmp/chart && mv templates/NOTES.txt .
  echo "notes: |{{ tpl (.Files.Get \"NOTES.txt\") . | nindent 2 }}" > templates/notes.yaml
  helm template t . -f /charts/ci-values.yaml --namespace team -s templates/notes.yaml')
has "^ *$command admin\$"; ok

name="digest pinning"
render --set image.digest=sha256:abc
has 'image: "ghcr.io/digasnikas/pullabel-annotate@sha256:abc"'; ok

# Pods restart when the chart's database Secret may have changed, without
# putting a hash of the URL, password included, where pod readers see it.
name="no database URL hash on the pod"
render --set database.url=postgres://u:hunter2@db/p
hasnt 'checksum/db-secret'
has 'pullabel/db-secret-revision: "1"'; ok

name="network policy only when enabled"
render
hasnt 'kind: NetworkPolicy'
render --set networkPolicy.enabled=true
has 'kind: NetworkPolicy'; ok

name="session lifetime only when set"
render
hasnt 'SESSION_TTL'
render --set config.sessionTtl=4h
out=$(echo "$out" | grep -A1 'name: SESSION_TTL')
has 'value: "4h"'; ok
