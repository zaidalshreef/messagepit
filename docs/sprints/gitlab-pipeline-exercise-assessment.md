# GitLab pipeline exercise assessment (M5.5)

Status: assessed on 28 November 2026 from local CI/assertion evidence, README job examples, `.gitlab-ci.yml` inspection, and a read-only look at the authorized MIM GitLab project. **Preparation update (same day):** root `.gitlab-ci.yml` now defines a manual `capture-assert` job (plus `examples/gitlab-ci-capture-assert.yml` for optional includes). **No live permitted pipeline was run on the current tip for this review.** M5.5 accept criteria (project, candidate SHA, pipeline/job IDs, status, redacted evidence of the representative capture/assert workflow) therefore remain **UNVERIFIED**.

Policy for now: treat local CI-like drills and the documented/committed GitLab job definition as the assurance floor; treat an unrun or build-only GitLab pipeline as **not** a successful M5.5 run (same rule as Checkpoint C5b). Do not invent pipeline or job IDs. Workload-identity exchange stays under M5.6. The job definition unblocks preparation only — it does **not** close M5.5.

## Scope

| In scope for this review | Out of scope |
|---|---|
| Mapping assured local / documented CI contracts vs what a real authorized run must record | Changing helpers, POP3/storage, Twilio, or unrelated tracker lines |
| Naming secret / artifact handling expectations from existing docs | Pushing `feature/platform-foundation`, triggering pipelines, or deploying QA |
| Explicit UNVERIFIED live pipeline fields for current tip | Claiming GitLab JUnit artifact parsing or SIGKILL cleanup on runners |
| Honest blocker for closing M5.5 | Implementing M5.6 identity exchange; inventing pipeline/job IDs |

Primary evidence anchors:

- [ci-open-transport-verification.md](ci-open-transport-verification.md) (M5.4)
- [junit-report-verification.md](junit-report-verification.md) (M5.3 / M5.4)
- [correlation-observation-verification.md](correlation-observation-verification.md) (M5.2)
- [test-report-integration-assessment.md](test-report-integration-assessment.md) (M8.3 inbound report bounds)
- Root `.gitlab-ci.yml` (`capture-assert` manual job + build/test jobs)
- `examples/gitlab-ci-capture-assert.yml` (optional consumer include)
- README capture-assertion / GitLab job examples

## What is already assured (local / documented contract)

These claims are **retained prior evidence** or documented contracts. They are not a live GitLab Runner certificate for HEAD.

| Area | Finding | Evidence class |
|---|---|---|
| Local CI-like three-channel job | Isolated Docker network / job container captured SMTP + SendGrid email, Twilio/OurSMS, and webhook; asserted all channels; produced passing JUnit in open and local-account modes; SIGTERM on the whole container yielded exit 143, JUnit error, and cleaned observations | [ci-open-transport](ci-open-transport-verification.md) **PASS** (local/synthetic) |
| Safe outbound JUnit | Opt-in `MESSAGEPIT_JUNIT_REPORT` writes fixed pass/fail/error text; no captures, OTPs, filters, recipients, credentials, environment or correlation IDs by default; owner-only file permissions; interruption / cleanup tested locally | [junit-report](junit-report-verification.md) **PASS** (local/synthetic) |
| Scoped observations | Short-lived observations support absence claims; carry channel/scope metadata, not bodies/OTPs | [correlation-observation](correlation-observation-verification.md) **PASS** (local/synthetic) |
| Credential handling contract | Token optional in open mode; required/validated in protected mode; helper strips token from child env and feeds curl via stdin; remote HTTP + token needs explicit insecure opt-in; store tokens as masked CI variables | README + [ci-open-transport](ci-open-transport-verification.md) |
| Documented GitLab job shape | README shows example `capture-check` jobs (checkout helper or CI-helper image) writing `test-results/capture.xml` with `artifacts.reports.junit` and `when: always` | README (examples) |
| Committed capture/assert job (prep) | Root `.gitlab-ci.yml` defines manual `capture-assert` (`allow_failure: true`, `needs: []`) writing `test-results/capture.xml` with `artifacts.when: always` + `reports.junit`; comments list required/masked CI variables. Optional mirror: `examples/gitlab-ci-capture-assert.yml`. Job does **not** auto-run without credentials | Inspected `.gitlab-ci.yml` + examples |
| Repo pipeline for build/test | Root `.gitlab-ci.yml` also defines `frontend` → `go-tests` / `binary`, plus manual `deploy-qa` on default branch; `go-tests` only `bash -n` / ShellCheck on `scripts/assert-captures.sh` — it does **not** run the capture/assert workflow | Inspected `.gitlab-ci.yml` |
| Inbound report bounds (separate product path) | Local JUnit import rejects sensitive patterns and isolates by project | [M8.3 assessment](test-report-integration-assessment.md) |

**Self-limits already recorded:** real GitLab execution, artifact collection/parsing, SIGKILL cleanup, and multi-process deployed behavior remain open in M5.2–M5.4 docs. Checkpoint C5b: local and actual GitLab results stay separate; an unrun pipeline is not a successful run.

## What a real authorized M5.5 run must record

Accept criteria require the **same representative workflow** as M5.4 (isolated job captures + asserts supported channels, scoped credentials, safe artifacts, cleanup on pass/fail/cancel) **inside a real permitted GitLab pipeline**, then:

