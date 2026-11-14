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

name="mim-devlab-multipart-template-$$"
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

for mode in open local standalone; do
  envs=(-e MP_DATABASE=/tmp/devlab.db -e MP_DISABLE_VERSION_CHECK=1 -e GOPROXY=off -e GOSUMDB=off)
  fixture=scripts/fixtures/multipart-template-client.cjs
  if [ "$mode" = open ]; then
    envs+=(-e MP_OPEN_WORKSPACE=1)
  elif [ "$mode" = local ]; then
    envs+=(-e MP_LOCAL_AUTH=1 -e MP_LOCAL_ADMIN_PASSWORD=synthetic-email-admin-password -e MP_LOCAL_PUBLIC_URL=http://127.0.0.1:8025 -e MP_ALLOW_INSECURE_HTTP=true)
  else
    envs+=(-e MP_SENDGRID_API_KEY=synthetic-email-api-key)
    fixture=scripts/fixtures/scheduled-standalone-client.cjs
  fi
  docker run -d --pull=never --name "$name" --network none \
    --tmpfs /tmp:rw,exec,nosuid,size=256m,mode=1777 "${envs[@]}" \
    -v "$root:/src:ro" -v "$modules:/go/pkg/mod:ro" \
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
    node "$fixture" "$mode"
  docker rm -f "$name" >/dev/null
  created=0
done
