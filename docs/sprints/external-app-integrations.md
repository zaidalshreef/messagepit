# MIM DevLab: existing application integration review

Snapshot: 2026-11-11. This is a read-only source inventory and an integration plan, not a compatibility or deployment acceptance report. MIM DevLab was formerly presented as MessagePit; existing protocol names and configuration identifiers remain unchanged until a compatibility-safe migration is implemented.

## Scope and evidence

- The local inventory covered the user's Documents, Desktop, Downloads, `ai-platforms`, `b`, and Codex worktrees, excluding dependency and cache directories. It found 904 checkouts/worktrees associated with 171 distinct Git common directories. These are not 171 distinct applications.
- A keyword scan of one representative `HEAD` per Git common directory found email signals in 43, SMS signals in 38, and webhook signals in 35. These are leads, not proven integrations; generated code, tooling, duplicates, or unrelated uses can match. One stale worktree was unavailable, so its contents were not assessed.
- The targeted inspection below reads committed source only. Dirty worktrees, other branches, deployed settings and live systems were not changed or verified. Cached remote-tracking refs are not proof of the current remote branch.
- Permission to change runtime settings applies to an isolated test environment while preserving application branch code and committed files. No real application has been reconfigured or contacted as part of this review.

## Senaei backend: first integration target

Repository: `/Users/zaid/Documents/Digital-Transformation/senaei/backend`. At inspection, local `mim/qa` pointed to `c7e3d6cd3741bc7cd7325f23b5f33154d0dea8d5`; cached `origin/mim/qa` pointed to `242cd53a4acc1e868a9937ab27bb636249c6e118`. These differ, and neither is asserted to be the current remote. The current checkout was dirty and was not checked out, reset, or modified. The inspected mail and SMS source files have identical Git blob IDs on both QA refs: `a4a02fe486c5400f15f0e4912fff5bf99e325b46` and `46fd1d3ae80981b15a28a2570ab2dc8750d29206`, respectively.

### Email

`config/mail.php` contains an SMTP mailer configured with `MAIL_MAILER`, `MAIL_URL`, `MAIL_HOST`, `MAIL_PORT`, `MAIL_ENCRYPTION`, `MAIL_USERNAME`, and `MAIL_PASSWORD`. A test deployment can therefore be *designed* to point its SMTP transport at an isolated DevLab environment, without changing the application branch. `MAIL_URL` may take precedence over individual settings and must be accounted for. Verify the actual Laravel configuration cache and queue-worker lifecycle, the selected transport, network reachability, SMTP authentication and TLS requirements for the exact deployment before calling the integration successful.

### SMS

`app/Services/Sms/SmsService.php` posts JSON to `services.sms.base_url`, authenticates with a bearer token, and sends `src`, `dests` (an array), `body`, and `priority`; a successful HTTP response is treated as success. The source uses a configured retry count. The related configuration exposes `SMS_BASE_URL`, `SMS_DRIVER`, `SMS_RETRY`, `SMS_SRC`, `SMS_TOKEN`, and `SMS_USERNAME`; verify which values the chosen runtime actually loads.

The existing DevLab Twilio-compatible endpoint uses a different authentication and request shape. It is not evidence of Senaei compatibility. A future adapter needs to accept the observed bearer-authenticated JSON contract and return the status behavior the client expects. Bind it to an environment-scoped credential and captured records, enforce limits, and never forward requests to a real SMS provider. Tests must use synthetic data and cover successful capture, malformed inputs, missing or incorrect credentials, environment isolation, retry/error behavior, oversized requests, and cleanup. Confirm the exact response requirements and any other client callers before declaring support.

## Other application leads

| Local source inspected | Observation | Next proof |
| --- | --- | --- |
| `Digital-Transformation/ip-platform/backend` (`c34910c5a207`) and `Digital-Transformation/mim-website/backend` (`2acada9f65dd`) | Laravel mail configuration and SMS-related source exist. | Inspect each selected branch and HTTP contract separately; names alone do not establish adapter compatibility. |
| `Digital-Transformation/senaei/shared-services` (`7c1989aaba50`) and `MIM21/appointments` (`26fdf2aab18d`) | Laravel mail configuration exists; messaging code needs targeted review. | Confirm runtime overrides, selected drivers and scoped test routes. |
| `MIM21/tohemmona/notificationservice` (`1737c0adbc85`) | .NET source has email settings and an SMS provider that formats a request URL from settings, including credential fields. | Determine where settings are stored and whether a safe test override is supported. Avoid URL credential logging and test with synthetic credentials only. |
| `MIM21/adaa-worker` (`943c3a41438c`) | Java SMS source uses a constant base URL and configurable credentials. | A simple endpoint environment override is not established. Assess a controlled test-only routing/proxy option and TLS trust before proposing one; do not modify the application branch or intercept real traffic. |
| `Digital-Transformation/compass/cms` (`2b0c87d47dc5`) | Node mailer-related source is a candidate. | Inspect its selected mail transport and environment configuration. |

The abbreviated IDs above identify locally inspected commits only. Each additional app requires its own branch, transport, authentication, request/response, configuration and isolation review. No universal compatibility is implied.

## Ordered implementation and acceptance

1. Preserve the existing SMTP and Twilio contracts while completing shared-mode authorization and environment isolation.
2. Add the Senaei-compatible SMS adapter as a small, separately documented contract once its scope and response behavior are verified. Use a synthetic Laravel-compatible client against an isolated local DevLab instance; run positive, negative, cross-environment and cleanup cases.
3. Prove SMTP capture with an isolated Laravel test deployment using runtime-only settings, including any cached configuration and queue workers. Record exact source, application configuration *names*, DevLab candidate, network and test evidence separately.
4. For each additional application, inspect the exact selected source and decide whether runtime configuration, an existing compatible adapter, or a controlled test-only proxy is sufficient. Treat a hard-coded endpoint, URL credentials, TLS trust, or an unproven settings store as an explicit unresolved prerequisite, not a pass.
5. Add application-specific fixtures and a supported-contract matrix only after these tests pass. Keep real delivery disabled by default, avoid storing or printing secrets, and isolate test data from real users and production services.

These are pending integration tasks. The inventory does not establish live QA connectivity, deployed settings, provider parity, or end-to-end acceptance.