| Field | Required content | Notes |
|---|---|---|
| Project | GitLab `path_with_namespace` (and numeric project id if useful) | Authorized MIM DevLab host project |
| Candidate SHA | Full commit SHA exercised by the pipeline | Must be the tip under test (or an explicitly named candidate) |
| Pipeline ID | Numeric pipeline id (+ web URL) | From the authorized instance |
| Job ID(s) | Job(s) that ran capture/assert (not only lint/build) | Name + id + stage — expect `capture-assert` |
| Status | Pipeline and relevant job status | success / failed / canceled as observed |
| Redacted evidence | Proof of scoped credential use and safe JUnit/artifact handling without dumping secrets, OTPs, or message bodies | Prefer job names, artifact report paths, redacted log excerpts |

Also expected operationally (from README / committed job comments / local contract, not yet live-proven):

1. Provision a short-lived scoped token (admin-issued) as a **masked** CI variable — automated GitLab→DevLab identity exchange is **not** implemented (M5.6).
2. Supply `MESSAGEPIT_URL`, `MESSAGEPIT_ENVIRONMENT_ID`, `MESSAGEPIT_CORRELATION_ID` (and token when accounts are on).
3. Play the manual `capture-assert` job; publish redacted JUnit via `artifacts.reports.junit`; helper exit code gates job status.
4. Prefer HTTPS to a DevLab endpoint outside the job network; do not disable TLS verification.
5. Clean up or rely on observation expiry; do not leave long-lived credentials in CI variables.

## Live GitLab status for this slice (honest)

Read-only API access to `ops/mim-devlab` on `git.mim.gov.sa` was available to the assessing account. That is **not** the same as completing M5.5.

| Observation | Status |
|---|---|
| Project | `ops/mim-devlab` (private; jobs enabled) — identity confirmed via API |
| Current local tip under review | `e46018bb326d4b58cd13498491c4b6c33fa826e9` on branch `feature/platform-foundation` (pre-job-definition tip; tip SHA after this prep commit will differ) |
| Tip present on `mim-gitlab` remote | **No** — remote had `main` only at assessment time (`aed54d7d…`); no `feature/platform-foundation` ref |
| Pipeline for `feature/platform-foundation` / tip SHA | **None found** |
| Recent pipelines on `main` | Historical build/test/deploy jobs (e.g. `frontend`, `go-tests`, `binary`, `deploy-qa`) — **not** the M5.4 capture/assert representative workflow |
| Capture/assert job in committed `.gitlab-ci.yml` | **Present** as manual `capture-assert` (prep only; live tip run still required) |
| Live permitted run of representative workflow on current tip | **Not executed — UNVERIFIED** |

Historical main pipeline identifiers exist for build/deploy work on older SHAs; they are **not** reused here as M5.5 evidence. Inventing or substituting IDs for an unrun tip pipeline is forbidden.

## Secret / artifact handling expectations

| Expectation | Source | Live GitLab proof |
|---|---|---|
| Masked CI variable for `MESSAGEPIT_TOKEN`; avoid printing token/OTP/code in logs | README + job comments (`set +x`, no echo of token) | **UNVERIFIED** on tip |
| Helper keeps captures/credentials out of default JUnit text | [junit-report](junit-report-verification.md) | Local **PASS**; GitLab artifact parse **UNVERIFIED** |
| `artifacts.when: always` + `reports.junit` so failures still upload the report | Committed `capture-assert` job | **UNVERIFIED** on tip |
| Owner-only report file vs GitLab artifact ACL are different trust domains | [junit-report](junit-report-verification.md) boundaries | GitLab ACL **UNVERIFIED** |
| No long-lived project-wide DevLab admin token in CI | README (short-lived developer/viewer token) | **UNVERIFIED** on tip |
| Do not publish message bodies or correlation IDs in artifacts/logs | M5.3 accept + helper contract | Local **PASS**; live **UNVERIFIED** |
| Manual / `allow_failure` so default MR pipelines without credentials are unaffected | Committed `capture-assert` `rules` | Contract in YAML; live **UNVERIFIED** |

## UNVERIFIED for this slice

| Check | Status |
|---|---|
| Cross-read of M5.2–M5.4 evidence, README GitLab examples, `.gitlab-ci.yml` | Done (28 November 2026) |
| Committed manual `capture-assert` job + examples include (prep) | Done (definition only) |
| Read-only confirmation of authorized project `ops/mim-devlab` | Done |
| Push of current tip / branch to MIM GitLab | **Not done** |
| Pipeline + job IDs for tip SHA running capture/assert with scoped credentials | **UNVERIFIED** (no such run) |
| GitLab JUnit artifact collection and UI parsing | **UNVERIFIED** |
| Runner SIGTERM/SIGKILL cleanup parity with local Docker drill | **UNVERIFIED** |
| QA deploy or production endpoint exercise as part of M5.5 | **Not claimed** (and not required for a synthetic capture job) |

## Policy decision

1. **Retain** local M5.3/M5.4 evidence and the committed manual `capture-assert` job as the documented contract for how an authorized pipeline *should* look.
2. **Do not close** M5.5 on build-only historical pipelines, job definition alone, README examples alone, or API project access without a tip run.
3. **Next owner action to close:** push (or otherwise land) a permitted candidate that includes the `capture-assert` job; set masked scoped credentials; play the manual job; record project, SHA, pipeline/job IDs, status, and redacted evidence — then mark M5.5 done. M5.6 remains blocked until that live exercise exists.

## Acceptance for M5.5

The task asks to **exercise** an authorized GitLab pipeline and **record** project/SHA/pipeline/job/status evidence. This review maps the local contract, records that a safe job definition now exists for preparation, and honestly states that a live permitted run on the current tip was **not** executed. M5.5 stays **OPEN**.
