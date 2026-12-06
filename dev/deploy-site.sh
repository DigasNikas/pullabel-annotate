#!/bin/sh
# Publishes the Pullabel home page as a plain website on Cloudflare Pages.
#
# It deploys the regular web build: with no Pullabel server behind it, the
# app's home page shows as a static page with no sign-in. Credentials come from
# dev/cloudflare.env (git-ignored), never from the command line:
#
#   CLOUDFLARE_API_TOKEN=...   an account API token with "Cloudflare Pages: Edit"
#   CLOUDFLARE_ACCOUNT_ID=...
#
# Usage: dev/deploy-site.sh [--dry-run]
set -eu
cd "$(dirname "$0")/.."

project=pullabel-annotate
dc="docker compose -f dev/compose.yml"

[ -f dev/cloudflare.env ] || { echo "dev/cloudflare.env is missing (see the top of this script)"; exit 1; }

# Build the web app and stage it with Pages-only extras.
$dc run --rm node npm run build >/dev/null
rm -rf .cache/site
mkdir -p .cache/site
cp -R internal/webui/dist/. .cache/site/
rm -f .cache/site/.gitkeep
# The Go server sends these headers for the app; Pages needs them in a file.
cat > .cache/site/_headers <<'EOF'
/*
  Content-Security-Policy: default-src 'self'; img-src 'self' data:; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'
  X-Content-Type-Options: nosniff
  Referrer-Policy: no-referrer
EOF

if [ "${1:-}" = "--dry-run" ]; then
  echo "staged in .cache/site:"
  ls .cache/site
  exit 0
fi

wrangler() {
  $dc run --rm -w /src node npx -y wrangler@4.171.0 --env-file dev/cloudflare.env "$@"
}

# First run only: create the project (an existing one is left as it is).
wrangler pages project list | grep -q "$project" ||
  wrangler pages project create "$project" --production-branch main

wrangler pages deploy .cache/site --project-name "$project" --branch main \
  --commit-hash "$(git rev-parse HEAD)" --commit-message "$(git log -1 --format=%s)"
