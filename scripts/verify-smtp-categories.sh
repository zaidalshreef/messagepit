#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "Usage: $0 <Go module cache> <Go build cache>" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd -P)"
modules="$(cd "$1" && pwd -P)"
build_cache="$(cd "$2" && pwd -P)"
name="mim-devlab-smtp-category-$$"
created=0
scratch="$(mktemp -d "${TMPDIR:-/tmp}/mim-devlab-smtp-category.XXXXXXXX")"
cleanup() {
  local result=$?
  trap - EXIT
  if [ "$created" = 1 ] && ! docker rm -f "$name" >/dev/null 2>&1; then
    echo "Unable to clean up the isolated SMTP workspace." >&2
    result=1
  fi
  if ! rm -rf -- "$scratch"; then
    echo "Unable to clean up the temporary certificate." >&2
    result=1
  fi
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
umask 077
cat > "$scratch/openssl.cnf" <<'EOF'
[req]
distinguished_name=dn
x509_extensions=ext
prompt=no
[dn]
CN=127.0.0.1
[ext]
subjectAltName=IP:127.0.0.1,DNS:localhost
basicConstraints=critical,CA:TRUE
keyUsage=critical,digitalSignature,keyCertSign,keyEncipherment
extendedKeyUsage=serverAuth
EOF
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -config "$scratch/openssl.cnf" \
  -keyout "$scratch/key.pem" -out "$scratch/cert.pem" >/dev/null 2>&1

for mode in standalone open local starttls implicit; do
  fixture="$mode"
  tls=none
  envs=(-e MP_DATABASE=/tmp/devlab.db -e MP_DISABLE_VERSION_CHECK=1 -e GOPROXY=off -e GOSUMDB=off)
  case "$mode" in
    standalone)
      envs+=(-e MIM_DEVLAB_SMTP_CATEGORY_EVENTS=1 -e MP_EMAIL_WEBHOOK_URL=http://127.0.0.1:19090/events)
      ;;
    open)
      envs+=(-e MP_OPEN_WORKSPACE=true)
      ;;
    local|starttls|implicit)
      fixture=local
      envs+=(-e MP_LOCAL_AUTH=true -e MP_LOCAL_ADMIN_PASSWORD=synthetic-smtp-category-admin-password -e MP_LOCAL_PUBLIC_URL=http://127.0.0.1:8025 -e MP_ALLOW_INSECURE_HTTP=true)
      if [ "$mode" = local ]; then
        envs+=(-e MP_SMTP_AUTH_ALLOW_INSECURE=true)
      else
        tls="$mode"
        envs+=(-e MP_SMTP_TLS_CERT=/fixtures/cert.pem -e MP_SMTP_TLS_KEY=/fixtures/key.pem)
        if [ "$mode" = starttls ]; then
          envs+=(-e MP_SMTP_REQUIRE_STARTTLS=true)
        else
          envs+=(-e MP_SMTP_REQUIRE_TLS=true)
        fi
      fi
      ;;
  esac
  envs+=(-e "MIM_DEVLAB_SMTP_CATEGORY_FIXTURE=$fixture" -e "MIM_DEVLAB_SMTP_CATEGORY_TLS=$tls")
  docker run -d --pull=never --name "$name" --network none \
    --tmpfs /tmp:rw,exec,nosuid,size=256m,mode=1777 "${envs[@]}" \
    -v "$scratch:/fixtures:ro" -v "$root:/src:ro" -v "$modules:/go/pkg/mod:ro" \
    -v "$build_cache:/root/.cache/go-build" -w /src golang:1.25.14 \
    go run . --listen 127.0.0.1:8025 --smtp 127.0.0.1:1025 --sendgrid '' --twilio '' --oursms '' --webhook '' >/dev/null
  created=1
  if [ "$(docker inspect -f '{{.HostConfig.NetworkMode}}' "$name")" != none ]; then
    echo "The SMTP workspace is not network-isolated." >&2
    exit 1
  fi
  ready=false
  for _attempt in $(seq 1 90); do
    if docker exec "$name" python3 -c 'import urllib.request; urllib.request.urlopen("http://127.0.0.1:8025/readyz",timeout=1).read()' >/dev/null 2>&1; then
      ready=true
      break
    fi
    if [ "$(docker inspect -f '{{.State.Running}}' "$name" 2>/dev/null || true)" != true ]; then break; fi
    sleep 1
  done
  if [ "$ready" != true ]; then
    echo "The disposable $mode workspace did not become ready." >&2
    exit 1
  fi
  docker exec "$name" python3 /src/scripts/fixtures/smtp-categories-runtime.py
  docker rm -f "$name" >/dev/null
  created=0
done
