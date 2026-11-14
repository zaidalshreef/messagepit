#!/usr/bin/env bash
set -euo pipefail
if [ "$#" -lt 2 ] || [ "$#" -gt 3 ] || { [ "$#" -eq 3 ] && [ "$3" != smtpapi ] && [ "$3" != substitutions ] && [ "$3" != recipient-variables ] && [ "$3" != variable-container ]; }; then
  echo "Usage: $0 <Go module cache> <Go build cache> [smtpapi|substitutions|recipient-variables|variable-container]" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd -P)"
modules="$(cd "$1" && pwd -P)"
build_cache="$(cd "$2" && pwd -P)"
name="mim-devlab-scheduled-smtp-$$"
created=0
cleanup() {
  local result=$?
  trap - EXIT
  if [ "$created" = 1 ] && ! docker rm -f "$name" >/dev/null 2>&1; then
    echo "Unable to clean up the isolated SMTP workspace." >&2
    result=1
  fi
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

for mode in standalone open local; do
  envs=(-e MP_DATABASE=/tmp/devlab.db -e MP_DISABLE_VERSION_CHECK=1 -e GOPROXY=off -e GOSUMDB=off -e "MIM_DEVLAB_SMTP_SCHEDULE_FIXTURE=$mode")
  if [ "${3:-}" = smtpapi ]; then envs+=(-e MIM_DEVLAB_SMTP_API_FIXTURE=1); fi
  if [ "${3:-}" = substitutions ]; then envs+=(-e MIM_DEVLAB_SMTP_SUBSTITUTIONS_FIXTURE=1); fi
  if [ "${3:-}" = recipient-variables ]; then envs+=(-e MIM_DEVLAB_SMTP_RECIPIENT_VARIABLES_FIXTURE=1); fi
  if [ "${3:-}" = variable-container ]; then envs+=(-e MIM_DEVLAB_SMTP_RECIPIENT_VARIABLES_FIXTURE=1 -e MIM_DEVLAB_SMTP_VARIABLE_CONTAINER_FIXTURE=1 -e MIM_DEVLAB_CAPTURE_API=127.0.0.1:8026); fi
  if [ "$mode" = open ]; then
    envs+=(-e MP_OPEN_WORKSPACE=true)
  elif [ "$mode" = local ]; then
    envs+=(-e MP_LOCAL_AUTH=true -e MP_LOCAL_ADMIN_PASSWORD=synthetic-scheduled-smtp-admin-password -e MP_LOCAL_PUBLIC_URL=http://127.0.0.1:8025 -e MP_ALLOW_INSECURE_HTTP=true)
  else
    envs+=(-e MP_IGNORE_DUPLICATE_IDS=true)
    if [ "${3:-}" = substitutions ]; then envs+=(-e MP_EMAIL_WEBHOOK_URL=http://127.0.0.1:19090/events); fi
  fi
  docker run -d --pull=never --name "$name" --network none \
    --tmpfs /tmp:rw,exec,nosuid,size=256m,mode=1777 "${envs[@]}" \
    -v "$root:/src:ro" -v "$modules:/go/pkg/mod:ro" \
    -v "$build_cache:/root/.cache/go-build" -w /src golang:1.25.14 \
    sh -c 'openssl req -x509 -newkey rsa:2048 -nodes -keyout /tmp/smtp-key.pem -out /tmp/smtp-cert.pem -days 1 -subj /CN=localhost -addext subjectAltName=DNS:localhost,IP:127.0.0.1 >/dev/null 2>&1 && exec go run . --listen 127.0.0.1:8025 --smtp 127.0.0.1:1025 --smtp-tls-cert /tmp/smtp-cert.pem --smtp-tls-key /tmp/smtp-key.pem --smtp-auth-allow-insecure --sendgrid "${MIM_DEVLAB_CAPTURE_API:-}" --twilio "" --oursms "" --webhook ""' >/dev/null
  created=1
  if [ "$(docker inspect -f '{{.HostConfig.NetworkMode}}' "$name")" != none ]; then
    echo "The SMTP workspace is not network-isolated." >&2
    exit 1
  fi
  docker exec "$name" python3 /src/scripts/fixtures/smtp-scheduled-runtime.py
  docker rm -f "$name" >/dev/null
  created=0
done
