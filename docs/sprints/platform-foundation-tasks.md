# MIM DevLab implementation backlog

Updated 2026-11-12. This is the task-status source of truth for the comprehensive plan in `tasks/plan.md`. The sprint index remains `docs/sprints/sprints.tsv`. All unchecked tasks remain open even if part of the functionality exists. The AI slice below is verified locally on candidate `d2c1773`; retain its original failure and rerun evidence.

**How to use:** perform one focused task at a time; split any item that exceeds a small reviewable change. Each item names dependencies, observable acceptance and verification. Record candidate/ref, commands, PASS/FAIL/BLOCKED, limits and cleanup when executing. Areas are starting points, not a promise about exact files. A checkpoint requires its named tests and does not establish unrelated release evidence.

## M0 — Restore a verifiable baseline

- [x] **M0.1 — Finish provider catalog validation.** Depends: none. Accept: bounded, administrator-configured provider/model entries reject duplicates, unsafe destinations and missing secrets; legacy single-model configuration remains supported. Verify: catalog/config unit tests and malformed/secret-exclusion cases. Areas: `internal/ai/`, `config/`.
- [x] **M0.2 — Connect approved AI selection to the API.** Depends: M0.1. Accept: authorized clients see safe choices, selected models reach only their approved provider, and invalid or unauthorized requests cause no outbound call. Verify: `TestAIProviderSelectionRequiresApprovedScopedChoice` initially failed and passed after implementation; existing AI authorization tests passed. Areas: `server/apiv1/`, `server/ai_test.go`.
- [x] **M0.3 — Add explicit model selection to the UI.** Depends: M0.2. Accept: users choose an approved model and see destination and disclosed fields before a request; no credential is exposed. Verify: frontend lint/build and Chrome flow for multiple choices, selection reset and a local summary; API denial is covered by M0.2. Areas: `server/ui-src/components/`.

**Checkpoint C0a:** the original M0.2 failure and passing rerun are recorded; the UI never contacts an unapproved destination.

- [x] **M0.4 — Exercise real and unavailable AI providers.** Depends: M0.2–M0.3. Accept: two mock choices and the approved MIM model return complete synthetic summaries; timeout, bad response and truncation fail safely. Verify: focused tests and a synthetic MIM request passed; a hanging test fixture was corrected and rerun. Areas: `internal/ai/`, AI documentation.
- [x] **M0.5 — Re-establish the full local baseline.** Depends: M0.1–M0.4. Accept: Go, frontend, shell and binary checks run on the same local candidate, with failures or skips reported. Verify: Go 1.25.14 tests/vet/benchmark and shell checks, frontend lint/package, local binary and Docker build passed; the first frontend dependency-path setup failed and its rerun passed. Areas: existing tests and build configuration.
- [x] **M0.6 — Inventory runtime surfaces.** Depends: M0.5. Accept: each listener, route, mode, role, storage backend and user-data path has an owner and a planned verification. Verify: [runtime inventory](runtime-surface-inventory.md) compared with candidate `ead2ba815b7f511d95cca2a21aebb45264813a5f`; all 69 declared management route/method entries matched. This inventory records planned checks, not authorization or deployment acceptance. Areas: `server/`, `cmd/`, `config/`.

**Checkpoint C0b:** the exact candidate and reproducible baseline are recorded; untested areas remain open in this backlog.

## M1 — Secure shared foundations

