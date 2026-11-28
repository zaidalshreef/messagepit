#!/usr/bin/env bash
set -euo pipefail

# deploy-qa runs on the ansible-tagged shell runner that already lives on the QA
# host (mail-qa / 192.168.122.63). That host cannot reach the jump box, so the
# install must run locally there. Keep the jump path for off-host invocations.

as_ansible=false
ssh_command=(ssh)
if [[ $# -eq 1 && $1 == --as-ansible ]]; then
  as_ansible=true
  ssh_command=(sudo -n -u ansible -H ssh)
elif [[ $# -ne 0 ]]; then
  echo 'Usage: deploy/gitlab-deploy-qa.sh [--as-ansible]' >&2
  exit 2
fi

revision=${CI_COMMIT_SHA:?missing CI_COMMIT_SHA}
job_id=${CI_JOB_ID:?missing CI_JOB_ID}
if [[ ! $revision =~ ^[[:xdigit:]]{40}$ || ! $job_id =~ ^[0-9]+$ || ! -f build/messagepit ]]; then
  echo 'Invalid revision, job ID, or build artifact' >&2
  exit 2
fi

target_command="set -eu; umask 077; stage=\$(mktemp -d /tmp/mim-devlab-ci-$job_id.XXXXXX); trap 'rm -rf \"\$stage\"' EXIT; tar -xf - -C \"\$stage\"; sudo -n bash \"\$stage/deploy/install-podman-service.sh\" \"\$stage/build/messagepit\" $revision https://devmsg.mim.gov.sa"

on_qa_host=false
host=$(hostname -s 2>/dev/null || hostname || true)
host=${host%%.*}
if [[ $host == mail-qa ]]; then
  on_qa_host=true
fi
if ip -4 -o addr show 2>/dev/null | awk '{print $4}' | grep -qx '192.168.122.63/24'; then
  on_qa_host=true
fi

payload=(build/messagepit deploy/install-podman-service.sh deploy/mim-devlab-podman.container)

if "$on_qa_host"; then
  echo 'Deploying on-host (QA runner); skipping jump SSH'
  if "$as_ansible"; then
    tar -cf - "${payload[@]}" | sudo -n -u ansible -H bash -c "$target_command"
  else
    tar -cf - "${payload[@]}" | bash -c "$target_command"
  fi
  exit 0
fi

printf -v quoted_target_command '%q' "$target_command"
tar -cf - "${payload[@]}" |
  "${ssh_command[@]}" -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=15 ansible@192.168.102.42 \
    "ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=15 ansible@192.168.122.63 $quoted_target_command"
