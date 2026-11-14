#!/usr/bin/env bash
set -euo pipefail
if [ "$#" -lt 2 ] || [ "$#" -gt 3 ] || { [ "$#" -eq 3 ] && [ "$3" != smtpapi ] && [ "$3" != substitutions ] && [ "$3" != recipient-variables ] && [ "$3" != variable-container ]; }; then
  echo "Usage: $0 <Go module cache> <Go build cache> [smtpapi|substitutions|recipient-variables|variable-container]" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd -P)"
modules="$(cd "$1" && pwd -P)"
build_cache="$(cd "$2" && pwd -P)"
legacy="$(mktemp -d "${TMPDIR:-/tmp}/mim-devlab-legacy-smtp.XXXXXXXX")"
name="mim-devlab-smtp-rollback-$$"
volume="mim-devlab-smtp-rollback-$$"
created=0
volume_created=0
cleanup() {
  local result=$?
  trap - EXIT
  if [ "$created" = 1 ] && ! docker rm -f "$name" >/dev/null 2>&1; then result=1; fi
  if [ "$volume_created" = 1 ] && ! docker volume rm "$volume" >/dev/null 2>&1; then result=1; fi
  if [ -d "$legacy" ]; then rm -r "$legacy"; fi
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
legacy_ref=c83daad
if [ "${3:-}" = smtpapi ]; then legacy_ref=30957a4; fi
if [ "${3:-}" = substitutions ]; then legacy_ref=2469c13; fi
if [ "${3:-}" = recipient-variables ]; then legacy_ref=4a1c3d6; fi
if [ "${3:-}" = variable-container ]; then legacy_ref=ee2bc94; fi
git -C "$root" archive "$legacy_ref" | tar -xf - -C "$legacy"
docker volume create --label org.mim.devlab.smtp-rollback="$volume" "$volume" >/dev/null
volume_created=1

for phase in enqueue legacy resume; do
  source_dir="$root"
  if [ "$phase" = legacy ]; then source_dir="$legacy"; fi
  envs=(-e MP_DATABASE=/state/devlab.db -e MP_DISABLE_VERSION_CHECK=1 -e GOPROXY=off -e GOSUMDB=off -e MIM_DEVLAB_SMTP_ROLLBACK_FIXTURE=1)
  if [ "${3:-}" = smtpapi ]; then envs+=(-e MIM_DEVLAB_SMTP_API_FIXTURE=1); fi
  if [ "${3:-}" = substitutions ]; then envs+=(-e MIM_DEVLAB_SMTP_SUBSTITUTIONS_FIXTURE=1); fi
  if [ "${3:-}" = recipient-variables ]; then envs+=(-e MIM_DEVLAB_SMTP_RECIPIENT_VARIABLES_FIXTURE=1); fi
  if [ "${3:-}" = variable-container ]; then envs+=(-e MIM_DEVLAB_SMTP_RECIPIENT_VARIABLES_FIXTURE=1 -e MIM_DEVLAB_SMTP_VARIABLE_CONTAINER_FIXTURE=1); fi
  if [ "$phase" = enqueue ]; then envs+=(-e MP_IGNORE_DUPLICATE_IDS=true); fi
  docker run -d --pull=never --name "$name" --network none "${envs[@]}" \
    --tmpfs /tmp:rw,exec,nosuid,size=256m,mode=1777 -v "$volume:/state" \
    -v "$source_dir:/src:ro" -v "$root:/fixtures:ro" -v "$modules:/go/pkg/mod:ro" \
    -v "$build_cache:/root/.cache/go-build" -w /src golang:1.25.14 \
    go run . --listen 127.0.0.1:8025 --smtp 127.0.0.1:1025 --sendgrid 127.0.0.1:8100 --twilio '' --oursms '' --webhook '' >/dev/null
  created=1
  if [ "$(docker inspect -f '{{.HostConfig.NetworkMode}}' "$name")" != none ]; then
    echo "The rollback workspace is not network-isolated." >&2
    exit 1
  fi
  docker exec "$name" python3 /fixtures/scripts/fixtures/smtp-scheduled-rollback.py "$phase"
  docker rm -f "$name" >/dev/null
  created=0
done