- [x] **M1.1 — Verify local account lifecycle.** Depends: M0.5. Accept: bootstrap, sign-in/out, reset, change, disable and offline recovery behave as documented. Verify: real-SQLite and local binary checks on `9efebf6`; the original wrong-tenant recovery failure and passing rerun are recorded in [account verification](local-account-verification.md). Areas: `internal/storage/local_users*`, `internal/websession/`, `cmd/local_reset*`.
- [ ] **M1.2 — Verify session and browser protections.** Depends: M1.1. Accept: expiration, CSRF, cookie settings, origin and rate limits hold for local and remote configurations. Verify: handler tests and TLS/proxy browser smoke. The original redirect failure and passing rerun are in [session verification](session-verification.md); an [HTTPS browser walkthrough](https-proxy-browser-verification.md) passed with a pinned synthetic certificate. [Session transport evidence](session-transport-verification.md) records plaintext replay failures and the passing local proxy rerun. The shared-proxy rate-limit decision and production certificate configuration remain open. Areas: `internal/websession/`, `server/`.
- [x] **M1.3 — Define the permission matrix.** Depends: M0.6. Accept: system admin, group member, project roles, anonymous client and scoped token permissions are explicit for each released operation. Verify: [matrix](permission-matrix.md) compared against `internal/access/`, handlers and all 81 method/path pairs from the 69 route declarations on `2634e77`; later tasks still own behavioral authorization evidence. Areas: `internal/access/`, security docs.

**Checkpoint C1a:** account lifecycle and the reviewed permission matrix are documented; unknown operations default to denied.

- [x] **M1.4 — Audit project and environment APIs.** Depends: M1.3. Accept: guessed IDs and ungranted users cannot list or mutate another project/environment. Verify: [real-SQLite management tests](management-authorization-verification.md) on `003151e` cover multiple local users, two projects and viewer/developer service credentials; capture and content paths remain separate tasks. Areas: `server/apiv1/groups.go`, `projects.go`, `environments.go`.
- [x] **M1.5 — Audit scoped capture and records.** Depends: M1.3. Accept: SMTP, SendGrid, SMS and webhook writes and reads enforce environment and role scope. Verify: [scoped capture evidence](scoped-capture-verification.md) records two-project Go tests and a local four-channel socket smoke; transport, content and long-lived-connection matrices remain open separately. Areas: `internal/smtpd/`, provider handlers.
- [x] **M1.6 — Audit search, attachments and exports.** Depends: M1.3. Accept: every returned record and attachment belongs to the authorized environment; legacy instance paths remain appropriately restricted. Verify: [scoped content evidence](scoped-content-verification.md) records two-project real-SQLite search, individual raw export and attachment tests on `2201363`; bulk export is not currently claimed. Areas: `server/apiv1/`, `internal/storage/`.

**Checkpoint C1b:** management and message access paths pass positive and denial tests for the documented role matrix.

- [x] **M1.7 — Verify token lifecycle and open connections.** Depends: M1.5. Accept: expiration/revocation blocks new use and existing SMTP/WebSocket operations; tokens cannot gain additional scope. Verify: [token lifecycle evidence](token-lifecycle-verification.md) records local protocol, real WebSocket and focused race tests on `34494de`, including the idle recheck limit. Areas: `internal/serviceauth/`, `internal/smtpd/`, `server/websockets/`.
- [ ] **M1.8 — Harden content and resource boundaries.** Depends: M1.6. Accept: input limits, safe rendering and redacted logs hold for malformed MIME, HTML, webhook bodies and credentials. Verify: injection/oversize tests and browser inspection with synthetic payloads. [Download, attachment and HTML-preview checks](content-safety-verification.md) passed locally through `97d7a5e`; [SMTP command limits](smtp-command-limit-verification.md) and [selected shared logging checks](shared-capture-logging-verification.md) passed through `b8db5d9`. Broader rendering, logging, cross-browser compatibility and other limits remain open. Areas: `server/`, `internal/transport/`, UI.
- [ ] **M1.9 — Review listener transport defaults.** Depends: M1.5. Accept: shared remote paths require appropriate TLS/proxy configuration, and unsafe configurations fail or are explicitly limited to local testing. Verify: startup and TLS/proxy integration cases. [SMTP TLS checks](smtp-transport-verification.md) passed locally on `8f944f9`; [HTTP capture](shared-http-transport-verification.md) and [session transport](session-transport-verification.md) drills passed on `6d61eb8`. [Metrics boundary checks](prometheus-security-verification.md) passed on `e7770ea`. [Inspection egress and DNS checks](inspection-network-verification.md) passed locally on `82063aa`; custom translation, organization-specific routes, native remote UI TLS, other listeners and deployment/proxy configurations remain open. Areas: `config/`, `server/`, protocol handlers.

