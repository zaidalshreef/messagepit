#!/usr/bin/env bash
set -euo pipefail
if [ "$#" -ne 3 ]; then
  echo "Usage: $0 <Playwright CLI wrapper> <Go module cache> <Go build cache>" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd -P)"
cli="$1"
modules="$(cd "$2" && pwd -P)"
build_cache="$(cd "$3" && pwd -P)"
name="mim-devlab-json-schedule-browser-$$"
session="mim-devlab-json-schedule-browser-$$"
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
for port in 8077 8177; do
  if lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null 2>&1; then
    echo "Port $port is in use; refusing to use an existing workspace." >&2
    exit 1
  fi
done
docker run -d --pull=never --name "$name" -p 127.0.0.1:8077:8025 -p 127.0.0.1:8177:8100 \
  --tmpfs /tmp:rw,exec,nosuid,size=256m,mode=1777 -e MP_DATABASE=/tmp/devlab.db -e MP_DISABLE_VERSION_CHECK=1 \
  -e MP_OPEN_WORKSPACE=true -e GOPROXY=off -e GOSUMDB=off -v "$root:/src:ro" -v "$modules:/go/pkg/mod:ro" \
  -v "$build_cache:/root/.cache/go-build" -w /src golang:1.25.14 \
  go run . --listen 0.0.0.0:8025 --sendgrid 0.0.0.0:8100 --smtp 127.0.0.1:1025 --twilio '' --oursms '' --webhook '' >/dev/null
created=1
for attempt in {1..60}; do
  if curl -fsS http://127.0.0.1:8077/readyz >/dev/null 2>&1; then break; fi
  if [ "$attempt" -eq 60 ]; then echo "Disposable workspace did not become ready." >&2; exit 1; fi
  sleep 0.5
done
"$cli" -s="$session" open http://127.0.0.1:8077 >"../json-email-scheduling-evidence/browser.log" 2>&1
"$cli" -s="$session" run-code --filename "$root/scripts/fixtures/json-email-scheduling.browser.js" >>"../json-email-scheduling-evidence/browser.log" 2>&1
if ! rg -q '"result":"PASS"' "../json-email-scheduling-evidence/browser.log"; then
  echo "Browser did not report PASS; inspect its evidence log." >&2
  exit 1
fi
echo "PASS: JSON scheduled email browser workflow"
