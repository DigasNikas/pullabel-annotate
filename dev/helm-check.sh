#!/bin/sh
# Lints and renders the Helm chart, and checks it refuses broken settings.
# Runs helm from a container so nothing needs installing.
set -eu
cd "$(dirname "$0")/.."
helm() { docker run --rm -v "$PWD/deploy/helm:/charts:ro" -w /charts alpine/helm:3.19.0 "$@"; }

chart=pullabel-annotate
helm lint "$chart" -f ci-values.yaml
helm template t "$chart" -f ci-values.yaml >/dev/null
echo "ok   renders with ci values"

expect_fail() { # name, message fragment, helm args...
  name=$1 msg=$2
  shift 2
  if out=$(helm template t "$chart" -f ci-values.yaml "$@" 2>&1); then
    echo "FAIL $name: rendered but should have failed"; exit 1
  fi
  echo "$out" | grep -q "$msg" || { echo "FAIL $name: wrong error: $out"; exit 1; }
  echo "ok   $name"
}
expect_fail "sqlite with 3 replicas" "single replica" --set database.url=sqlite:///data/p.db --set replicaCount=3
expect_fail "no database" "database.url or database.existingSecret" --set database.url=
expect_fail "no oauth app and no token login" "config.forgeClientId, or config.allowTokenLogin" --set config.forgeClientId=
expect_fail "missing forge url" "config.forgeUrl is required" --set config.forgeUrl=

helm template t "$chart" -f ci-values.yaml --set database.url=sqlite:///data/p.db --set replicaCount=1 >/dev/null
echo "ok   sqlite with 1 replica renders"
helm template t "$chart" -f ci-values.yaml --set config.forgeClientId= --set config.allowTokenLogin=true | grep -A1 'name: ALLOW_TOKEN_LOGIN' | grep -q '"true"'
echo "ok   token login without oauth app"
helm template t "$chart" -f ci-values.yaml --set config.forge=github --set config.forgeUrl= > /tmp/gh.yaml
grep -A1 'name: FORGE$' /tmp/gh.yaml | grep -q '"github"'
! grep -q 'CLIENT_SECRET' /tmp/gh.yaml
echo "ok   github: client ID only, forge url optional"
helm template t "$chart" -f ci-values.yaml --set image.digest=sha256:abc | grep -q 'image: "ghcr.io/digasnikas/pullabel-annotate@sha256:abc"'
echo "ok   digest pinning"
# Pods restart when the chart's database Secret may have changed, without
# putting a hash of the URL, password included, where pod readers see it.
out=$(helm template t "$chart" -f ci-values.yaml --set database.url=postgres://u:hunter2@db/p)
! echo "$out" | grep -q 'checksum/db-secret'
echo "$out" | grep -q 'pullabel/db-secret-revision: "1"'
echo "ok   no database URL hash on the pod"
! helm template t "$chart" -f ci-values.yaml | grep -q 'kind: NetworkPolicy'
helm template t "$chart" -f ci-values.yaml --set networkPolicy.enabled=true | grep -q 'kind: NetworkPolicy'
echo "ok   network policy only when enabled"
! helm template t "$chart" -f ci-values.yaml | grep -q SESSION_TTL
helm template t "$chart" -f ci-values.yaml --set config.sessionTtl=4h | grep -A1 'name: SESSION_TTL' | grep -q '"4h"'
echo "ok   session lifetime only when set"
