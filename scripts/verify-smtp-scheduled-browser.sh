#!/usr/bin/env bash
set -euo pipefail
if [ "$#" -lt 3 ] || [ "$#" -gt 4 ] || { [ "$#" -eq 4 ] && [ "$4" != smtpapi ] && [ "$4" != substitutions ] && [ "$4" != recipient-variables ] && [ "$4" != variable-container ]; }; then
  echo "Usage: $0 <Playwright CLI wrapper> <Go module cache> <Go build cache> [smtpapi|substitutions|recipient-variables|variable-container]" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd -P)"
cli="$1"
modules="$(cd "$2" && pwd -P)"
build_cache="$(cd "$3" && pwd -P)"
evidence="../smtp-scheduled-capture-evidence"
if [ "${4:-}" = smtpapi ]; then evidence="../smtp-api-scheduling-evidence"; fi
browser_fixture="$root/scripts/fixtures/smtp-scheduled.browser.js"
if [ "${4:-}" = substitutions ]; then
  evidence="../smtp-event-metadata-evidence"
  browser_fixture="$root/scripts/fixtures/smtp-substitutions.browser.js"
fi
if [ "${4:-}" = recipient-variables ]; then
  evidence="../smtp-recipient-variables-evidence"
  browser_fixture="$root/scripts/fixtures/smtp-recipient-variables.browser.js"
fi
if [ "${4:-}" = variable-container ]; then
  evidence="../mime-variable-container-evidence"
  browser_fixture="$root/scripts/fixtures/smtp-recipient-variables.browser.js"
fi
mkdir -p "$evidence"
name="mim-devlab-smtp-browser-$$"
session="mim-devlab-smtp-browser-$$"
created=0
cleanup() {
  local result=$?
  trap - EXIT
  "$cli" -s="$session" close >/dev/null 2>&1 || true
  if [ "$created" = 1 ] && ! docker rm -f "$name" >/dev/null 2>&1; then result=1; fi
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
cd "$root"
for port in 8077 8078 8079; do
  if lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null 2>&1; then
    echo "Port $port is in use; refusing to use an existing workspace." >&2
    exit 1
  fi
done
for mode in open local standalone; do
  case "$mode" in open) port=8077 ;; local) port=8078 ;; standalone) port=8079 ;; esac
  envs=(-e MP_DATABASE=/tmp/devlab.db -e MP_DISABLE_VERSION_CHECK=1 -e GOPROXY=off -e GOSUMDB=off -e "MIM_DEVLAB_SMTP_SCHEDULE_FIXTURE=$mode" -e MIM_DEVLAB_SMTP_SCHEDULE_BROWSER=1)
  if [ "${4:-}" = smtpapi ]; then envs+=(-e MIM_DEVLAB_SMTP_API_FIXTURE=1); fi
  if [ "${4:-}" = substitutions ]; then envs+=(-e MIM_DEVLAB_SMTP_SUBSTITUTIONS_FIXTURE=1); fi
  if [ "${4:-}" = recipient-variables ]; then envs+=(-e MIM_DEVLAB_SMTP_RECIPIENT_VARIABLES_FIXTURE=1); fi
  if [ "${4:-}" = variable-container ]; then envs+=(-e MIM_DEVLAB_SMTP_RECIPIENT_VARIABLES_FIXTURE=1 -e MIM_DEVLAB_SMTP_VARIABLE_CONTAINER_FIXTURE=1); fi
  if [ "$mode" = open ]; then
    envs+=(-e MP_OPEN_WORKSPACE=true)
  elif [ "$mode" = local ]; then
    envs+=(-e MP_LOCAL_AUTH=true -e MP_LOCAL_ADMIN_PASSWORD=synthetic-scheduled-smtp-admin-password -e "MP_LOCAL_PUBLIC_URL=http://127.0.0.1:$port" -e MP_ALLOW_INSECURE_HTTP=true)
  fi
  docker run -d --pull=never --name "$name" -p "127.0.0.1:$port:8025" \
    --tmpfs /tmp:rw,exec,nosuid,size=256m,mode=1777 "${envs[@]}" \
    -v "$root:/src:ro" -v "$modules:/go/pkg/mod:ro" -v "$build_cache:/root/.cache/go-build" -w /src golang:1.25.14 \
    sh -c 'openssl req -x509 -newkey rsa:2048 -nodes -keyout /tmp/smtp-key.pem -out /tmp/smtp-cert.pem -days 1 -subj /CN=localhost -addext subjectAltName=DNS:localhost,IP:127.0.0.1 >/dev/null 2>&1 && exec go run . --listen 0.0.0.0:8025 --smtp 127.0.0.1:1025 --smtp-tls-cert /tmp/smtp-cert.pem --smtp-tls-key /tmp/smtp-key.pem --smtp-auth-allow-insecure --sendgrid "" --twilio "" --oursms "" --webhook ""' >/dev/null
  created=1
  docker exec "$name" python3 /src/scripts/fixtures/smtp-scheduled-runtime.py
  browser_url="http://127.0.0.1:$port"
  if [ "${4:-}" = variable-container ]; then browser_url="$browser_url?fixture=variable-container"; fi
  "$cli" -s="$session" open "$browser_url" >"$evidence/browser-$mode.log" 2>&1
  "$cli" -s="$session" run-code --filename "$browser_fixture" >>"$evidence/browser-$mode.log" 2>&1
  if ! rg -q '"result":"PASS"' "$evidence/browser-$mode.log"; then
    echo "Browser $mode did not report PASS; inspect its evidence log." >&2
    exit 1
  fi
  "$cli" -s="$session" close >/dev/null 2>&1 || true
  docker rm -f "$name" >/dev/null
  created=0
  echo "PASS: $mode scheduled SMTP browser workflow"
done