**Checkpoint C1c:** all enabled shared-mode paths have positive, cross-scope, expiry and revocation evidence; gaps remain disabled or documented as release blockers.

## M2 — Storage, build and operations

- [ ] **M2.1 — Test supported database migrations.** Depends: M1.6. Accept: supported old schemas upgrade without losing ownership or captures; unsupported paths fail clearly. Verify: versioned synthetic fixtures and migration rollback/error tests. [Migration evidence](sqlite-migration-verification.md) records initial partial-schema failures, transactional reruns and a local restart drill on `fb9fdde`; [rqlite storage evidence](rqlite-storage-verification.md) covers fresh standalone startup, while rqlite upgrades, older schemas and crash/disk failures remain open. Areas: `internal/storage/schemas.go`, storage tests.
- [ ] **M2.2 — Demonstrate backup and restore.** Depends: M2.1. Accept: a restored copy retains users, grants, environment ownership, messages and attachments, with documented session behavior. Verify: isolated backup/restore and permission checks. [Local backup evidence](sqlite-backup-verification.md) records a running WAL backup and scoped restore on `fb9fdde`; concurrent-write and broader recovery coverage remain open. Areas: storage tooling and operator docs.
- [ ] **M2.3 — Verify retention and storage failure behavior.** Depends: M2.1. Accept: cleanup is environment-scoped and bounded; disk-full or interrupted cleanup does not cross scope or silently corrupt data. Verify: retention, restart and fault tests. [Bulk deletion evidence](bulk-deletion-verification.md) covers SQLite rollback and concurrency, and [rqlite evidence](rqlite-storage-verification.md) covers selected-email deletion, delete-all and capture failures. Other rqlite transaction paths, mixed operations, disk-full and interrupted cleanup remain open. Areas: `internal/storage/retention*`.

**Checkpoint C2a:** upgrade and recovery drills are repeatable against isolated datasets; shared transactional requirements are preserved.

- [ ] **M2.4 — Make image builds reproducible.** Depends: M0.5. Accept: toolchain/base-image policy and lockfile installs are recorded; build context excludes secrets and unrelated data. Verify: clean Docker build and configuration inspection. [Context verification](build-context-verification.md) records synthetic exposure and passing allowlist checks; secret-bearing allowed source, mutable bases and package installs remain open. Areas: `Dockerfile`, `.dockerignore`, build docs.
- [ ] **M2.5 — Verify hardened container runtime.** Depends: M2.4. Accept: standalone and shared modes run as a non-root user with documented writable paths, health and restricted listeners. Verify: Docker runtime captures plus Podman equivalents where available. [Current Docker/Podman smokes](container-smoke-b808dc6.md) are partial and do not establish the complete runtime matrix. Areas: `Dockerfile`, container docs.
- [ ] **M2.6 — Triage dependency findings.** Depends: M0.5. Accept: current Go, npm and image advisories have applicability, fix or accepted disposition recorded; no forced breaking upgrade. Verify: current scanners and focused regression tests for each applied update. Areas: dependency manifests, security docs.

**Checkpoint C2b:** the candidate builds from locked inputs and runs locally in the tested container modes; advisory and recovery evidence is attached.

## M3 — Email, inspection and compatibility

