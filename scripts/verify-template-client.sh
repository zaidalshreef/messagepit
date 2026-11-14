#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -lt 3 ] || [ "$#" -gt 4 ]; then
  echo "Usage: $0 <SDK directory> <Go module cache> <Go build cache> [second SDK directory]" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd -P)"
sdk="$(cd "$1" && pwd -P)"
modules="$(cd "$2" && pwd -P)"
build_cache="$(cd "$3" && pwd -P)"
if [ ! -f "$sdk/node_modules/postmark/package.json" ]; then
  echo "The SDK directory must contain the installed mail client." >&2
  exit 2
fi
if [ "$#" -eq 4 ]; then
  second_sdk="$(cd "$4" && pwd -P)"
  if [ ! -f "$second_sdk/node_modules/@sendgrid/mail/package.json" ]; then
    echo "The second SDK directory must contain the installed JSON mail client." >&2
    exit 2
  fi
  set -- -e SENDGRID_SDK_DIR=/sendgrid -v "$second_sdk:/sendgrid:ro"
else
  set --
fi

name="mim-devlab-template-client-$$"
created=0
completed=0
cleanup() {
  local result=$?
  trap - EXIT
  if [ "$result" = 0 ] && [ "$completed" = 0 ]; then
    result=1
  fi
  if [ "$created" = 1 ] && ! docker rm -f "$name" >/dev/null 2>&1; then
    echo "Unable to clean up the isolated SDK workspace." >&2
    result=1
  fi
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

for mode in open local; do
  envs=(-e MP_DATABASE=/tmp/devlab.db -e MP_DISABLE_VERSION_CHECK=1 -e GOPROXY=off -e GOSUMDB=off)
  if [ "$mode" = open ]; then
    envs+=(-e MP_OPEN_WORKSPACE=1)
  else
    envs+=(-e MP_LOCAL_AUTH=1 -e MP_LOCAL_ADMIN_PASSWORD=synthetic-email-admin-password -e MP_LOCAL_PUBLIC_URL=http://127.0.0.1:8025 -e MP_ALLOW_INSECURE_HTTP=true)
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
    -e POSTMARK_SDK_DIR=/sdk -e MIM_DEVLAB_TEMPLATE_READ_CHECK="${MIM_DEVLAB_TEMPLATE_READ_CHECK:-0}" -e NO_PROXY=127.0.0.1 -e no_proxy=127.0.0.1 \
    -v "$root:/src:ro" -v "$sdk:/sdk:ro" "$@" -w /src node:22-bookworm-slim \
    node scripts/fixtures/template-client.cjs "$mode"
  docker rm -f "$name" >/dev/null
  created=0
done
completed=1
