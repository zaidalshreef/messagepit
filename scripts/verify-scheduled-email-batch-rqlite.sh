#!/usr/bin/env bash
set -euo pipefail
if [ "$#" -ne 2 ]; then
  echo "Usage: $0 <Go module cache> <Go build cache>" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd -P)"
modules="$(cd "$1" && pwd -P)"
build_cache="$(cd "$2" && pwd -P)"
name="mim-devlab-email-batch-rqlite-$$"
image="rqlite/rqlite@sha256:f9a1d17e4e0589c9ed9eee88f9cacb8eb45dc645bcd12051d00b1e6111035226"
created=0
cleanup() {
  local result=$?
  trap - EXIT
  if [ "$created" = 1 ]; then
    docker stop --time 3 "$name" >/dev/null 2>&1 || true
    if ! docker rm "$name" >/dev/null 2>&1; then result=1; fi
  fi
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

docker run -d --pull=never --name "$name" --network none --read-only --cap-drop ALL \
  --security-opt no-new-privileges \
  --tmpfs /rqlite/file:rw,nosuid,size=128m,uid=1000,gid=1000 \
  --tmpfs /tmp:rw,nosuid,size=16m,mode=1777 "$image" \
  -node-id=1 -http-addr=127.0.0.1:4001 -http-adv-addr=127.0.0.1:4001 \
  -raft-addr=127.0.0.1:4002 -raft-adv-addr=127.0.0.1:4002 >/dev/null
created=1
if [ "$(docker inspect -f '{{.HostConfig.NetworkMode}}' "$name")" != none ]; then
  echo "The rqlite fixture is not network-isolated." >&2
  exit 1
fi
docker run --rm --pull=never --network "container:$name" --entrypoint python3 mim-devlab-tools:go1.25-jq -c '
import time, urllib.request
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
for _ in range(120):
    try:
        with opener.open("http://127.0.0.1:4001/readyz?leader", timeout=1) as response:
            if response.status == 200:
                break
    except Exception:
        pass
    time.sleep(.2)
else:
    raise SystemExit("isolated rqlite node was not ready")
'
for package in ./internal/storage ./internal/sendgrid; do
  if [ "$package" = ./internal/storage ]; then
    test_name=TestRqliteScheduledEmailBatchLifecycle
  else
    test_name=TestRqliteScheduledBatchProviderLifecycle
  fi
  if output="$(docker run --rm --pull=never --network "container:$name" \
    --tmpfs /tmp:rw,exec,nosuid,size=256m,mode=1777 \
    -v "$root:/src:ro" -v "$modules:/go/pkg/mod:ro" -v "$build_cache:/root/.cache/go-build" \
    -w /src -e GOPROXY=off -e GOSUMDB=off -e MP_TEST_DATABASE=http://127.0.0.1:4001 \
    -e MIM_DEVLAB_RQLITE_EMAIL_BATCH_TEST=1 golang:1.25.14 \
    go test "$package" -run "^${test_name}$" -count=1 -timeout=3m -v 2>&1)"; then
    printf '%s\n' "$output"
  else
    printf '%s\n' "$output" >&2
    exit 1
  fi
  case "$output" in
    *"=== RUN   $test_name"*"--- PASS: $test_name"*) ;;
    *) echo "The required rqlite test did not run and pass: $test_name" >&2; exit 1 ;;
  esac
done
