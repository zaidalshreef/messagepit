#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 3 || $EUID -ne 0 ]]; then
  echo "Usage: sudo $0 <binary> <40-character source revision> <public origin>" >&2
  exit 2
fi

binary=$1
revision=$2
origin=$3
if [[ ! -f $binary || ! $revision =~ ^[[:xdigit:]]{40}$ || ! $origin =~ ^http://[[:alnum:]._-]+(:[0-9]+)?$ ]]; then
  echo "Invalid binary, revision, or public origin" >&2
  exit 2
fi
authority=${origin#http://}
web_port=80
if [[ $authority == *:* ]]; then web_port=${authority##*:}; fi
if [[ ! $web_port =~ ^[0-9]{1,5}$ ]] || ((10#$web_port < 1 || 10#$web_port > 65535)); then
  echo 'Invalid HTTP port' >&2
  exit 2
fi

digest=$(sha256sum "$binary" | awk '{print $1}')
release="/opt/mim-devlab/releases/$revision-$digest"
config=/etc/mim-devlab/mim-devlab.env
unit="$(dirname "$0")/mim-devlab.service"
install -d -m 0755 /opt/mim-devlab/releases "$release"
install -d -m 0700 /etc/mim-devlab

if [[ -e $release/mim-devlab ]] && ! cmp -s "$binary" "$release/mim-devlab"; then
  echo "A different binary already exists for revision $revision and digest $digest" >&2
  exit 1
fi
install -m 0755 "$binary" "$release/mim-devlab"

umask 077
backup_dir=$(mktemp -d /etc/mim-devlab/.deploy-backup.XXXXXX)
temporary_config=$(mktemp /etc/mim-devlab/.mim-devlab.env.XXXXXX)
keep_backup=false
cleanup() {
  rm -f "$temporary_config"
  if "$keep_backup"; then
    echo "Recovery files retained in $backup_dir" >&2
  else
    rm -rf "$backup_dir"
  fi
}
trap cleanup EXIT
had_config=false
previous_web_port=$web_port
if [[ -e $config ]]; then
  if grep -qE '^MP_UI_TLS_(CERT|KEY)=.' "$config"; then
    echo 'This installer supports the HTTP QA configuration only' >&2
    exit 1
  fi
  previous_bind=$(sed -n 's/^MP_UI_BIND_ADDR=//p' "$config")
  if [[ ! $previous_bind =~ :([0-9]+)$ ]]; then
    echo 'The existing UI bind address is invalid' >&2
    exit 1
  fi
  previous_web_port=${BASH_REMATCH[1]}
  cp -p "$config" "$backup_dir/mim-devlab.env"
  had_config=true
  if ! awk -v origin="$origin" -v port="$web_port" '
    /^MP_LOCAL_PUBLIC_URL=/ { print "MP_LOCAL_PUBLIC_URL=" origin; origins++; next }
    /^MP_UI_BIND_ADDR=/ { print "MP_UI_BIND_ADDR=0.0.0.0:" port; binds++; next }
    { print }
    END { if (origins != 1 || binds != 1) exit 1 }
  ' "$config" > "$temporary_config"; then
    echo 'The existing UI settings are missing or duplicated' >&2
    exit 1
  fi
else
  {
    printf '%s\n' \
      'MP_LOCAL_AUTH=true' \
      'MP_ALLOW_INSECURE_HTTP=true' \
      'MP_SMTP_AUTH_ALLOW_INSECURE=true' \
      'MP_LOCAL_ADMIN_USERNAME=admin' \
      'MP_DATABASE=/var/lib/mim-devlab/messagepit.db' \
      'MP_SMTP_BIND_ADDR=0.0.0.0:1025' \
      'MP_SENDGRID_BIND_ADDR=0.0.0.0:8100' \
      'MP_TWILIO_BIND_ADDR=0.0.0.0:8200' \
      'MP_OURSMS_BIND_ADDR=0.0.0.0:8201' \
      'MP_WEBHOOK_BIND_ADDR=0.0.0.0:8300'
    printf 'MP_UI_BIND_ADDR=0.0.0.0:%s\n' "$web_port"
    printf 'MP_LOCAL_PUBLIC_URL=%s\n' "$origin"
    printf 'MP_LOCAL_ADMIN_PASSWORD='
    od -An -N24 -tx1 /dev/urandom | tr -d ' \n'
    printf '\n'
  } > "$temporary_config"
fi

service_ready() {
  local pid port
  systemctl is-active --quiet mim-devlab.service || return 1
  pid=$(systemctl show --property=MainPID --value mim-devlab.service)
  [[ $pid =~ ^[0-9]+$ && $pid != 0 ]] || return 1
  curl -fsS --max-time 2 "http://127.0.0.1:$web_port/readyz" >/dev/null || return 1
  for port in "$web_port" 1025 8100 8200 8201 8300; do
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
had_unit=false
was_active=false
was_enabled=false
if [[ -f $unit_path ]]; then
  cp -p "$unit_path" "$backup_dir/mim-devlab.service"
  had_unit=true
fi
if systemctl is-active --quiet mim-devlab.service; then was_active=true; fi
if systemctl is-enabled --quiet mim-devlab.service; then was_enabled=true; fi

if mv "$temporary_config" "$config" &&
  install -m 0644 "$unit" "$unit_path" &&
  ln -sfn "$release" /opt/mim-devlab/current &&
  systemctl daemon-reload &&
  systemctl restart mim-devlab.service &&
  wait_for_ready &&
  systemctl enable mim-devlab.service >/dev/null; then
  echo "MIM DevLab is ready at $origin (revision $revision, SHA-256 $digest)"
  exit 0
fi

echo 'MIM DevLab deployment failed; restoring the previous service configuration' >&2
keep_backup=true
systemctl stop mim-devlab.service || true
if "$had_config"; then
  restore_config=$(mktemp /etc/mim-devlab/.restore.XXXXXX)
  if ! cp -p "$backup_dir/mim-devlab.env" "$restore_config" || ! mv "$restore_config" "$config"; then
    rm -f "$restore_config"
    echo 'Could not restore the previous environment file' >&2
    exit 1
  fi
  web_port=$previous_web_port
fi
if [[ -n $previous ]]; then
  ln -sfn "$previous" /opt/mim-devlab/current
else
  rm -f /opt/mim-devlab/current
fi
if "$had_unit"; then
  restore_unit=$(mktemp /etc/systemd/system/.mim-devlab.XXXXXX)
  if ! cp -p "$backup_dir/mim-devlab.service" "$restore_unit" || ! mv "$restore_unit" "$unit_path"; then
    rm -f "$restore_unit"
    echo 'Could not restore the previous service unit' >&2
    exit 1
  fi
else
  rm -f "$unit_path"
fi
if ! systemctl daemon-reload; then
  echo 'Could not reload the previous service unit' >&2
  exit 1
fi
if "$was_active"; then
  if ! systemctl restart mim-devlab.service || ! wait_for_ready; then
    echo 'The previous service could not be verified after rollback' >&2
    exit 1
  fi
elif ! "$was_enabled"; then
  systemctl disable mim-devlab.service >/dev/null 2>&1 || true
fi
keep_backup=false
exit 1
