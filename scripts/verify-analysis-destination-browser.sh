#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -ne 3 ]; then
  echo "Usage: $0 <Node modules> <Go module cache> <Go build cache>" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd -P)"
modules="$(cd "$1" && pwd -P)"
go_modules="$(cd "$2" && pwd -P)"
go_cache="$(cd "$3" && pwd -P)"
cli="${PLAYWRIGHT_CLI:-${CODEX_HOME:-$HOME/.codex}/skills/playwright/scripts/playwright_cli.sh}"
name="mim-devlab-analysis-destination-$$"
session="analysis-destination-$$"
build_dir="$(mktemp -d "$root/../analysis-destination-build.XXXXXX")"
evidence="$(mktemp -d "$root/../analysis-destination-evidence.XXXXXX")"
created=0
browser_open=0
cleanup() {
  local result=$?
  trap - EXIT
  if [ "$browser_open" = 1 ]; then
    "$cli" -s="$session" close >/dev/null 2>&1 || true
  fi
  if [ "$created" = 1 ] && ! docker rm -f "$name" >/dev/null 2>&1; then
    echo "Unable to remove the disposable browser workspace." >&2
    result=1
  fi
  rm -rf "$build_dir"
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

for port in 8079 8179; do
  if lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null 2>&1; then
    echo "Port $port is already in use; refusing to use an existing workspace." >&2
    exit 1
  fi
done
mkdir -p "$build_dir/server/ui"
cp -R "$root/server/ui-src" "$build_dir/server/ui-src"
cp "$root/package.json" "$root/esbuild.config.mjs" "$root/eslint.config.js" "$root/.gitignore" "$build_dir/"
if ! cp -cR "$modules" "$build_dir/node_modules" 2>/dev/null; then
  rm -rf "$build_dir/node_modules"
  cp -R "$modules" "$build_dir/node_modules"
fi
if ! (cd "$build_dir" && ./node_modules/.bin/eslint --max-warnings 0 server/ui-src/components/message/MessageItem.vue server/ui-src/components/message/SpamAssassin.vue server/ui-src/stores/locale.js && ./node_modules/.bin/prettier --check server/ui-src/components/message/MessageItem.vue server/ui-src/components/message/SpamAssassin.vue server/ui-src/stores/locale.js) >"$evidence/lint.log" 2>&1; then
  echo "Focused frontend checks failed; inspect $evidence/lint.log." >&2
  exit 1
fi
if ! (cd "$build_dir" && npm run build) >"$evidence/build.log" 2>&1; then
  echo "Frontend build failed; inspect $evidence/build.log." >&2
  exit 1
fi
docker run -d --pull=never --name "$name" \
  -p 127.0.0.1:8079:8025 -p 127.0.0.1:8179:8100 \
  --tmpfs /tmp:rw,exec,nosuid,size=256m,mode=1777 \
  -e MP_DATABASE=/tmp/devlab.db -e MP_ENABLE_SPAMASSASSIN=127.0.0.1:1 \
  -e MP_DISABLE_VERSION_CHECK=1 -e GOPROXY=off -e GOSUMDB=off \
  -v "$root:/src:ro" -v "$build_dir/server/ui/dist:/src/server/ui/dist:ro" \
  -v "$go_modules:/go/pkg/mod:ro" -v "$go_cache:/root/.cache/go-build" -w /src golang:1.25.14 \
  go run . --listen 0.0.0.0:8025 --sendgrid 0.0.0.0:8100 --smtp 127.0.0.1:1025 --twilio '' --oursms '' --webhook '' >/dev/null
created=1
for ((attempt = 0; attempt < 60; attempt++)); do
  if curl -fsS --max-time 2 http://127.0.0.1:8079/readyz >/dev/null 2>&1; then break; fi
  if [ "$(docker inspect -f '{{.State.Running}}' "$name" 2>/dev/null || true)" != true ]; then
    docker logs "$name" >"$evidence/startup.log" 2>&1 || true
    echo "Disposable workspace exited before readiness." >&2
    exit 1
  fi
  sleep 1
done
curl -fsS --max-time 2 http://127.0.0.1:8079/readyz >/dev/null
cd "$evidence"
"$cli" -s="$session" open http://127.0.0.1:8079 >browser.log 2>&1
browser_open=1
if ! "$cli" -s="$session" run-code --filename "$root/scripts/fixtures/analysis-destination.browser.js" >>browser.log 2>&1; then
  echo "Browser check failed; inspect $evidence/browser.log." >&2
  exit 1
fi
if ! grep -q '"result":"PASS"' browser.log; then
  echo "Browser check did not report PASS; inspect $evidence/browser.log." >&2
  exit 1
fi
echo "PASS: analysis destination browser check; evidence: $evidence"
