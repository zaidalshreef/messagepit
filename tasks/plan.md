# MIM DevLab: comprehensive development plan

The product is being renamed MIM DevLab. Historical candidate names and existing protocol, binary and configuration identifiers remain as recorded until a compatibility-safe migration. The [local application integration review](../docs/sprints/external-app-integrations.md) documents the read-only inventory and the planned Senaei runtime-only connection. The [runtime surface inventory](../docs/sprints/runtime-surface-inventory.md) and [permission matrix](../docs/sprints/permission-matrix.md) record current boundaries; [account verification](../docs/sprints/local-account-verification.md) and [session verification](../docs/sprints/session-verification.md) record focused local evidence and remaining gaps.

**Planning baseline:** 11 November 2026. **Status:** active development; not release-ready.

**Task tracker:** `docs/sprints/platform-foundation-tasks.md`; the existing `docs/sprints/sprints.tsv` remains the sprint index. The tracker is the source of truth for individual task status. This document defines the target and release gates.

## Current status snapshot — 14 November 2026

The tracker has 31 checked tasks and 56 open tasks. Open tasks include partly implemented features; these counts do not measure a percentage of product completion. The platform is in active development and is not release-ready.

- **Implemented with bounded local checks:** local accounts and scoped project roles; email, SMS and webhook capture and inspection; exact method/path [API mocks](../docs/sprints/http-mock-workflow.md); search and selected OTP workflows; administrator-approved AI providers and user-selected models; a MIM-referenced workspace with light/dark and partial Arabic support; and an installable-app foundation with opt-in notification controls. Standalone and optional open-workspace modes remain available.
- **Partly complete:** broader provider and MIME contracts, connection guidance, Senaei runtime-only integration, accessibility and localization, security/content boundaries, backup/retention recovery, and local CI-style assertions and reports. Some legacy About and Settings help links still lead to the upstream project and need a DevLab branding/documentation review. Existing evidence is linked below and in the tracker; it does not prove complete provider or deployed-application compatibility.
- **Current priority:** complete one useful MIM DevLab workflow at a time, using [Mailgun](../docs/sprints/mailgun-parity-plan.md), [Postmark](../docs/sprints/postmark-simulator-plan.md) and other developer tools as references for ideas and practical application compatibility. Shared capabilities use one implementation and one user experience. The [selected Mailgun multipart capture](../docs/sprints/mailgun-capture-verification.md) and [MIME capture](../docs/sprints/mailgun-mime-verification.md) cover bounded client workflows; broader capabilities remain open. Continue interoperability through actual client contracts and the [provider roadmap](../docs/sprints/provider-compatibility-roadmap.md). [SendGrid attachment evidence](../docs/sprints/sendgrid-attachment-verification.md), [subject evidence](../docs/sprints/sendgrid-subject-verification.md), [sender evidence](../docs/sprints/sendgrid-from-verification.md), [reply-address evidence](../docs/sprints/sendgrid-reply-to-verification.md), [personalized-header evidence](../docs/sprints/sendgrid-personalized-headers-verification.md), [blind-recipient evidence](../docs/sprints/sendgrid-bcc-verification.md), [unsupported-feature checks](../docs/sprints/sendgrid-unsupported-features-verification.md), [standalone storage evidence](../docs/sprints/sendgrid-storage-failure-verification.md), [Twilio media capture](../docs/sprints/twilio-media-verification.md), [Messaging Service checks](../docs/sprints/twilio-messaging-service-verification.md), [message-fetch checks](../docs/sprints/twilio-fetch-verification.md) and [MIM client checks](../docs/sprints/mim-sms-client-verification.md) cover selected SDK and failure flows; broader provider behavior remains open.
- **Ongoing work:** continue UX, AI and testing improvements as their own prerequisites are ready. [AI output-limit checks](../docs/sprints/ai-output-limit-verification.md) cover selected safe failure and retry flows with a local mock. Provider work does not block those independent tasks; release criteria still require their separate evidence.
- **Still needed:** a reachable approved MIM model endpoint and broader AI evaluation; configured HTTPS/Web Push and physical-device delivery checks; real permitted GitLab workflow evidence; release, upgrade and capacity verification; and the broader developer-tool workflows in M8. The supplied MIM model hostname returned NXDOMAIN from the local DNS resolver on 14 November 2026; this does not establish reachability from other networks.
- **Current continuation:** [Template references](../docs/sprints/template-reference-workflow.md) connect selected single and batch email clients to the existing scoped templates, including bounded local CSS handling. Wider provider contracts and template syntax, scoped callbacks, and broader testing and usability tasks remain open.

## 1. Product outcome and decisions

Build a MIM-branded development and QA workspace with a shared core for messaging, API testing and mocks, test data, diagnostics, automation, AI assistance and other useful developer workflows. Start from the working messaging sandbox and grow with built-in features or suitable established tools. Keep straightforward standalone and open modes, optional local accounts, HTTP/HTTPS choices and practical documented application compatibility. Deliver small, reviewable changes with KISS, DRY and SOLID; refactor behind established interfaces only when doing so reduces real complexity.

The following decisions are already made:

- **Human sign-in:** local username and password accounts only. No SSO, Dex or MIM STS integration is planned. Administrator-created accounts, secure recovery and explicit access grants are required. GitLab workload credentials, if added, authenticate automation and do not introduce human SSO.
- **Authorization:** group membership alone never grants project access. Users require explicit project roles; environments and service credentials further limit access. The current project roles are viewer, developer and admin. Document system administrator privileges separately.
- **AI:** administrators approve providers and model IDs; users explicitly choose an approved model when requesting assistance. Support a local OpenAI-compatible model and approved API-backed endpoints. Credentials stay server-side, and captured content is never sent automatically.
- **Product shape:** build one shared set of developer capabilities, data and screens in MIM DevLab; use the simplest suitable existing implementation or established integration where it solves the same problem. Use other platforms' product and API inventories to discover capabilities for DevLab, and implement common features once as native workflows. Provider contracts can be thin compatibility adapters over that common core where actual client formats differ, not separate duplicated products. Track and verify capabilities individually; no inventory can establish that every possible developer need has been covered.
- **Product language and future design:** present capabilities and connection methods as MIM DevLab workflows, without naming reference platforms or consumer applications in the interface. Preserve compatibility contracts behind those workflows. The user considers the current overall design unsatisfactory and requested a later redesign from the ground up, including pages, navigation and information architecture; existing browser checks do not constitute acceptance of that redesign.
- **Scope:** no real email/SMS delivery by default, exact Mailtrap API parity, external production deployment, public release or repository publication in the initial scope. Local provider simulations must not claim real delivery or externally measured results. Preserve the user's existing environment draft and unrelated work. Use synthetic data in tests.
- **Execution:** Docker or Podman may be used locally. The supplied MIM model endpoint may be exercised with synthetic input. Any future GitLab pipeline result must be recorded separately from local and container results.

## 2. Baseline and evidence

The following is evidence for specific candidates, not proof that the whole platform is finished:

- [Generic connection checks](../docs/sprints/generic-connection-verification.md) cover neutral guidance and selected local compatibility, role and language flows. The [explicit analysis follow-up](../docs/sprints/explicit-email-analysis-verification.md) removes automatic requests in the legacy UI; exact destination disclosure and the requested full redesign remain open.
- [Email form-header checks](../docs/sprints/email-form-header-verification.md) cover selected client fields in the shared capture view, local limits and scoped failure cases. Broader email compatibility remains open.
- [API mock editing checks](../docs/sprints/http-mock-edit-verification.md) cover scoped rule changes, stale edits and selected failure/recovery and concurrent capture cases. [Response-header checks](../docs/sprints/http-mock-response-headers-verification.md) cover ordinary custom headers, including repeated fields; cookie-setting responses and other advanced mock behavior remain open.
- [Workspace navigation checks](../docs/sprints/workspace-navigation-ux.md) cover the redesigned project overview, inbox and settings in selected local browser flows. Full localization and accessibility review remain open.
- [Integration settings checks](../docs/sprints/integration-settings-navigation.md) cover the single connection guide under Settings, scoped shortcuts, viewer access and selected desktop/mobile flows.
- [SendGrid metadata checks](../docs/sprints/sendgrid-metadata-verification.md) cover personalized custom arguments in the shared email view and their bounded fallback.
- [Mailgun variable checks](../docs/sprints/mailgun-variable-verification.md) cover bounded application variables in the shared view, search and original email header.
- [SMTP metadata checks](../docs/sprints/smtp-application-metadata-verification.md) cover sender-supplied application metadata in the same email view and search, including bounded fallback and local transport checks.
- [Populated workspace checks](../docs/sprints/populated-workspace-verification.md) exercise local users, groups, projects, environments, captures and mock rules at a larger synthetic scale in a disposable instance.
- The [Twilio fixture lock investigation](../docs/sprints/twilio-fixture-lock-verification.md) records a controlled reproduction and bounded recovery; the writer responsible for the original intermittent failure was not recorded.
- The [SMTP and MIME comparison](../docs/sprints/mailpit-compatibility-baseline.md) records Bcc and encoded-filename failures followed by focused standalone and scoped reruns; broader protocol, MIME and compatibility coverage remains open.
- [SMTP DATA recovery evidence](../docs/sprints/smtp-data-recovery-verification.md) records retained-envelope, false-success and interrupted-read failures followed by focused and local TCP reruns; broader SMTP and relay behavior remains open.
- The [image-thumbnail follow-up](../docs/sprints/content-safety-verification.md#image-thumbnail-follow-up) records the cyclic-EXIF failure, bounded decoding and local SMTP/browser rerun. TIFF previews, non-JPEG orientation and aggregate resource limits remain open.
- The [capture assertion response follow-up](../docs/sprints/capture-assertion-streaming-verification.md#response-integrity-follow-up) records false passes from mismatched or multiple JSON responses, focused reruns and a local three-channel helper smoke. Duplicate object member detection and real GitLab acceptance remain open.
- The [AI pre-send checks](../docs/sprints/ai-summary-authorization-verification.md#pre-provider-authorization-follow-up) cover selected in-flight access changes before model calls and a local authenticated smoke; the live MIM endpoint and broader AI evaluation remain open.
- [AI input-limit checks](../docs/sprints/ai-input-disclosure-verification.md) disclose when summaries and test ideas use shortened capture content, with selected API and browser evidence.
- [AI cancellation checks](../docs/sprints/ai-cancellation-verification.md) cover selected canceled browser requests, capacity recovery and local-account navigation; a provider can continue processing content already sent.
- [AI provider management checks](../docs/sprints/ai-provider-management-verification.md) cover local administrator settings, safe viewer choices, conflicting edits and a synthetic explicit model request; multi-process operation and real-provider verification remain open.
- [Scoped cursor checks](../docs/sprints/scoped-cursor-pagination-verification.md) cover selected paging changes across email, SMS and webhooks, including local-account isolation; cross-page snapshots and broader load and Unicode testing remain open.
- [Verification-code format checks](../docs/sprints/otp-format-verification.md) record partial-code failures and local API, browser and injected-push reruns; general format recognition and physical-device delivery remain open.
- [Scoped record checks](../docs/sprints/scoped-record-access-verification.md) cover selected access, ownership and sign-out changes during individual reads and stylesheet cancellation. Other endpoints and deployed multi-user behavior remain open.
- The [standalone rqlite webhook follow-up](../docs/sprints/rqlite-storage-verification.md#webhook-body-follow-up) records the original base64-body failure, tested decoding and local HTTP rerun, with legacy-data limits.
- [Scoped channel read checks](../docs/sprints/scoped-channel-access-verification.md) cover selected in-flight account, role, token and sign-out changes, request cancellation, and an isolated four-transport local smoke. Other endpoints and deployed conditions remain open.
- [Combined-search checks](../docs/sprints/scoped-search-snapshot-verification.md#combined-search-snapshot-and-access-follow-up) cover one cross-channel SQLite snapshot, cancellation, selected in-flight access changes and an isolated four-transport local smoke. Later pages and other endpoints have separate limits.
- The [email tag read follow-up](../docs/sprints/scoped-read-integrity-verification.md#email-tag-read-and-search-snapshot-follow-up) records initially successful incomplete reads and a controlled concurrent SQLite snapshot check. [Manual scoped tag checks](../docs/sprints/scoped-email-tags-verification.md), [application-tag checks](../docs/sprints/application-email-tags-verification.md), [standalone exact-filter checks](../docs/sprints/standalone-exact-tag-search-verification.md), [SMTP tag checks](../docs/sprints/smtp-application-tags-verification.md), and [multipart tag checks](../docs/sprints/multipart-email-tags-verification.md) cover selected migration, capture, editing, exact filtering and failure cases; other provider tag formats and broader read snapshots remain open.
- [Arabic workspace checks](../docs/sprints/arabic-workspace-verification.md) cover the language switch, selected project and webhook, RTL layout and appearance in local Chromium. English-only panels, native-language review, broader accessibility and physical-device testing remain open.
- [Capture assertion streaming evidence](../docs/sprints/capture-assertion-streaming-verification.md) records the prior 1,000-ID failure and larger local scans, legacy/cursor handling and observation checks. Time, memory and actual GitLab limits remain explicit.
- [Correlated OTP pagination evidence](../docs/sprints/correlated-otp-pagination-verification.md) records the previous 100-record failure, larger scoped scans and local CI-style rerun. Deadline, concurrent-change and real GitLab limits remain explicit.
- [Scoped API documentation evidence](../docs/sprints/scoped-api-documentation-verification.md) records member access, selected OpenAPI contracts, HTTP/HTTPS and subpath checks. Administrative and advanced scoped routes still need documentation and contract verification.
- [Verification-code authorization evidence](../docs/sprints/verification-code-authorization-verification.md) records initial failures and focused reruns for access changes, sign-out and concurrent correlated captures. It does not establish equivalent rechecks for every API or remove the correlated-code limit.
- Commits `100af20` and `bb8f5b2` add atomic, environment-scoped capture for the observed Senaei SMS request shape. [Local verification](../docs/sprints/senaei-sms-verification.md) covers failures, retries and an isolated run of the selected service source; its locally installed dependencies differ from the QA lockfile, and the deployed Senaei runtime remains unverified. The updated [container smoke](../docs/sprints/container-smoke-bb8f5b2.md) records the tested image.
- [Open-workspace Senaei SMS checks](../docs/sprints/senaei-open-sms-verification.md) cover default and explicit environment selection using the selected service source, plus the connection guide in English and Arabic. Full Senaei deployment, other clients and native-language review remain open.
- [OTP notification-control checks](../docs/sprints/otp-notification-controls-verification.md) cover selected server/device disable failures, cross-tab status and Arabic controls. [Overlap checks](../docs/sprints/otp-notification-overlap-verification.md) cover selected concurrent operations with browser locks; unsupported browsers, interrupted requests and real mobile push delivery retain the documented limits.
- A [four-channel HTTP transport drill](../docs/sprints/shared-http-transport-verification.md) on `bb8f5b2` exercised direct remote plaintext and forged-header denial, certificate verification, HTTPS proxy capture, scope, revocation and cleanup. Other listeners and actual deployment configurations remain open.
- Commit `97d7a5e` restricts form submission and message-provided scripts in the legacy HTML preview after a synthetic email ended a local administrator session. [Content-safety evidence](../docs/sprints/content-safety-verification.md) records the failed attempt, inline-image regression and passing Chrome checks for shared and standalone modes; broader content, browser and proxy coverage remains open.
- A clean archive of `97d7a5e` produced a [locally tested Docker/Podman image](../docs/sprints/container-smoke-97d7a5e.md); both HTTP transport and observed Senaei SMS drills passed again. This remains bounded local evidence, not deployed-application acceptance.
- Commits `0164e37`, `a7670f8`, `c3870ce` and `b650556` extend inspection address checks and detect IPv6 literal links. A loopback DNS fixture verifies checked-address pinning, mixed DNS answers and redirects. [Inspection evidence](../docs/sprints/inspection-network-verification.md) retains failures and the sampled registry comparison; [current image evidence](../docs/sprints/container-smoke-6e0de47.md) records Docker/Podman smokes. Custom translation, organization-specific routes and deployed egress remain open.
- Commit `a8a0104` rechecks AI summary access and selected-record ownership after a model request, and links the request to local-session sign-out. [AI authorization evidence](../docs/sprints/ai-summary-authorization-verification.md) records local failures and reruns; data already sent cannot be recalled, and the broader AI security matrix remains open.
- A [synthetic AI disclosure test](../docs/sprints/ai-disclosure-verification.md) exercises selected email, SMS and webhook fields, one text attachment, cross-project denial and disabled AI. Model resistance to hostile content, broader MIME cases and real-provider privacy review remain open.
- Commits `a9d4a1f` and `c6ea0bc` add scoped correlation-ID pages and let the CI helper assert positive results beyond 100 captures; `6e0de47` makes OTP inspection count only the requested channel. Commit `812d5cb` records short-lived channel observations so captures deleted between polls remain detectable within a documented interval. [Correlation evidence](../docs/sprints/correlation-pagination-verification.md) and [observation evidence](../docs/sprints/correlation-observation-verification.md) retain failures, local packaged reruns and remaining limits.
- Commit `0132818` adds optional redacted JUnit reports to the capture-assertion helper. [Report evidence](../docs/sprints/junit-report-verification.md) records original failures, a macOS Bash correction, interruption tests and a local scoped email/SMS/webhook drill; real GitLab parsing and the complete CI workflow remain open.
- Commit `6d61eb8` rejects local session cookies over remote plaintext, including sign-out and WebSocket requests. [Session transport evidence](../docs/sprints/session-transport-verification.md) retains the initial failures, fixture correction, local TLS-proxy rerun and remaining listener limits.
- Commit `e7770ea` restricts separate Prometheus listeners to loopback in shared mode while preserving standalone binds; test-only `9f29d97` fixes drill cleanup after interruption. [Metrics evidence](../docs/sprints/prometheus-security-verification.md) records the previous remote scrape, scoped reruns, cleanup failures and monitoring limits.
- Commit `4051958` corrects repeated Prometheus counter increments, initial uptime and concurrent statistics reads, and includes scoped email deletions in the deletion total. [Accuracy evidence](../docs/sprints/prometheus-accuracy-verification.md) records the original failures and the real SMTP/timer rerun; broader metric and bulk-deletion coverage remains open.
- Commits `ff97e3f`, `f33222c` and `1a2f44e` repair failed bulk email transactions and reject malformed or ambiguous deletion requests, including null ID entries. Commits `9f29f11`, `a7fd446` and `0b6caa3` move selected, delete-all and search lookup/counting inside their SQLite transactions after simultaneous requests counted one email twice. Commits `55038bd` and `f2a280e` prevent partial deletion when a search row or tag cleanup fails. [Deletion evidence](../docs/sprints/bulk-deletion-verification.md) records the failures, local reruns and remaining concurrency and compatibility limits; [container evidence](../docs/sprints/container-smoke-f2a280e.md) records the tested image.
- Commits `feb0f07` and `43bcb1d` use atomic rqlite batches for standalone selected-email deletion and capture after live failure injection left partial records. [Rqlite evidence](../docs/sprints/rqlite-storage-verification.md) records single-node, three-node and packaged reruns, including leader failover and the remaining transaction gaps; [container evidence](../docs/sprints/container-smoke-43bcb1d.md) records the tested image.
- Commit `b808dc6` makes standalone rqlite delete-all atomic after failures at three deletion steps left partial records. The [rqlite evidence](../docs/sprints/rqlite-storage-verification.md) includes the original packaged failure, retry, concurrency and leader-reelection checks; [container evidence](../docs/sprints/container-smoke-b808dc6.md) identifies the updated image.
- Commit `04930b8` restricts the build context and corrects the local image instructions. [Build-context evidence](../docs/sprints/build-context-verification.md) records synthetic local files entering the previous build, two being served by the packaged standalone app, and passing Docker/Podman allowlist checks; [container evidence](../docs/sprints/container-smoke-04930b8.md) records a local four-channel workflow. Secret-bearing allowed source files and reproducible image inputs remain open.
- Commit `8ea638f` rejects selected unreadable email, SMS and webhook rows instead of returning partial list/search results or logging stored values; `2c151ee` makes the scoped error understandable without exposing the value. [Read-integrity evidence](../docs/sprints/scoped-read-integrity-verification.md) records the initial failures, scoped and standalone reruns, repair and limits; [container evidence](../docs/sprints/container-smoke-2c151ee.md) identifies the tested image.
- Commit `9234c53` normalizes supported Arabic-Indic digits for captured OTP lookup and suppresses notifications when supported codes conflict or unsupported decimal digits prevent a uniqueness check; `1a81048` explains these results in the inbox. [Arabic-digit evidence](../docs/sprints/arabic-otp-verification.md) records the original failures and local reruns; [container evidence](../docs/sprints/container-smoke-1a81048.md) identifies the tested image. Real mobile push and broader message-format coverage remain open.
- Test-only commits `003151e` and `c95f431` add multi-user management and two-project capture isolation checks. The [management evidence](../docs/sprints/management-authorization-verification.md) and [capture evidence](../docs/sprints/scoped-capture-verification.md) identify the checks and remaining content, transport and connection audits.
- Test-only commit `2201363` verifies two-project search, individual raw email export and attachment boundaries; [scoped content evidence](../docs/sprints/scoped-content-verification.md) records the remaining MIME, pagination and rendering work.
- Test-only commit `34494de` verifies expiration and revocation behavior on open SMTP and WebSocket connections; [token lifecycle evidence](../docs/sprints/token-lifecycle-verification.md) records the idle recheck limit and remaining transport work.
- Commits `580e7a0` and `fc54837` harden scoped downloads; `bb9677d` adds a restrictive sandbox to legacy inline attachments after a Chrome test showed a tracking image could load. [Download safety evidence](../docs/sprints/content-safety-verification.md) records both browser runs and remaining content checks.
- Commit `8f944f9` bounds SMTP command and authentication lines after oversized inputs timed out in focused tests. [SMTP limit evidence](../docs/sprints/smtp-command-limit-verification.md) records the passing TCP rerun and remaining transport/content checks.
- Commit `b8db5d9` redacts selected shared capture logs after synthetic addresses and subjects appeared under verbose logging. [Logging evidence](../docs/sprints/shared-capture-logging-verification.md) retains the initial failures, socket rerun and remaining audit scope.
- Test-only commit `2f992e7` verifies that a synthetic receiver decrypts the actual Web Push payload and rejects tampering or a wrong secret. [OTP push evidence](../docs/sprints/otp-push-verification.md) distinguishes this from real-device/provider delivery.
- Commit `fb9fdde` makes shared-era SQLite migration scripts and their version markers atomic after fault injection exposed partial schemas. [Migration evidence](../docs/sprints/sqlite-migration-verification.md) records the failed cases and passing local restart/retry.
- An isolated WAL [backup and restore drill](../docs/sprints/sqlite-backup-verification.md) on `fb9fdde` retained synthetic accounts, grants and captured data; broader recovery scenarios remain open.
- A local [HTTPS proxy browser walkthrough](../docs/sprints/https-proxy-browser-verification.md) on `fb9fdde` covered cookie protections, cross-origin denial, logout/replay and simulated closed-page OTP push using a test-only certificate pin. Real-device and live-service delivery remain open.
- Local [SMTP TLS verification](../docs/sprints/smtp-transport-verification.md) passed plaintext-rejection, STARTTLS and implicit TLS checks with certificate validation and was repeated on `b8db5d9`. Isolated non-root, read-only Docker and Podman smokes passed on `fb9fdde`; [container evidence](../docs/sprints/container-smoke-fb9fdde.md) retains exact image identities and limits. The repeated PWA browser simulation on `fb9fdde` used a pinned synthetic HTTPS certificate and mocked delivery.
- Commit `2634e77` fixes post-login return-path validation and passes local session/TLS-proxy tests, the Go suite and a repeated browser simulation of background OTP alerts. Browser testing through HTTPS proxy and actual mobile push delivery remain open.
- Commit `9efebf6` fixes offline local-administrator recovery after a wrong-tenant test exposed unintended schema creation. The focused regression, synthetic local binary recovery, full Go suite and Go vet passed; the original failure remains recorded in the account verification.
- Commit `ead2ba8` adds the MIM redesign and opt-in PWA OTP notifications. Local browser simulation and bounded non-root, read-only Docker and Podman smokes passed. Physical device installation and delivery through actual push services remain unverified.
- [Scoped Twilio callback verification](../docs/sprints/scoped-twilio-callback-verification.md) covers administrator-approved destinations, signed local-account callbacks, local HTTP/HTTPS receivers and selected denial, revocation and retry cases. Delivery is best effort; scoped email events and broader callback acceptance remain open.
- [Scoped SMS callback activity](../docs/sprints/scoped-sms-callback-report-verification.md) records selected attempt outcomes beside authorized captures and verifies restart, isolation and deletion behavior. It does not make pending callbacks durable.
- [Scoped webhook header checks](../docs/sprints/webhook-header-assertion-verification.md) record local API, access, browser and bounded-concurrency evidence for presence and exact-value comparisons. Broader webhook and accessibility acceptance remains open.
- [Arabic sign-in checks](../docs/sprints/arabic-auth-verification.md) cover selected local-account and signed-out flows, browser preference persistence and exact public-asset boundaries. Other browsers, mobile devices and broader localization remain open.
- [SMS body fidelity checks](../docs/sprints/sms-body-fidelity-verification.md) cover whitespace preservation, selected Twilio Node SDK cases and safe multiline rendering. SMS segmentation and broader provider compatibility remain open.
- Repository branch `feature/platform-foundation`; local candidate `d2c1773` adds the approved AI provider catalog, scoped selection API and UI on top of `7c96959`. It has local verification but is not a release candidate.
- Commit `f6741bf` switched shared access to local accounts. On that candidate, the Go suite, vet, frontend lint/package, shell checks, binary build and scoped capture benchmark passed locally. A synthetic smoke covered local sign-in, explicit project grants, cross-project denial, SMTP, SendGrid, SMS, webhook capture, scoped search, CI assertions, token revocation, password changes and disabling an account.
- A Docker image from that candidate started in standalone and local-account modes with a non-root user, read-only root filesystem and isolated network. This was a readiness/UI smoke, not full container acceptance. A browser smoke covered local sign-in, workspace navigation and sign-out.
- POP3 command logging was changed to avoid recording password arguments and has a regression test. The earlier Mailtrap changelog discrepancy was investigated; the removed sending stub is documented as removed.
- Commit `7c96959` rejects incomplete AI responses and supports an explicit vLLM thinking option. A synthetic request to the supplied MIM endpoint returned model ID `model`; a limited default request ended at its token limit, while a request with thinking disabled completed. This is one model observation, not a general guarantee.
- The new `TestAIProviderSelectionRequiresApprovedScopedChoice` initially **failed** because approved choices were unavailable through the API; it passed after the implementation. Catalog, authorization, malformed selection, secret exclusion, provider error and deadline tests also passed locally. The first deadline-test fixture hung; it was corrected and the same focused tests passed.
- The candidate passed Go 1.25.14 tests and vet, shell checks, frontend lint/package, a scoped capture benchmark and a synthetic local-account/messaging smoke. A Chrome model-selection flow, synthetic MIM summary and isolated non-root, read-only Docker capture/AI smoke also passed. The container image was built from the same application source before the final test-only edit. These are bounded checks, not a full security or release assessment.
- A real GitLab pipeline, comprehensive authorization matrix, full UI/accessibility pass, supported migration/backup restore and upstream compatibility have not been established. The current production npm audit reported six advisories (three moderate and three low) in the RapiDoc dependency tree; their applicability and any breaking upgrade remain open.

## 3. Architecture and trust boundaries

```mermaid
flowchart LR
  User[Local user] --> UI[Browser and management API]
  Admin[System administrator] --> UI
  UI --> Auth[Local sessions and authorization]
  Auth --> Project[Explicit project grant]
  Project --> Env[Environment]
  Client[App or CI job] -->|environment-scoped credential| Ingest[SMTP, email API, SMS and webhook ingest]
  Ingest --> Env
  Env --> Store[(Scoped SQLite storage)]
  UI -->|explicit selection and consent| AI[Approved model provider]
  Env -->|authorized, restricted targets| Callback[Optional callbacks or replay]
```

Use the existing Go server, Vue UI and storage model. Keep one authoritative authorization decision per operation and enforce scope at data access and every protocol boundary. Preserve standalone behavior independently from shared-mode controls. Shared mode currently requires transactional local SQLite; standalone rqlite behavior must remain supported where it already works. Define a separate storage/distribution design before claiming multi-node operation.

Treat incoming messages, HTML, MIME, attachments, webhook content, model output, headers and query parameters as untrusted. Treat credentials, captured content, recipient details and verification codes as sensitive. Avoid logging them; minimize what leaves the selected environment.

## 4. Required capabilities

### Identity, authorization and credentials

- Bootstrap an administrator safely, create/disable users, change/reset passwords, rate-limit sign-in, invalidate sessions after password changes, and document offline recovery. No public self-registration unless explicitly designed later.
- Maintain a permission matrix for system administrators, group members, project viewers/developers/admins, anonymous clients and environment-scoped service credentials. Deny by default, including guessed identifiers and membership changes.
- Check all read, write, delete, attachment, search, export, live-update, AI, administration and automation paths. Revocation and expiration must affect long-lived connections as well as new requests.
- Display service secrets once; scope and expire them, support revocation and rotation, and keep them out of URLs, logs and test reports. Document that disabling a user does not automatically revoke environment-owned credentials unless that behavior is explicitly implemented.
- Enable TLS or a documented trusted local proxy for remote access. Constrain request sizes, browser session and CSRF behavior, security headers, dependency exposure and service listener configuration.

### Email and SMTP

- Cover SMTP ingest, authentication, STARTTLS/TLS, envelope handling, MIME/encodings, attachments, international text, SMTPUTF8 where supported, raw source, HTML and searchable fields. Clearly identify unsupported extensions and limits.
- Test SendGrid v3's implemented endpoint with official SDKs and contract fixtures: accepted fields, authentication, response and failure shapes, attachments and callbacks where supported. A captured subset is not full provider compatibility.
- Preserve useful Mailpit standalone paths, including SMTP, API, search, POP3 where supported, HTML checks and relevant configuration. Shared-mode POP3/IMAP remains disabled or unavailable until environment-scoped authentication and revocation are proven. Evaluate IMAP through a specialized integration before implementing a server.
- Simulate predictable SMTP and delivery failures, delays and throttling; distinguish actual provider behavior from MIM DevLab-specific testing extensions.

### SMS, verification and webhooks

- Complete Twilio-compatible SMS capture with explicit supported endpoint/auth/field/error/status contracts. Cover outbound SMS, delivery state changes, callback signatures, verification-code extraction, ambiguous/missing codes and Unicode/segmentation cases. Add inbound and verification simulations with clear bounds.
- Capture webhooks by environment, retain the method/path/body and appropriately restricted metadata, show safe inspection and search, and test expected headers/body/schema. Do not render untrusted payloads as executable content.
- Add environment-scoped callbacks and, later, replay only behind explicit administrator-approved destination policies. Validate the resolved destination at connection time, address DNS rebinding and redirects, set timeouts, size/rate/retry limits, sign applicable requests, and audit without logging secrets or content. Local test targets must work through an explicitly authorized policy; no unrestricted network proxy.
- Select additional adapters by documented demand and contract evidence. Candidates include SES email/SMTP, Vonage SMS and Saudi/local gateways; investigate SMPP, push, WhatsApp and chat channels as later integration candidates, not implied current support.

### Search, inspection and automation

- Provide environment-scoped search, filters and stable pagination for each capture type, including Arabic/Unicode, dates, recipients, status, tags and correlation IDs where meaningful. Per-channel inbox and search continuation positions handle newer inserts and deleted anchors; each page still sees current data. Safely show email raw/HTML/text, MIME, attachments and webhook bodies.
- Support one correlation ID across channels, reliable counts, positive and negative assertions, OTP retrieval and reproducible scenario failures. ID-only cursor pages and time- and memory-bounded positive assertions cover more than 1,000 captures; correlated OTP checks scan relevant-channel pages within a deadline. Absence checks use short-lived scoped observations that retain channel flags across deletion, with the window, process-restart behavior and limits documented in the README.
- Offer clear API and CLI examples in curl, Go, JavaScript and Python. Include appropriate client SDK integration tests, cleanup and machine-readable assertion results. JUnit output must omit secrets and captured content by default.
- A representative CI workflow must use an isolated environment and scoped, short-lived credentials; capture and assert email, SMS and webhooks; report useful failures; and clean up on success, failure and cancellation. Workload identity exchange is a separately tested enhancement, not a prerequisite to local accounts.

### AI assistance

The [AI platform plan](../docs/sprints/ai-platform-plan.md) maps use cases across development, QA and testing AI-enabled applications, with current capabilities, data boundaries and an ordered delivery path.

- Maintain the administrator-managed provider catalog and selection API/UI established in M0, including the workspace settings screen and the operator-managed file alternative. Reject unsafe managed settings, fail startup on an invalid operator file, and preserve the documented legacy single-model path.
- Expose only safe provider/model labels and destination origins to authorized project users. Never expose credential values or secret environment-variable references. Reject arbitrary user-supplied endpoints, unapproved models, unsafe redirects and cross-project requests before any provider is contacted.
- Before each request, show the destination and exact classes of data sent; require an explicit user action and model choice. Summaries use only selected fields, excluding attachments, webhook headers and query strings. Treat prompt content and responses as untrusted and never execute suggested actions automatically.
- Bound inputs, responses, concurrency, request time and errors. An unavailable provider, timeout, truncated completion or malformed response must fail clearly without affecting ordinary capture/search workflows. Add explicit per-model options only when required, such as the Qwen vLLM thinking switch.
- Verify at least two approved choices with mock services and a synthetic request to the approved MIM model. Do not infer external endpoint reliability, privacy guarantees or provider capabilities from one successful test.

### Experience and operations

- Later redesign the platform's pages, navigation and information architecture from the ground up as a coherent modern workspace; preserve working capabilities and validate representative flows in English and Arabic, light and dark, on desktop and mobile.
- Build clear project/environment selection, connection instructions, permissions, empty and failure states, destructive confirmations, credential handling and a correlation timeline. Keep operator and user guidance accurate for both standalone and shared modes.
- Support English and Arabic, RTL, responsive desktop/mobile layouts, keyboard navigation, clear focus, labels and contrast. Validate branding against official MIM guidelines when supplied; do not claim official approval without them.
- Support an installable PWA and explicitly enabled, environment-scoped OTP notifications, including Web Push when the app is closed. Keep captured content out of offline caches; test device permission, secure origins, notification privacy, subscription revocation and real-device delivery separately.
- Pin toolchains and container inputs where practicable, use lockfile-based installs, produce a small non-root image, restrict exposed ports, and verify read-only runtime behavior. Document Docker and Podman differences that are actually tested.
- Exercise supported database upgrades, backups and restore with ownership, tokens and attachments intact; document rollback compatibility. Establish retention, storage limits, disk-full behavior, health/readiness, useful metrics and privacy-conscious audit events.
- Review dependencies, licenses and security findings; capture risk, fix and verification for each applicable finding. Benchmark representative load, set resource limits from measured requirements, and document single-instance constraints rather than inventing throughput targets.

### Broader developer-platform expansion

The messaging core should leave room for these independently selected capabilities without building an all-purpose platform before its boundaries are proven:

- **API development and service simulation:** scoped HTTP collections and environment variables, OpenAPI import/export, request assertions, schema checks, controlled response rules and safe replay. Evaluate GraphQL, gRPC, WebSocket and event-driven contracts when a concrete consumer needs them.
- **Test data and environments:** versioned synthetic fixtures, deterministic data generation, disposable environment setup, per-job isolation, cleanup and reproducible faults. Never assume that production data is authorized for use as a fixture.
- **Test execution and reports:** integrate established browser, functional, contract, accessibility, load and security tools; provide scoped JUnit and other results with failure links, artifact retention and redaction. Execute only against explicitly authorized test targets.
- **Developer workflows:** small CLI and API clients, shareable project templates, CI components, reproducible local services, debug timelines and useful failure explanations. Avoid building duplicate full-featured clients when integration serves the workflow.
- **Observability and integrations:** correlate selected logs, metrics and traces with a project/test run, and integrate external repositories, CI systems, issue trackers and secret stores only through explicit service permissions and retention rules.
- **Channel and provider catalog:** evaluate additional email APIs, local SMS gateways, SMPP, mobile push and chat providers by demand, documented contract and license. Keep simulation separate from real delivery and clearly identify the compatibility level.

Each integration needs an owner, supported version, permission boundary, data/secret handling, resource limits, availability/failure behavior, maintenance and license review, and isolated acceptance tests. No claim is made that the candidate list covers every tool or protocol.

## 5. Delivery milestones

Each milestone comprises smaller tasks in the sprint tracker. A milestone gate requires its tests and evidence; an unavailable environment is recorded as missing evidence, never as a pass.

1. **M0 — Restore a verifiable working baseline.** The AI selection slice passed its focused rerun and baseline checks on `d2c1773`; preserve both the original failure and passing evidence. The runtime inventory covers source candidate `ead2ba8`; later milestones own the behavioral checks and unresolved gaps.
2. **M1 — Secure shared foundations.** Local-account lifecycle checks passed on `9efebf6`, and the source-derived permission matrix is recorded for `2634e77`. Complete the remaining session checks and prove enforcement across every released path, including long-lived connections. Gate: multi-user and multi-project deny tests plus documented limits pass.
3. **M2 — Reliable storage and packaging.** Prove supported migrations, backup/restore, retention, pinned builds, hardened runtime and recovery. Gate: restore and upgrade drills plus local/container checks pass.
4. **M3 — Email and inspection.** Validate SMTP, SendGrid, search, MIME, attachments, Unicode and practical upstream compatibility in standalone and shared modes. Gate: documented contract tests and scoped end-to-end flows pass.
5. **M4 — SMS, webhooks and simulations.** Complete supported SMS/OTP, webhook, callback and deterministic-failure workflows, with scoped network policies. Gate: success, error and cross-environment denial tests pass.
6. **M5 — CI and QA workflows.** Fix correlation and absence assertions, add cleanup and reporting, and exercise a representative job locally and in an authorized GitLab pipeline. Gate: actual pipeline evidence, or an explicit missing-evidence state until a target is available.
7. **M6 — Approved AI and UX.** Complete approved-model selection, real synthetic model verification, Arabic/RTL, accessibility and guided workflows. Gate: no unapproved data egress, browser verification and usable workflows with AI disabled.
8. **M7 — Release readiness.** Complete end-to-end, privacy, dependency, performance, recovery and operator documentation review; record limitations and supported versions. Gate: all required release criteria in section 8 are evidenced.
9. **M8 — Broader platform expansion.** Add focused API mocking, fixtures, contract testing, CI report or observability integrations only after a concrete need, ownership boundary, license review and isolated test plan are established.

The completed M0 AI work does not bypass M1's full security audit. Other independent documentation and tests may proceed without violating dependencies or sharing mutable test data.

## 6. Reference products and adoption approach

This is a representative survey, not an exhaustive list. Recheck licenses, maintenance and exact version behavior before adopting a dependency or claiming compatibility.

- [Mailpit](https://github.com/axllent/mailpit) and its [API](https://mailpit.axllent.org/docs/api-v1/) establish the upstream SMTP, inspection and API baseline; compare real supported behavior and document deliberate differences.
- [smtp4dev](https://github.com/rnwood/smtp4dev) and [GreenMail](https://github.com/greenmail-mail-test/greenmail) provide useful MIME, mailbox and IMAP/POP3 testing references; evaluate integration for client-retrieval tests rather than assuming shared access is safe.
- [Mailtrap Local](https://github.com/mailtrap/mailtrap-local) and its [sandbox specification](https://github.com/mailtrap/mailtrap-openapi/blob/main/specs/sandbox.openapi.yml) inform project, sandbox, message and analysis workflows without promising API parity.
- [Emulate](https://github.com/vercel-labs/emulate) and [SMS Gateway Simulator](https://github.com/popytech/sms-gateway-simulator) inform inbound SMS, verification and deterministic delivery testing. [Twilio's test credentials documentation](https://www.twilio.com/docs/iam/test-credentials) explicitly distinguishes test-credential behavior from real status callbacks.
- [WireMock](https://github.com/wiremock/wiremock), [MockServer](https://github.com/mock-server/mockserver), [Bruno](https://github.com/usebruno/bruno), [Playwright](https://github.com/microsoft/playwright) and [Testcontainers](https://github.com/testcontainers/testcontainers-go) are candidates for bounded mocks, clients, browser tests and disposable dependencies.
- [GitLab CI services](https://docs.gitlab.com/ci/services/) inform isolated container workflows. [Qwen's model card](https://huggingface.co/Qwen/Qwen3.5-27B) documents model-specific thinking controls; apply such options only to compatible models.

The repository's `docs/sprints/feature-comparison.md` records further references and current gaps. A provider adapter earns a compatibility claim only after its documented endpoints, SDK behavior, authentication and error cases are tested.

## 7. Verification and evidence strategy

For each task, record candidate commit or working-tree state, commands, result, failure details and cleanup. Keep local unit/integration, browser, container, GitLab pipeline and deployment results separate. Use isolated temporary databases, ports, containers and synthetic identities/content. Preserve initial failures and rerun the same acceptance test after remediation.

Representative local commands, run from the repository with the required Go, Node, curl, jq and shellcheck tools installed:

```sh
npm ci
npm run lint
npm run package
go test -count=1 ./...
go vet ./...
bash -n scripts/assert-captures.sh
shellcheck scripts/assert-captures.sh
CGO_ENABLED=0 go build -trimpath -o build/messagepit .
docker build -t messagepit-local-test .
```

Go can instead run in the repository's CI image `golang:1.25.14`. Build the frontend assets first. Use a clean checkout or separate worktree for Go tests if frontend dependencies introduce nested Go packages; do not delete existing user data. Run Podman equivalents where available and record engine, version and actual outcome. A container build does not replace runtime or browser tests.

Test layers: unit validation and authorization; real SQLite integration; multi-user/protocol end-to-end; independent provider/SDK contracts; browser and accessibility; migration, backup and recovery; bounded load and failure injection; then an actual permitted GitLab job. Build a traceable matrix from each released access path to its positive, denied, failure and cleanup checks.

## 8. Release acceptance

All of the following must be demonstrated on the exact release candidate:

1. Local users can sign in/out and be administered safely; no SSO is required. Project and environment boundaries hold across all enabled interfaces, including guessed IDs, revoked/expired credentials and established connections.
2. SMTP, supported email API, SMS and webhook workflows capture, inspect, search, assert and clean up authorized synthetic test data, including representative failure scenarios, attachments and Unicode.
3. Standalone operation and the declared subset of upstream Mailpit behavior pass compatibility tests. Unsupported provider features and shared-mode protocol restrictions are explicit.
4. A real authorized GitLab workflow runs the representative end-to-end test with scoped credentials, safe reporting and cleanup. If no GitLab execution is available, release acceptance remains unproven.
5. Administrators can configure approved model choices; users explicitly request assistance with a clear destination/data disclosure. Invalid or unauthorized choices do not contact a provider; a synthetic approved local-model summary succeeds; normal workflows work without AI.
6. Supported builds, upgrades, migrations, backup/restore, retention, health/readiness and recovery are exercised; practical deployment/resource limits and dependency findings are recorded.
7. MIM UI, Arabic/English, RTL, keyboard access, responsive layouts and error states are verified against agreed acceptance criteria; branding is identified as pending if official guidance is unavailable.
8. No required test is silently skipped or weakened. Critical security and data-isolation findings are resolved; remaining limitations have an owner and a documented disposition.

## 9. Risks, decisions and ownership

- **Cross-project leakage:** engineering owner; maintain the path-by-role matrix and negative tests before enabling each path.
- **Outbound request abuse:** engineering/security owner; approved destination policy, resolved-address checks, no unsafe redirect, bounded retries and synthetic tests are required before enabling callbacks/replay.
- **Data loss or failed upgrade:** storage/operator owner; test migrations and restore from a verified backup before release.
- **Provider drift or overclaimed parity:** integration owner; pin comparison version, test supported SDKs and errors, and publish a capability matrix.
- **AI disclosure, truncation or prompt injection:** AI owner; explicit selection and disclosure, bounded data, no automated action, provider allowlist and error handling.
- **Scope growth:** product owner; prioritize the messaging core and add broader integrations only for an actual workflow.
- **Missing GitLab, branding or capacity information:** product/operator owner; record the exact missing input and keep independent local work moving. These are evidence or design inputs, not permission to fabricate results.

Open decisions to resolve during implementation: official MIM assets and language review; approved callback/replay network destinations; concrete data-retention and performance targets; supported provider/SDK versions; availability of an authorized GitLab project/runner; and which additional gateway has real demand. Defaults remain conservative until each decision is made.