- [ ] **M3.1 — Validate SMTP transport and envelope behavior.** Depends: M1.5, M1.9. Accept: supported authentication, TLS, sender/recipient and rejection behavior is documented and works in both applicable modes. Verify: real SMTP client success/failure tests. Areas: `internal/smtpd/`.
- [ ] **M3.2 — Validate MIME, attachments and Unicode.** Depends: M3.1. Accept: encoded text, multipart messages and attachments can be safely captured and inspected within limits. Verify: synthetic MIME corpus and download/render tests. Areas: storage and message handlers.
- [ ] **M3.3 — Validate SendGrid supported contracts.** Depends: M1.5. Accept: supported payload/auth/response/error behavior matches the declared subset; unsupported behavior is clear. Verify: official SDK and contract fixtures against local stub. Areas: `internal/sendgrid/`.

**Checkpoint C3a:** email capture is verified with real clients and representative malformed and international inputs.

- [ ] **M3.4 — Verify scoped search and pagination.** Depends: M1.6, M3.2. Accept: authorized records remain searchable across pages with Unicode and relevant filters; counts and sorting are consistent. Verify: real SQLite and API integration cases. Areas: `internal/storage/search*`, search API.
- [ ] **M3.5 — Establish a Mailpit compatibility matrix.** Depends: M3.1–M3.4. Accept: selected upstream version, routes, protocols and deliberate standalone/shared differences are documented. Verify: run comparable fixtures against both implementations. The [legacy bulk delete contract](bulk-deletion-verification.md) rejects malformed and ambiguous bodies; [rqlite checks](rqlite-storage-verification.md) cover one backend version. Upstream comparisons remain open. Areas: compatibility tests and docs.
- [ ] **M3.6 — Decide mailbox protocol integration.** Depends: M3.5. Accept: standalone POP3 behavior is verified and shared POP3/IMAP remains unavailable unless scope/revocation can be enforced; evaluate smtp4dev/GreenMail integration for IMAP. Verify: protocol tests and documented decision. Areas: `internal/pop3/`, integration docs.
- [ ] **M3.7 — Prove runtime-only application SMTP integration.** Depends: M1.5, M3.1–M3.3. Accept: an isolated Laravel-compatible deployment captures synthetic email in its assigned environment using runtime configuration, with application source unchanged. Verify: selected transport, configuration cache, worker restart, SMTP auth/TLS, isolation and cleanup; record exact candidate identities. See `docs/sprints/external-app-integrations.md`.

**Checkpoint C3b:** claims of Mailpit or email-provider compatibility are backed by versioned evidence, not assumed parity.

## M4 — SMS, webhook and delivery scenarios

- [ ] **M4.1 — Validate Twilio send contract.** Depends: M1.5. Accept: supported authentication, fields, response/error shapes and message ownership match documented behavior. Verify: Twilio SDK and negative contract tests. Areas: `internal/twilio/`.
- [ ] **M4.2 — Verify SMS states and OTP extraction.** Depends: M4.1. Accept: supported states and verification-code outcomes distinguish missing, unique and ambiguous data, including Unicode. Verify: deterministic fixture and API tests. Areas: SMS storage and testing API.
- [ ] **M4.3 — Verify webhook capture and inspection.** Depends: M1.5, M1.8. Accept: method, path, allowed headers and body are scoped, searchable and safely rendered. Verify: varied methods/content types and cross-environment browser/API tests. Areas: `internal/webhookd/`, webhook UI.

**Checkpoint C4a:** supported SMS, OTP and webhook capture cases pass with scoped positive and negative tests.

