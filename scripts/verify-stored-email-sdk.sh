#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -ne 3 ]; then
  echo "Usage: $0 <SDK directory> <Go module cache> <Go build cache>" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd -P)"
sdk="$(cd "$1" && pwd -P)"
modules="$(cd "$2" && pwd -P)"
build_cache="$(cd "$3" && pwd -P)"
if [ ! -f "$sdk/node_modules/mailgun.js/package.json" ] || [ ! -f "$sdk/node_modules/form-data/package.json" ]; then
  echo "The SDK directory must contain the installed mail client." >&2
  exit 2
fi
case "${DEVLAB_STORED_EMAIL_CHECK:-retrieve}" in
  retrieve) fixture=stored-email-sdk.cjs ;;
  copy) fixture=stored-email-copy-sdk.cjs ;;
  *) echo "Unknown stored-email SDK check." >&2; exit 2 ;;
esac

name="devlab-stored-email-sdk-$$"
created=0
cleanup() {
  local result=$?
  trap - EXIT
  if [ "$created" = 1 ] && ! docker rm -f "$name" >/dev/null 2>&1; then
    echo "Unable to clean up the isolated SDK workspace." >&2
    result=1
  fi
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

docker run -d --pull=never --name "$name" --network none \
  --tmpfs /tmp:rw,exec,nosuid,size=256m,mode=1777 \
  -e MP_DATABASE=/tmp/devlab.db -e MP_DISABLE_VERSION_CHECK=1 -e MP_SENDGRID_API_KEY=synthetic-email-api-key \
  -e GOPROXY=off -e GOSUMDB=off -v "$root:/src:ro" -v "$modules:/go/pkg/mod:ro" \
  -v "$build_cache:/root/.cache/go-build" -w /src golang:1.25.14 \
  go run . --listen 127.0.0.1:8025 --sendgrid 127.0.0.1:8100 --smtp 127.0.0.1:1025 --twilio '' --oursms '' --webhook '' >/dev/null
created=1
if [ "$(docker inspect -f '{{.HostConfig.NetworkMode}}' "$name")" != none ]; then
  echo "The SDK workspace is not network-isolated." >&2
  exit 1
fi
docker run --rm --pull=never --network "container:$name" --read-only --tmpfs /tmp:rw,nosuid,size=16m \
  -e MAILGUN_SDK_DIR=/sdk -e NO_PROXY=127.0.0.1 -e no_proxy=127.0.0.1 \
  -v "$root:/src:ro" -v "$sdk:/sdk:ro" -w /src node:22-bookworm-slim \
  node "scripts/fixtures/$fixture"
