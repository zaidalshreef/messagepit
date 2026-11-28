# GitLab pipeline exercise assessment (M5.5)

Status: **complete** on 28 November 2026. A live permitted `capture-assert` job ran on the authorized MIM GitLab project against QA DevLab, with a short-lived masked developer token, safe JUnit artifacts, and no invented IDs.

## Live run record

| Field | Value |
|---|---|
| Project | `ops/mim-devlab` (id `566`) on `git.mim.gov.sa` |
| Candidate SHA | `84317d127ab393cb68a039981917587ef3eede70` (`feature/platform-foundation`) |
| Pipeline | id `13441` — https://git.mim.gov.sa/ops/mim-devlab/-/pipelines/13441 |
| Job | `capture-assert` id `67097` stage `verify` — https://git.mim.gov.sa/ops/mim-devlab/-/jobs/67097 |
| Job status | **success** (~3.7s) |
| Runner | id `130` `mim-devlab-qa-vm` on `mail-qa.mim.gov.sa` (`192.168.122.63`), tags `ansible,mim-devlab-qa`, shell executor |
| Endpoint | `MESSAGEPIT_URL=https://devmsg.mim.gov.sa` (same VM) |
| Credentials | Masked project CI variable `MESSAGEPIT_TOKEN` (1h environment developer secret); removed from project variables after the run |
| Artifact | `test-results/capture.xml` uploaded as archive + `reports:junit` (`tests=1 failures=0`); helper log: `MessagePit capture assertions passed.` |

## Supporting prep (same day)

- Manual `capture-assert` job in root `.gitlab-ci.yml` + `examples/gitlab-ci-capture-assert.yml`
- Job tagged `ansible` (no Docker image) so it lands on the QA VM runner
- GitLab Runner 19.6.1 installed on the QA VM via jump host `ansible@192.168.102.42` → `ansible@192.168.122.63` (binary install; host cannot reach packages.gitlab.com)
- Local open-workspace drill of `scripts/assert-captures.sh` also passed before the live play

## Policy retained

Do not invent pipeline or job IDs. Build-only historical pipelines are not M5.5 evidence. M5.6 (workload identity exchange) remains separate and open.