- [ ] **M4.4 — Design scoped callback destination policy.** Depends: M1.9. Accept: administrator-approved targets, local-test exception, DNS resolution, redirect policy and limits have an explicit contract. Verify: design review with rebinding, link-local, loopback and redirect cases. Areas: callback design docs.
- [ ] **M4.5 — Implement scoped callback delivery.** Depends: M4.4. Accept: eligible delivery events stay in their environment and reach only permitted targets with applicable signatures and bounded retries. Verify: local receivers, denied targets, timeout/retry and revocation tests. Areas: callback handlers/storage.
- [ ] **M4.6 — Add deterministic inbound/failure scenarios.** Depends: M4.2, M4.5. Accept: selected inbound SMS and failure/delay cases are reproducible and clearly labeled as simulator behavior. Verify: end-to-end client and callback assertions. Areas: provider scenario handlers.
- [x] **M4.7 — Implement the observed Senaei SMS contract.** Depends: M1.5 and a confirmed request/response contract. Accept: a bearer-authenticated JSON adapter captures only into its assigned environment without forwarding messages. Verify: [focused tests and isolated source drill](senaei-sms-verification.md) cover synthetic success/error/retry/limits, wrong credentials, environment isolation and cleanup. Actual Senaei deployment and complete provider parity remain open.

**Checkpoint C4b:** callback egress, signatures, failure handling and cleanup are evidenced; unsupported provider behavior remains explicit.

## M5 — QA and GitLab workflows

- [ ] **M5.1 — Remove correlation pagination limit.** Depends: M3.4, M4.3. Accept: correlation results are complete beyond 100 captures without crossing environments. Verify: >100-record integration test and scoped pagination. [Local pagination and positive-assertion evidence](correlation-pagination-verification.md) passes beyond 100, and OTP lookup ignores unrelated channels; the helper's scan bound, 100 relevant-record OTP limit and wider concurrency/backend coverage remain open. Areas: `internal/storage/correlation*`, testing API.
- [ ] **M5.2 — Make negative assertions reliable.** Depends: M5.1. Accept: a matching capture created and deleted during an assertion window is still detectable under the documented retention/event model. [Local observation tests and packaged workflow](correlation-observation-verification.md) pass for all three channels, expiry, scope and cleanup; closure remains pending the open M5.1 prerequisite and real GitLab evidence. Areas: correlation/event storage, assertion helper.
- [ ] **M5.3 — Add safe test reporting.** Depends: M5.2. Accept: assertion failures yield machine-readable/JUnit-compatible results without tokens, OTPs or message bodies by default. Verify: report fixtures and secret-redaction tests. Areas: `scripts/assert-captures.sh`, reporting docs.

**Checkpoint C5a:** positive and negative assertions work under concurrent synthetic activity without leaking content to reports.

- [ ] **M5.4 — Create a local CI-like workflow.** Depends: M3.3, M4.6, M5.3. Accept: one isolated job captures and asserts all supported channels and cleans up on pass/fail/cancel. Verify: Docker or Podman execution with recorded cleanup. Areas: examples and test scripts.
- [ ] **M5.5 — Exercise an authorized GitLab pipeline.** Depends: M5.4. Accept: the same representative workflow runs with scoped credentials and safe artifacts in a real permitted pipeline. Verify: record project, candidate SHA, pipeline/job IDs, status and redacted evidence. Areas: `.gitlab-ci.yml`, examples.
- [ ] **M5.6 — Evaluate workload identity exchange.** Depends: M5.5. Accept: any proposed exchange has issuer/audience, scope, expiry and replay checks without changing local human login. Verify: negative token tests and isolated GitLab integration if implemented. Areas: service authentication and CI docs.

**Checkpoint C5b:** local and actual GitLab results are separate; absent pipeline access is missing evidence, not a successful run.

## M6 — AI and product experience

- [ ] **M6.1 — Complete AI security and privacy matrix.** Depends: M0.4, M1.6. Accept: provider selection, field disclosure, output handling, errors and cross-project denial meet the plan. Verify: API/browser tests and synthetic prompt-injection/secret-exclusion cases. [In-flight authorization](ai-summary-authorization-verification.md) and [selected disclosure checks](ai-disclosure-verification.md) passed locally; the remaining matrix is open. Areas: `internal/ai/`, AI API/UI.
- [ ] **M6.2 — Deliver guided connections and permissions.** Depends: M1.3, M3.3, M4.3. Accept: a user can find their environment, configure supported clients and understand their role without revealing secrets. Verify: browser walkthrough and docs review. Areas: workspace UI, README.
- [ ] **M6.3 — Implement English/Arabic and RTL foundations.** Depends: M6.2. Accept: navigation, core workflows and errors use chosen locale and readable direction without losing project context. Verify: browser tests in both languages and narrow/wide viewports. Areas: UI localization/styles.

