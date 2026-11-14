#!/usr/bin/env bash
set -euo pipefail
if [ "$#" -ne 4 ]; then
  echo "Usage: $0 <Playwright CLI wrapper> <Go module cache> <Go build cache> <Twilio Node SDK directory>" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd -P)"
cli="$1"
modules="$(cd "$2" && pwd -P)"
build_cache="$(cd "$3" && pwd -P)"
sdk="$(cd "$4" && pwd -P)"
evidence="${DEVLAB_INBOUND_SMS_EVIDENCE:-$root/../inbound-sms-workflow-evidence-20261114/browser}"
mkdir -p "$evidence"
evidence="$(cd "$evidence" && pwd -P)"
name="mim-devlab-inbound-sms-browser-$$"
session="mim-devlab-inbound-sms-browser-$$"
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

for port in 8050 19050; do
  if lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null 2>&1; then
    echo "Port $port is in use; refusing to use an existing workspace." >&2
    exit 1
  fi
done

docker run -d --pull=never --name "$name" \
  -p 127.0.0.1:8050:8025 -p 127.0.0.1:19050:19084 \
  --tmpfs /tmp:rw,exec,nosuid,size=256m,mode=1777 --tmpfs /state:rw,nosuid,size=64m,mode=1777 \
  -e MP_DATABASE=/state/devlab.db -e MP_DISABLE_VERSION_CHECK=1 -e GOPROXY=off -e GOSUMDB=off \
  -e MP_LOCAL_AUTH=true -e MP_LOCAL_ADMIN_PASSWORD=synthetic-inbound-admin-password \
  -e MP_LOCAL_PUBLIC_URL=http://127.0.0.1:8050 -e MP_ALLOW_INSECURE_HTTP=true \
  -e MP_TWILIO_AUTH_TOKEN=synthetic-inbound-signing-key \
  -e DEVLAB_SYNTHETIC_INBOUND_SMS_FIXTURE=1 -e SSL_CERT_FILE=/state/ca.crt \
  -v "$root:/src:ro" -v "$modules:/go/pkg/mod:ro" -v "$build_cache:/root/.cache/go-build" \
  -w /src golang:1.25.14 sh -c '
    printf "{\"targets\":[]}" > /state/incoming-policy.json
    openssl req -x509 -newkey rsa:2048 -nodes -keyout /state/receiver.key -out /state/receiver.crt -days 1 -subj /CN=localhost -addext subjectAltName=DNS:localhost,IP:127.0.0.1 >/dev/null 2>&1
    cp /state/receiver.crt /state/ca.crt
    python3 /src/scripts/fixtures/simulated-inbound-sms-receiver.py &
    exec go run . --listen 0.0.0.0:8025 --smtp 127.0.0.1:1025 --twilio "" --sendgrid "" --oursms "" --webhook "" --scoped-inbound-sms-policy-file /state/incoming-policy.json
  ' >/dev/null
created=1
for attempt in $(seq 1 120); do
  if curl --silent --fail --max-time 1 http://127.0.0.1:8050/readyz >/dev/null && curl --silent --fail --max-time 1 http://127.0.0.1:19050/fixture >/dev/null; then
    break
  fi
  if [ "$attempt" = 120 ]; then
    echo "The synthetic incoming SMS workspace did not become ready." >&2
    exit 1
  fi
  sleep .25
done
cd "$evidence"
"$cli" -s="$session" open http://127.0.0.1:8050 > setup.log 2>&1
"$cli" -s="$session" run-code --filename "$root/scripts/fixtures/simulated-inbound-sms.browser.js" > report.log 2>&1
if ! rg -q '"result":"PASS"' report.log; then
  echo "Incoming SMS browser flow did not report PASS; inspect the evidence log." >&2
  exit 1
fi
curl --silent --fail --max-time 5 http://127.0.0.1:19050/events > events.json
node "$root/scripts/fixtures/simulated-inbound-sms-sdk.cjs" "$sdk" "$evidence/events.json"
echo "PASS: simulated incoming SMS browser and activity"
