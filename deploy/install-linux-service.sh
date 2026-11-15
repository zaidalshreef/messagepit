#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 3 || $EUID -ne 0 ]]; then
  echo "Usage: sudo $0 <binary> <40-character source revision> <public origin>" >&2
  exit 2
fi

binary=$1
revision=$2
origin=$3
if [[ ! -f $binary || ! $revision =~ ^[[:xdigit:]]{40}$ || ! $origin =~ ^http://[[:alnum:].:_-]+$ ]]; then
  echo "Invalid binary, revision, or public origin" >&2
  exit 2
fi

release="/opt/mim-devlab/releases/$revision"
config=/etc/mim-devlab/mim-devlab.env
unit="$(dirname "$0")/mim-devlab.service"
install -d -m 0755 /opt/mim-devlab/releases "$release"
install -d -m 0700 /etc/mim-devlab

if [[ -e $release/mim-devlab ]] && ! cmp -s "$binary" "$release/mim-devlab"; then
  echo "A different binary already exists for revision $revision" >&2
  exit 1
fi
install -m 0755 "$binary" "$release/mim-devlab"

if [[ ! -e $config ]]; then
  umask 077
  temporary_config=$(mktemp /etc/mim-devlab/.mim-devlab.env.XXXXXX)
  trap 'rm -f "$temporary_config"' EXIT
  {
    printf '%s\n' \
      'MP_LOCAL_AUTH=true' \
      'MP_ALLOW_INSECURE_HTTP=true' \
      'MP_SMTP_AUTH_ALLOW_INSECURE=true' \
      'MP_LOCAL_ADMIN_USERNAME=admin' \
      'MP_DATABASE=/var/lib/mim-devlab/messagepit.db' \
      'MP_UI_BIND_ADDR=0.0.0.0:8025' \
      'MP_SMTP_BIND_ADDR=0.0.0.0:1025' \
      'MP_SENDGRID_BIND_ADDR=0.0.0.0:8100' \
      'MP_TWILIO_BIND_ADDR=0.0.0.0:8200' \
      'MP_OURSMS_BIND_ADDR=0.0.0.0:8201' \
      'MP_WEBHOOK_BIND_ADDR=0.0.0.0:8300'
    printf 'MP_LOCAL_PUBLIC_URL=%s\n' "$origin"
    printf 'MP_LOCAL_ADMIN_PASSWORD='
    od -An -N24 -tx1 /dev/urandom | tr -d ' \n'
    printf '\n'
  } > "$temporary_config"
  mv "$temporary_config" "$config"
  trap - EXIT
fi

configured_origin=$(sed -n 's/^MP_LOCAL_PUBLIC_URL=//p' "$config")
if [[ $configured_origin != "$origin" ]] || grep -qE '^MP_UI_TLS_(CERT|KEY)=.' "$config"; then
  echo 'This installer expects the existing HTTP public origin and ports in the QA configuration' >&2
  exit 1
fi

service_ready() {
  local pid port
  systemctl is-active --quiet mim-devlab.service || return 1
  pid=$(systemctl show --property=MainPID --value mim-devlab.service)
  [[ $pid =~ ^[0-9]+$ && $pid != 0 ]] || return 1
  curl -fsS --max-time 2 http://127.0.0.1:8025/readyz >/dev/null || return 1
  for port in 8025 1025 8100 8200 8201 8300; do
    ss -H -ltnp "sport = :$port" | grep -Fq "pid=$pid," || return 1
  done
  sleep 1
  [[ $(systemctl show --property=MainPID --value mim-devlab.service) == "$pid" ]] &&
    systemctl is-active --quiet mim-devlab.service
}

wait_for_ready() {
  for attempt in {1..15}; do
    if service_ready; then return 0; fi
    sleep 1
  done
  return 1
}

previous=$(readlink /opt/mim-devlab/current || true)
unit_path=/etc/systemd/system/mim-devlab.service
backup_dir=$(mktemp -d /run/mim-devlab-deploy.XXXXXX)
trap 'rm -rf "$backup_dir"' EXIT
had_unit=false
was_active=false
was_enabled=false
if [[ -f $unit_path ]]; then
  cp -p "$unit_path" "$backup_dir/mim-devlab.service"
  had_unit=true
fi
if systemctl is-active --quiet mim-devlab.service; then was_active=true; fi
if systemctl is-enabled --quiet mim-devlab.service; then was_enabled=true; fi

if install -m 0644 "$unit" "$unit_path" &&
  ln -sfn "$release" /opt/mim-devlab/current &&
  systemctl daemon-reload &&
  systemctl restart mim-devlab.service &&
  wait_for_ready &&
  systemctl enable mim-devlab.service >/dev/null; then
  echo "MIM DevLab is ready at $origin (revision $revision)"
  exit 0
fi

echo 'MIM DevLab deployment failed; restoring the previous service configuration' >&2
systemctl stop mim-devlab.service || true
if [[ -n $previous ]]; then
  ln -sfn "$previous" /opt/mim-devlab/current
else
  rm -f /opt/mim-devlab/current
fi
if "$had_unit"; then
  cp -p "$backup_dir/mim-devlab.service" "$unit_path"
else
  rm -f "$unit_path"
fi
systemctl daemon-reload || true
if "$was_active"; then
  if ! systemctl restart mim-devlab.service || ! wait_for_ready; then
    echo 'The previous service could not be verified after rollback' >&2
  fi
elif ! "$was_enabled"; then
  systemctl disable mim-devlab.service >/dev/null 2>&1 || true
fi
exit 1
