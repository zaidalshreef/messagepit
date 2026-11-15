#!/usr/bin/env bash
set -euo pipefail

ssh_command=(ssh)
if [[ $# -eq 1 && $1 == --as-ansible ]]; then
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

stage="/tmp/mim-devlab-ci-$job_id"
target_command="set -eu; umask 077; mkdir -m 700 $stage; trap 'rm -rf $stage' EXIT; tar -xf - -C $stage; sudo -n bash $stage/deploy/install-linux-service.sh $stage/build/messagepit $revision http://devmsg.mim.gov.sa"
printf -v quoted_target_command '%q' "$target_command"
tar -cf - build/messagepit deploy/install-linux-service.sh deploy/mim-devlab.service |
  "${ssh_command[@]}" -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=15 ansible@192.168.102.42 \
    "ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=15 ansible@192.168.122.63 $quoted_target_command"