**Checkpoint C6a:** AI stays optional and scoped; main workflows are usable in both languages with clear connection instructions.

- [ ] **M6.4 — Verify accessibility and responsive behavior.** Depends: M6.3. Accept: core flows have usable keyboard focus, labels, contrast and layouts at agreed sizes. Verify: automated checks plus manual keyboard/screen-reader-oriented inspection. Areas: UI components/styles.
- [ ] **M6.5 — Review MIM branding.** Depends: M6.2. Accept: applied assets match supplied official guidance or outstanding approval is clearly documented. Verify: visual review against provided brand references. Areas: UI assets/styles.
- [ ] **M6.6 — Add timeline and focused usability fixes.** Depends: M5.1, M6.2. Accept: related scoped captures can be inspected without misleading ordering or leaking another environment. Verify: browser and multi-project integration tests. Areas: timeline API/UI.
- [ ] **M6.7 — Harden AI data boundaries.** Depends: M1.6, M6.1. Accept: each summary uses only disclosed fields from an authorized selection, treats content as untrusted, and works safely when AI is disabled. Verify: synthetic prompt-injection, cross-project, provider-failure and no-unapproved-egress cases. [Authorization evidence](ai-summary-authorization-verification.md) covers in-flight identity, project, record and session changes; [disclosure evidence](ai-disclosure-verification.md) covers selected fields and a disabled-AI case. Broader data-boundary cases remain open.
- [ ] **M6.8 — Establish repeatable AI evaluation.** Depends: M6.7. Accept: versioned synthetic cases and per-case evidence compare the approved mock and permitted MIM model without treating plausible output as a pass. Verify: schema, disclosure, failure and human-reviewed quality criteria.
- [ ] **M6.9 — Deliver one scoped AI developer workflow.** Depends: M6.7–M6.8 and a demonstrated user task. Accept: test-case generation or failure explanation produces reviewable suggestions from selected inputs without automatic code or infrastructure changes. Verify: authorization, output validation, failure and disabled-provider cases.
- [ ] **M6.10 — Verify installable PWA behavior.** Depends: M1.2, M6.4. Accept: supported browsers install the app at its configured webroot, with a safe offline state and no cached captured content. Verify: local browser and actual supported mobile devices, secure-origin and signed-out cases.
- [ ] **M6.11 — Verify scoped background OTP notifications.** Depends: M1.1, M1.4, M1.7, M6.10. Accept: explicit device opt-in can show unique OTPs for the authorized environment while the app is closed; disable, sign-out, expiry and revocation stop new sends. Verify: synthetic Web Push receiver, denied destinations, malformed/ambiguous OTP, cross-project, lifecycle and actual mobile delivery. [Local push evidence](otp-push-verification.md) includes decryption and lifecycle checks; actual mobile/provider delivery remains open. Record the in-memory and best-effort limitations.

**Checkpoint C6b:** keyboard, responsive, localization and branding evidence is recorded with unresolved items identified.

## M7 — Release readiness

