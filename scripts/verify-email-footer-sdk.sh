#!/usr/bin/env bash
set -euo pipefail
if [ "$#" -lt 3 ] || [ "$#" -gt 4 ]; then
  echo "Usage: $0 <SDK prefix> <Go module cache> <Go build cache> [email-footer-sdk|json-mail-bcc-sdk|json-mail-tracking-sdk]" >&2
  exit 2
fi
fixture="${4:-email-footer-sdk}"
case "$fixture" in
  email-footer-sdk) fixture_env=DEVLAB_EMAIL_FOOTER_FIXTURE ;;
  json-mail-bcc-sdk) fixture_env=DEVLAB_EMAIL_BCC_FIXTURE ;;
  json-mail-tracking-sdk) fixture_env=DEVLAB_EMAIL_TRACKING_FIXTURE ;;
  *) echo "Unsupported SDK fixture" >&2; exit 2 ;;
esac
root="$(cd "$(dirname "$0")/.." && pwd -P)"
sdk="$(cd "$1" && pwd -P)"
modules="$(cd "$2" && pwd -P)"
build_cache="$(cd "$3" && pwd -P)"
name="mim-devlab-footer-sdk-$$"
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
  -e MP_DISABLE_VERSION_CHECK=1 -e MP_SENDGRID_API_KEY=SG.synthetic-email-footer-key \
  -v "$root:/src:ro" -v "$modules:/go/pkg/mod:ro" -v "$build_cache:/root/.cache/go-build" \
  -w /src golang:1.25.14 \
  go run . --listen 127.0.0.1:8025 --smtp 127.0.0.1:1025 --sendgrid 127.0.0.1:8100 --twilio '' --oursms '' --webhook '' >/dev/null
created=1
if [ "$(docker inspect -f '{{.HostConfig.NetworkMode}}' "$name")" != none ]; then
  echo "The fixture is not network-isolated." >&2
  exit 1
fi
docker run --rm --pull=never --network "container:$name" --read-only --tmpfs /tmp:rw,nosuid,size=16m \
  -e "$fixture_env=1" -e NO_PROXY=127.0.0.1 -e no_proxy=127.0.0.1 \
  -v "$sdk:/sdk:ro" -v "$root/scripts/fixtures/$fixture.cjs:/fixture.cjs:ro" \
  node:22-bookworm-slim node /fixture.cjs
