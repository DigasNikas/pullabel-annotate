#!/bin/sh
# Signs a release file keyless with cosign: sign-blob.sh <bundle> <file>.
# Tried a few times, since the Sigstore log sometimes fails for a while.
set -u
for try in 1 2 3 4 5; do
  cosign sign-blob --yes --bundle="$1" "$2" && exit 0
  echo "signing $2 failed (try $try of 5); trying again in 20s" >&2
  sleep 20
done
exit 1
