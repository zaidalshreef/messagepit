# Developer and QA platform roadmap

**Release scope decision, 14 November 2026:** the current [task tracker](platform-foundation-tasks.md) defers additional AI workflows and real-model evaluation, background PWA notification verification, and broader developer-tool and testing integrations to later releases. Historical checkpoints below retain their original intent and evidence; they do not override that scope decision or establish completion.

Updated: 2026-11-11. This plan incorporates the supplied comprehensive plan and subsequent decisions. The [tool comparison](feature-comparison.md) records the external references and gaps that inform it.

The detailed [implementation plan](../../tasks/plan.md) defines the current target and release gates. The [implementation backlog](platform-foundation-tasks.md) is the source of truth for individual task status; this document remains the high-level roadmap.

## Product and boundaries

Build a secure, MIM-branded developer and QA workspace. Its built-in core captures and tests email, SMS and webhooks; other development and testing capabilities may be built in or integrated with established tools. Keep the standalone experience simple and preserve practical Mailpit compatibility.

- Shared users authenticate with local accounts. Group membership never grants project access by itself; project roles and environment-scoped service credentials govern access.
- Administrators approve AI providers and models. Users choose an approved model for each explicit request. Support API-backed and locally hosted inference without sending captured data automatically.
- Retain the existing standalone authentication options where compatible. Any protocol or integration that cannot enforce shared-mode isolation remains unavailable in shared mode until redesigned and verified.
- Use synthetic data and isolated local targets for tests. Exact Mailtrap API compatibility and production sending products are outside the initial delivery. GitLab fork creation and publication remain deferred; do not alter the environment draft without a request.
- Record local, container, pipeline and deployment evidence separately. A passing narrow test does not establish release readiness.

## Current evidence

- Local commit `f6741bf` removes SSO configuration and uses local accounts for shared access. Obsolete SSO environment settings fail at startup. Existing external identity grants are not automatically reassigned to local users.
- On that candidate, frontend lint and packaging, the Go suite, Go vet, shell checks, the scoped capture benchmark and a binary build passed locally using the CI Go version. One isolated local scenario passed for local sign-in, explicit grants, cross-project denial, SMTP, SendGrid, SMS, webhooks, scoped search, the CI assertion helper, token revocation on an open SMTP connection, password changes and account disablement. A browser smoke covered sign-in, workspace navigation and sign-out.
- The Docker image built locally from that candidate. Standalone and local-account containers reached readiness with a read-only filesystem, a non-root user and an isolated network; these were runtime smokes, not full container acceptance.
- POP3 command logging no longer includes authentication arguments, and a regression test covers it. The changelog says the former Mailtrap sending stub was removed; this matches the current source.
- These checks do not cover every role, protocol, migration, browser, failure mode or deployment. A GitLab pipeline, a complete container acceptance run, backup/restore and upstream compatibility have not been established by this evidence.
- The MIM models endpoint returned model ID `model` during a synthetic request. The existing 256-token summary request ended at its limit without a final summary; a vLLM request with thinking disabled completed. This is evidence for an optional provider-specific setting and incomplete-response handling, not proof that every model behaves the same way.
- The initial npm installation reported 10 dependency advisories (4 low, 6 moderate); inspect the current advisory details and reachability before deciding changes.

## Ordered work

### 1. Shared security and reliable baseline

- [ ] Audit every read, write, export, attachment, search, live update and automation path against user, project, environment and token scope. Include guessed IDs and two or more users and projects. Verify session and token expiry, revocation and existing connections.
- [ ] Verify request limits, safe rendering, secret handling, callback destinations, logs and audit events. Preserve failures and missing evidence; do not weaken checks to obtain a pass.
- [ ] Make the applicable local builds reproducible with pinned toolchains and lockfile-based installs. Run frontend, Go, shell, security and binary checks. Expanded GitLab workflow integration is deferred.
- [ ] Demonstrate SQLite migrations from supported older schemas, backup and restore, rollback limits, retention and recovery. Keep standalone rqlite behavior and require transactional storage for shared mode.

**Checkpoint:** a clean local and container baseline and cross-project denial for every released access path. GitLab workflow evidence remains deferred and unverified.

### 2. Approved AI provider and model selection

The active interface and verification contract is in [AI provider selection](ai-provider-selection.md).

- [ ] Provide administrator-managed approved API and local inference providers and models. Keep provider credentials on the server, validate destinations, and expose only safe labels and model choices to authorized users.
- [ ] Let a user select a model for an explicit summary request. Show the destination and the data sent, enforce project access and input limits, reject unapproved selections and incomplete responses, and keep ordinary workflows usable without AI.
- [ ] Preserve the existing provider option and verify existing optional AI failure, redirect, secret-handling and cross-project boundaries with isolated synthetic providers. Additional MIM model verification and evaluation are deferred.

**Checkpoint:** existing approved choices remain safe and unapproved choices cannot receive data. Real-model evaluation is deferred and is not a current-release acceptance claim.

### 3. Messaging and workflow simulation

- [ ] Expand SMTP and email inspection coverage: TLS and authentication, MIME and attachments, search and Unicode, headers, HTML checks, upstream behavior and protocol failures. Design environment-scoped POP3 or IMAP only if it can preserve ownership and revocation.
- [ ] Add environment-scoped, destination-restricted delivery callbacks with signing and defined retries. Extend deterministic SMS and email failure, delay and throttling scenarios; test provider SDK behavior and safe cleanup.
- [ ] Add inbound SMS and verification scenarios, additional provider adapters where justified, and webhook contract checks and safe replay. Avoid claiming full provider compatibility without contract evidence.
- [ ] Remove the current correlation and absence-check limitations: pagination beyond 100 records and a reliable way to detect captures that are created and deleted during a negative assertion window.

**Checkpoint:** locally verified messaging workflows capture, inspect, assert and clean up supported channels with scoped credentials. The expanded CI workflow is deferred.

### 4. Broader developer tools

**Deferred to later releases.** Retain the following candidate work and prior evidence without treating it as complete.

- [ ] Design project-scoped API collections, OpenAPI import/export and request assertions; integrate established clients and mock servers before duplicating their full feature sets. Bound destinations, secrets, request sizes and execution time.
- [ ] Add controlled mock and test-data workflows: reproducible fixtures, environment variables, contract/schema validation, deterministic faults and isolated ephemeral dependencies. Never use real application datasets as test fixtures without authorization.
- [ ] Integrate CI and test reports, including JUnit and security results, with links back to the project and environment. Evaluate browser, contract, load and security tooling using isolated runners and explicit targets.
- [ ] Integrate useful logs, metrics and traces with correlation IDs, redaction and retention; avoid building an unbounded general-purpose observability backend into the core.

**Checkpoint:** an authorized project can run and inspect a representative API and application test workflow locally and through GitLab CI, with cleanup and clear failure reports.

### 5. Experience, operations and release

- [ ] Validate MIM identity against official brand guidance when available; support Arabic and English, RTL, responsive layouts, keyboard use, labels, focus and contrast.
- [ ] Provide guided connections, clear empty/error states, safe credential and destructive-action flows, and accessible project/environment selection.
- [ ] Verify monitoring, audit coverage, storage limits, representative load, upgrades, backup/restore, recovery and supported standalone/container distributions.
- [ ] Review licenses and maintenance of integrations; document network, resource, privacy and operational boundaries.

**Release gate:** all applicable current-scope and security tests pass; local workflows, upgrades and recovery are demonstrated; UI and accessibility checks are complete; operational limits and deferred or unverified gaps are documented. Do not mark the platform complete while any required evidence is missing.
