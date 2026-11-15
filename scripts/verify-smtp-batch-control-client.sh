#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -lt 2 ] || [ "$#" -gt 3 ]; then
  echo "Usage: $0 <Go module cache> <Go build cache> [standalone|open|local|rqlite|implicit_tls]" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd -P)"
modules="$(cd "$1" && pwd -P)"
build_cache="$(cd "$2" && pwd -P)"
app="mim-devlab-smtp-batch-client-$$"
node="mim-devlab-smtp-batch-rqlite-$$"
image="rqlite/rqlite@sha256:f9a1d17e4e0589c9ed9eee88f9cacb8eb45dc645bcd12051d00b1e6111035226"
app_created=0
node_created=0

remove_app() {
  if [ "$app_created" = 1 ]; then
    docker stop --time 3 "$app" >/dev/null 2>&1 || true
    docker rm "$app" >/dev/null
    app_created=0
  fi
}
remove_node() {
  if [ "$node_created" = 1 ]; then
    docker stop --time 3 "$node" >/dev/null 2>&1 || true
    docker rm "$node" >/dev/null
    node_created=0
  fi
}
cleanup() {
  local result=$?
  trap - EXIT
  remove_app || result=1
  remove_node || result=1
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

modes=(standalone open local rqlite implicit_tls)
if [ "$#" -eq 3 ]; then
  case "$3" in
    standalone|open|local|rqlite|implicit_tls) modes=("$3") ;;
    *) echo "Unknown fixture mode: $3" >&2; exit 2 ;;
  esac
fi

for mode in "${modes[@]}"; do
  network=none
  database=/tmp/devlab.db
  if [ "$mode" = rqlite ]; then
    docker run -d --pull=never --name "$node" --network none --read-only --cap-drop ALL \
      --security-opt no-new-privileges \
      --tmpfs /rqlite/file:rw,nosuid,size=128m,uid=1000,gid=1000 \
      --tmpfs /tmp:rw,nosuid,size=16m,mode=1777 "$image" \
      -node-id=1 -http-addr=127.0.0.1:4001 -http-adv-addr=127.0.0.1:4001 \
      -raft-addr=127.0.0.1:4002 -raft-adv-addr=127.0.0.1:4002 >/dev/null
    node_created=1
    if [ "$(docker inspect -f '{{.HostConfig.NetworkMode}}' "$node")" != none ]; then
      echo "The rqlite fixture is not network-isolated." >&2
      exit 1
    fi
    docker run --rm --pull=never --network "container:$node" --entrypoint python3 mim-devlab-tools:go1.25-jq -c '
import http.client, time
for attempt in range(120):
    try:
        connection = http.client.HTTPConnection("127.0.0.1", 4001, timeout=1)
        connection.request("GET", "/readyz?leader")
        response = connection.getresponse()
        response.read()
        connection.close()
        if response.status == 200:
            break
    except Exception:
        pass
    if attempt == 119:
        raise SystemExit("isolated rqlite node did not become ready")
    time.sleep(.2)
'
    network="container:$node"
    database=http://127.0.0.1:4001
  fi
  envs=(-e "MP_DATABASE=$database" -e MP_DISABLE_VERSION_CHECK=1 -e GOPROXY=off -e GOSUMDB=off)
  if [ "$mode" = open ]; then
    envs+=(-e MP_OPEN_WORKSPACE=1)
  elif [ "$mode" = local ]; then
    envs+=(-e MP_LOCAL_AUTH=1 -e MP_LOCAL_ADMIN_PASSWORD=synthetic-email-admin-password \
      -e MP_LOCAL_PUBLIC_URL=http://127.0.0.1:8025 -e MP_ALLOW_INSECURE_HTTP=true \
      -e MP_SMTP_AUTH_ALLOW_INSECURE=true)
  elif [ "$mode" = implicit_tls ]; then
    envs+=(-e MP_SMTP_REQUIRE_TLS=true)
  fi
  docker run -d --pull=never --name "$app" --network "$network" \
    --tmpfs /tmp:rw,exec,nosuid,size=256m,mode=1777 "${envs[@]}" \
    -v "$root:/src:ro" -v "$modules:/go/pkg/mod:ro" -v "$build_cache:/root/.cache/go-build" \
    -w /src golang:1.25.14 sh -c 'openssl req -x509 -newkey rsa:2048 -nodes -keyout /tmp/smtp-key.pem -out /tmp/smtp-cert.pem -days 1 -subj /CN=localhost -addext subjectAltName=DNS:localhost,IP:127.0.0.1 >/dev/null 2>&1 && exec go run . --listen 127.0.0.1:8025 --sendgrid 127.0.0.1:8100 --smtp 127.0.0.1:1025 --smtp-tls-cert /tmp/smtp-cert.pem --smtp-tls-key /tmp/smtp-key.pem --twilio "" --oursms "" --webhook ""' >/dev/null
  app_created=1
  if [ "$mode" != rqlite ] && [ "$(docker inspect -f '{{.HostConfig.NetworkMode}}' "$app")" != none ]; then
    echo "The SMTP fixture is not network-isolated." >&2
    exit 1
  fi
  docker exec "$app" python3 /src/scripts/fixtures/smtp-batch-control-client.py "$mode"
  remove_app
  if [ "$mode" = rqlite ]; then
    if output="$(docker run --rm --pull=never --network "container:$node" \
      --tmpfs /tmp:rw,exec,nosuid,size=256m,mode=1777 \
      -v "$root:/src:ro" -v "$modules:/go/pkg/mod:ro" -v "$build_cache:/root/.cache/go-build" \
      -w /src -e GOPROXY=off -e GOSUMDB=off -e MP_TEST_DATABASE=http://127.0.0.1:4001 \
      -e MIM_DEVLAB_RQLITE_SMTP_BATCH_TEST=1 golang:1.25.14 \
      go test ./internal/storage -run '^TestRqliteSMTPBatchControls$' -count=1 -timeout=3m -v 2>&1)"; then
      printf '%s\n' "$output"
    else
      printf '%s\n' "$output" >&2
      exit 1
    fi
    case "$output" in
      *"=== RUN   TestRqliteSMTPBatchControls"*"--- PASS: TestRqliteSMTPBatchControls"*) ;;
      *) echo "The required rqlite storage test did not run and pass" >&2; exit 1 ;;
    esac
  fi
  remove_node
done
