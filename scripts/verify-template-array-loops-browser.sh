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
evidence="$root/../template-array-loop-evidence-20261114/browser"
mkdir -p "$evidence"
name="mim-devlab-template-loops-browser-$$"
session="mim-devlab-template-loops-browser-$$"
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
command -v npx >/dev/null 2>&1
for port in 8053 8054; do
  if lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null 2>&1; then
    echo "Port $port is in use; refusing to use an existing workspace." >&2
    exit 1
  fi
done

for mode in open local; do
  port=8053
  envs=(-e MP_OPEN_WORKSPACE=true)
  if [ "$mode" = local ]; then
    port=8054
    envs=(-e MP_LOCAL_AUTH=true -e MP_LOCAL_ADMIN_PASSWORD=synthetic-loop-admin-password -e MP_LOCAL_PUBLIC_URL=http://127.0.0.1:8054 -e MP_ALLOW_INSECURE_HTTP=true)
  fi
  docker run -d --pull=never --name "$name" -p "127.0.0.1:$port:8025" \
    --tmpfs /tmp:rw,exec,nosuid,size=256m,mode=1777 \
    -e MP_DATABASE=/tmp/devlab.db -e MP_DISABLE_VERSION_CHECK=1 -e GOPROXY=off -e GOSUMDB=off \
    "${envs[@]}" -v "$root:/src:ro" -v "$modules:/go/pkg/mod:ro" -v "$build_cache:/root/.cache/go-build" \
    -w /src golang:1.25.14 go run . --listen 0.0.0.0:8025 --smtp 127.0.0.1:1025 --sendgrid '' --twilio '' --oursms '' --webhook '' >/dev/null
  created=1
  for attempt in $(seq 1 120); do
    if curl --silent --fail --max-time 1 "http://127.0.0.1:$port/readyz" >/dev/null; then break; fi
    if [ "$attempt" = 120 ]; then
      echo "The synthetic $mode template workspace did not become ready." >&2
      exit 1
    fi
    sleep .25
  done
  mkdir -p "$evidence/$mode"
  cd "$evidence/$mode"
  "$cli" -s="$session" open "http://127.0.0.1:$port" > setup.log 2>&1
  "$cli" -s="$session" run-code --filename "$root/scripts/fixtures/template-array-loops.browser.js" > report.log 2>&1
  if ! rg -q '"result":"PASS"' report.log; then
    echo "The $mode browser flow did not report PASS; inspect its evidence log." >&2
    exit 1
  fi
  "$cli" -s="$session" close >/dev/null 2>&1
  docker rm -f "$name" >/dev/null
  created=0
  echo "PASS: $mode template array loops"
done
