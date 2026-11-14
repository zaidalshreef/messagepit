#!/usr/bin/env bash
set -euo pipefail
if [ "$#" -ne 3 ]; then
  echo "Usage: $0 <SDK prefix> <Go module cache> <Go build cache>" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd -P)"
sdk="$(cd "$1" && pwd -P)"
modules="$(cd "$2" && pwd -P)"
build_cache="$(cd "$3" && pwd -P)"
name="mim-devlab-twilio-application-$$"
created=0
cleanup() {
  local result=$?
  trap - EXIT
  if [ "$created" = 1 ] && ! docker rm -f "$name" >/dev/null 2>&1; then result=1; fi
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

docker run -d --pull=never --name "$name" --network none \
  --tmpfs /tmp:rw,exec,nosuid,size=256m,mode=1777 \
  -e GOPROXY=off -e GOSUMDB=off -e MP_DATABASE=/tmp/devlab.db \
  -e MP_DISABLE_VERSION_CHECK=1 -e MP_TWILIO_AUTH_TOKEN=synthetic-sms-application-secret \
  -v "$root:/src:ro" -v "$modules:/go/pkg/mod:ro" -v "$build_cache:/root/.cache/go-build" \
  -w /src golang:1.25.14 \
  go run . --listen 127.0.0.1:8025 --smtp 127.0.0.1:1025 --twilio 127.0.0.1:8200 --sendgrid '' --oursms '' --webhook '' >/dev/null
created=1
if [ "$(docker inspect -f '{{.HostConfig.NetworkMode}}' "$name")" != none ]; then
  echo "The fixture is not network-isolated." >&2
  exit 1
fi
if ! docker run --rm --pull=never --network "container:$name" \
  -e DEVLAB_SMS_APPLICATION_FIXTURE=1 -v "$sdk:/sdk:ro" -v "$root/scripts/fixtures/twilio-application-callback-sdk.cjs:/fixture.cjs:ro" \
  node:22-bookworm-slim node /fixture.cjs; then
  echo "The isolated SDK application callback check failed." >&2
  exit 1
fi