- [ ] **M7.1 — Exercise observability and audit.** Depends: M2.3, M4.5. Accept: operators can diagnose capture, storage and callback failures without content or credential leakage; audit limits are explicit. [Local metric accuracy checks](prometheus-accuracy-verification.md) cover selected counters, scoped deletions and uptime; [bulk deletion checks](bulk-deletion-verification.md) cover same-path concurrent deletes on SQLite. Mixed operations, metric privacy and broader logging/audit cases remain open. Areas: metrics/audit handlers.
- [ ] **M7.2 — Run representative capacity and failure tests.** Depends: M7.1. Accept: measured resource use, limits and behavior under storage pressure and concurrent clients are documented. Verify: repeatable bounded benchmark and recovery tests. Areas: storage benchmarks, operator docs.
- [ ] **M7.3 — Verify upgrade and rollback runbooks.** Depends: M2.2, M2.5. Accept: a supported upgrade and restore are reproducible, with schema rollback limits explicit. Verify: isolated old-to-new-to-recovery drill. Areas: release and operations docs.

**Checkpoint C7a:** operating limits, incident recovery and privacy-conscious diagnostics are evidenced on the candidate.

- [ ] **M7.4 — Run the full release matrix.** Depends: M1–M6 gates and M7.1–M7.3. Accept: every release criterion has direct evidence from the exact candidate; failures and skips remain visible. Verify: full test, browser, container, real GitLab and compatibility matrix. Areas: all released paths.
- [ ] **M7.5 — Review changes and publish release notes locally.** Depends: M7.4. Accept: security, correctness, compatibility, licenses and operator guidance are reviewed; unresolved findings have owners. Verify: independent review and reproducible docs/build checks. Areas: release docs, changelog.
- [ ] **M7.6 — Make release decision.** Depends: M7.5. Accept: required criteria are proven or the release remains not ready with explicit missing evidence. Verify: requirement-by-requirement audit; no external publication without user direction. Areas: release evidence.

**Checkpoint C7b:** release is only ready when every applicable condition in plan section 8 has direct evidence.

## M8 — Later developer-platform candidates

These are candidates after the messaging foundation, not claims of current support. Split each selected candidate into its own scoped tasks and security tests.

- [ ] **M8.1 — Assess API collections and HTTP mocks.** Depends: M7.6. Accept: document a real user workflow, choose built-in core or an established integration, and specify project isolation/destination policy. Verify: isolated proof of concept and license review. Areas: integration docs.
- [ ] **M8.2 — Assess reusable fixtures and contract testing.** Depends: M7.6. Accept: define synthetic fixture ownership, reproducibility and boundaries for schema/contract integrations. Verify: one representative isolated workflow. Areas: QA tooling.
- [ ] **M8.3 — Assess test reports and observability integrations.** Depends: M7.6. Accept: bound report ingestion, retention, redaction and project permissions. Verify: synthetic JUnit/telemetry import and cross-project denial. Areas: integrations.
- [ ] **M8.4 — Assess additional messaging providers.** Depends: M7.6. Accept: prioritize providers by actual demand and document supported endpoint/SDK contracts, failure behavior and operating/license constraints. Verify: provider fixtures and integration tests before any compatibility claim. Areas: provider adapters.
- [ ] **M8.5 — Assess reusable local environments.** Depends: M7.6. Accept: define per-job service provisioning, resource caps, expiry and cleanup for an actual test workflow. Verify: isolated repeatable run with interrupted-job cleanup. Areas: environment integration.
- [ ] **M8.6 — Assess browser and performance test integrations.** Depends: M7.6. Accept: select explicitly authorized targets, bounded execution and scoped result visibility. Verify: representative browser/load job with safe failure reports. Areas: CI tooling.
- [ ] **M8.7 — Assess security-testing integration.** Depends: M7.6. Accept: define approved targets, scanner permissions, findings ownership and retention without treating a scanner result as automatic remediation. Verify: synthetic vulnerable test service and report isolation. Areas: security integrations.
- [ ] **M8.8 — Assess developer clients and templates.** Depends: M7.6. Accept: choose one recurring workflow for a CLI, SDK or template and document stable contracts and secret handling. Verify: fresh-user local walkthrough and integration tests. Areas: developer tooling.

**Checkpoint C8:** each expansion has a demonstrated user need, clear ownership and a secure integration boundary.
