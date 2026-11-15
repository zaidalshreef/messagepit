#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 3 || $EUID -ne 0 ]]; then
  echo "Usage: sudo $0 <binary> <40-character source revision> <public origin>" >&2
  exit 2
fi

binary=$1
revision=$2
origin=$3
if [[ ! -f $binary || ! $revision =~ ^[[:xdigit:]]{40}$ || $origin != https://devmsg.mim.gov.sa ]]; then
  echo 'Invalid binary, revision, or public origin' >&2
  exit 2
fi

for command in curl openssl podman python3 systemctl; do
  command -v "$command" >/dev/null || { echo "Missing required command: $command" >&2; exit 1; }
done

runtime_image=localhost/mim-devlab-runtime:cached
runtime_image_id=sha256:0830b42059af384dcca1bbbdab5862fc1c6323f885967999d379859ba549594a
if [[ $(podman image inspect --format '{{.Id}}' "$runtime_image") != "$runtime_image_id" ]]; then
  echo 'The cached rootful Podman runtime image is missing or has changed' >&2
  exit 1
fi

mailcow_cert=/opt/mailcow-dockerized/data/assets/ssl/cert.pem
mailcow_key=/opt/mailcow-dockerized/data/assets/ssl/key.pem
openssl x509 -in "$mailcow_cert" -noout -checkhost devmsg.mim.gov.sa >/dev/null
openssl x509 -in "$mailcow_cert" -noout -checkend 604800 >/dev/null
cert_key=$(openssl x509 -in "$mailcow_cert" -pubkey -noout | openssl pkey -pubin -outform DER | sha256sum | awk '{print $1}')
private_key=$(openssl pkey -in "$mailcow_key" -pubout -outform DER | sha256sum | awk '{print $1}')
if [[ $cert_key != "$private_key" ]]; then
  echo 'The TLS certificate does not match its private key' >&2
  exit 1
fi

root=/opt/mim-devlab
native_env=/etc/mim-devlab/mim-devlab.env
container_env=$root/config/container.env
data_dir=$root/data
database=$data_dir/messagepit.db
tls_dir=$root/tls
unit_dir=/etc/containers/systemd
unit_file=$unit_dir/mim-devlab-podman.container
unit_source=$(dirname "$0")/mim-devlab-podman.container
native_unit=mim-devlab.service
container_unit=mim-devlab-podman.service
temporary_database=
temporary_env=
backup_dir=
keep_backup=false
cleanup() {
  rm -f "${temporary_database:-}" "${temporary_env:-}"
  if [[ -n ${backup_dir:-} ]] && ! "$keep_backup"; then rm -rf "$backup_dir"; fi
}
trap cleanup EXIT

if [[ ! -f $native_env || ! -f $unit_source ]]; then
  echo 'The existing app configuration or Podman unit is missing' >&2
  exit 1
fi
if [[ $(grep -c '^MP_LOCAL_ADMIN_PASSWORD=' "$native_env") -ne 1 ]]; then
  echo 'The existing local administrator configuration is invalid' >&2
  exit 1
fi
database_source=$(awk -F= '$1 == "MP_DATABASE" { sub(/^[^=]*=/, ""); print }' "$native_env")
if [[ $(grep -c '^MP_DATABASE=' "$native_env") -ne 1 || ! -f $database_source ]]; then
  echo 'The existing SQLite database configuration is invalid' >&2
  exit 1
fi

release_digest=$(sha256sum "$binary" | awk '{print $1}')
release="$root/releases/$revision-$release_digest"
install -d -m 0755 "$root/releases"
install -d -m 0700 "$root/config"
install -d -m 0755 "$unit_dir"
if [[ -e $release/mim-devlab ]] && ! cmp -s "$binary" "$release/mim-devlab"; then
  echo "A different binary already exists for revision $revision and digest $release_digest" >&2
  exit 1
fi
install -d -m 0755 "$release"
install -m 0755 "$binary" "$release/mim-devlab"

install -d -o 11211 -g 11211 -m 0750 "$data_dir"
if [[ ! -f $database ]]; then
  temporary_database=$(mktemp "$data_dir/.messagepit.db.XXXXXX")
  python3 - "$database_source" "$temporary_database" <<'PY'
import sqlite3
import sys

source = sqlite3.connect(f"file:{sys.argv[1]}?mode=ro", uri=True)
target = sqlite3.connect(sys.argv[2])
source.backup(target)
result = target.execute("PRAGMA integrity_check").fetchone()[0]
target.close()
source.close()
if result != "ok":
    raise SystemExit("SQLite backup integrity check failed")
PY
  chown 11211:11211 "$temporary_database"
  chmod 0600 "$temporary_database"
  mv "$temporary_database" "$database"
  temporary_database=
fi
python3 - "$database" <<'PY'
import sqlite3
import sys

connection = sqlite3.connect(f"file:{sys.argv[1]}?mode=ro", uri=True)
result = connection.execute("PRAGMA integrity_check").fetchone()[0]
connection.close()
if result != "ok":
    raise SystemExit("SQLite database integrity check failed")
PY
chown 11211:11211 "$database"
chmod 0600 "$database"

install -d -o root -g 11211 -m 0750 "$tls_dir"
install -o root -g 11211 -m 0444 "$mailcow_cert" "$tls_dir/cert.pem"
install -o root -g 11211 -m 0440 "$mailcow_key" "$tls_dir/key.pem"

temporary_env=$(mktemp "$root/config/.container.env.XXXXXX")
cp "$native_env" "$temporary_env"
set_env() {
  local key=$1 value=$2 temporary
  temporary=$(mktemp "$root/config/.container.env.XXXXXX")
  if ! awk -v key="$key" -v value="$value" '
    BEGIN { prefix = key "="; count = 0 }
    index($0, prefix) == 1 { print prefix value; count++; next }
    { print }
    END { if (count > 1) exit 2; if (count == 0) print prefix value }
  ' "$temporary_env" > "$temporary"; then
    rm -f "$temporary" "$temporary_env"
    echo "Invalid duplicate setting: $key" >&2
    exit 1
  fi
  mv "$temporary" "$temporary_env"
}
set_env MP_DATABASE /data/messagepit.db
set_env MP_LOCAL_PUBLIC_URL "$origin"
set_env MP_UI_BIND_ADDR 0.0.0.0:8443
set_env MP_UI_TLS_CERT /run/mim-devlab-tls/cert.pem
set_env MP_UI_TLS_KEY /run/mim-devlab-tls/key.pem
set_env MP_SMTP_TLS_CERT /run/mim-devlab-tls/cert.pem
set_env MP_SMTP_TLS_KEY /run/mim-devlab-tls/key.pem
chmod 0600 "$temporary_env"

backup_dir=$(mktemp -d /var/tmp/mim-devlab-deploy.XXXXXX)
chmod 0700 "$backup_dir"
keep_backup=false
had_container_unit=false
had_container_env=false
previous_current=$(readlink "$root/current" || true)
native_was_active=false
native_was_enabled=false
container_was_active=false
container_was_enabled=false
if systemctl is-active --quiet "$native_unit"; then native_was_active=true; fi
if systemctl is-enabled --quiet "$native_unit"; then native_was_enabled=true; fi
if systemctl is-active --quiet "$container_unit"; then container_was_active=true; fi
if systemctl is-enabled --quiet "$container_unit"; then container_was_enabled=true; fi
if [[ -e $unit_file ]]; then cp -p "$unit_file" "$backup_dir/container.unit"; had_container_unit=true; fi
if [[ -e $container_env ]]; then cp -p "$container_env" "$backup_dir/container.env"; had_container_env=true; fi

rollback() {
  local rollback_failed=false
  echo 'Podman deployment failed; restoring the previous service configuration' >&2
  systemctl stop "$container_unit" >/dev/null 2>&1 || true
  systemctl disable "$container_unit" >/dev/null 2>&1 || true
  if "$had_container_unit"; then
    cp -p "$backup_dir/container.unit" "$unit_file" || rollback_failed=true
  else
    rm -f "$unit_file" || rollback_failed=true
  fi
  if "$had_container_env"; then
    cp -p "$backup_dir/container.env" "$container_env" || rollback_failed=true
  else
    rm -f "$container_env" || rollback_failed=true
  fi
  if [[ -n $previous_current ]]; then
    ln -sfn "$previous_current" "$root/current" || rollback_failed=true
  else
    rm -f "$root/current" || rollback_failed=true
  fi
  systemctl daemon-reload || rollback_failed=true
  if "$native_was_enabled"; then systemctl enable "$native_unit" >/dev/null 2>&1 || rollback_failed=true; fi
  if "$native_was_active"; then systemctl restart "$native_unit" || rollback_failed=true; fi
  if "$container_was_enabled"; then systemctl enable "$container_unit" >/dev/null 2>&1 || rollback_failed=true; fi
  if "$container_was_active"; then systemctl start "$container_unit" || rollback_failed=true; fi
  if "$rollback_failed"; then
    keep_backup=true
    echo "Recovery files retained in $backup_dir" >&2
  fi
}

activation_ok=true
if ! install -m 0644 "$unit_source" "$unit_file"; then activation_ok=false; fi
if "$activation_ok" && ! mv "$temporary_env" "$container_env"; then activation_ok=false; fi
if "$activation_ok" && ! ln -sfn "$release" "$root/.current-$revision"; then activation_ok=false; fi
if "$activation_ok" && ! mv -Tf "$root/.current-$revision" "$root/current"; then activation_ok=false; fi
if "$activation_ok" && ! systemctl stop "$native_unit"; then activation_ok=false; fi
if "$activation_ok" && "$native_was_enabled" && ! systemctl disable "$native_unit" >/dev/null; then activation_ok=false; fi
if "$activation_ok" && ! systemctl daemon-reload; then activation_ok=false; fi
if "$activation_ok" && ! systemctl enable --now "$container_unit"; then activation_ok=false; fi
if ! "$activation_ok"; then
  rollback
  exit 1
fi

ready=false
remaining_checks=30
while ((remaining_checks > 0)); do
  if systemctl is-active --quiet "$container_unit" &&
    [[ $(podman inspect --format '{{.State.Status}}' mim-devlab-podman 2>/dev/null || true) == running ]] &&
    curl --fail --silent --show-error --max-time 4 --resolve devmsg.mim.gov.sa:443:127.0.0.1 "$origin/readyz" >/dev/null; then
    ready=true
    break
  fi
  remaining_checks=$((remaining_checks - 1))
  sleep 2
done
if ! "$ready"; then
  rollback
  exit 1
fi

rm -rf "$backup_dir"
echo "MIM DevLab is ready on rootful Podman at $origin (revision $revision, SHA-256 $release_digest)"
