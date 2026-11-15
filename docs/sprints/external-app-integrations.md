# MIM DevLab: existing application integration review

Inventory snapshot: 2026-11-11; local SMS drills updated 2026-11-13 and selected client source identities checked 2026-11-14. This is a source inventory and bounded compatibility review, not deployment acceptance. MIM DevLab was formerly presented as MessagePit; existing protocol names and configuration identifiers remain unchanged until a compatibility-safe migration is implemented.

## Scope and evidence

- The local inventory covered the user's Documents, Desktop, Downloads, `ai-platforms`, `b`, and Codex worktrees, excluding dependency and cache directories. It found 904 checkouts/worktrees associated with 171 distinct Git common directories. These are not 171 distinct applications.
- A keyword scan of one representative `HEAD` per Git common directory found email signals in 43, SMS signals in 38, and webhook signals in 35. These are leads, not proven integrations; generated code, tooling, duplicates, or unrelated uses can match. One stale worktree was unavailable, so its contents were not assessed.
- The targeted inspection reads committed source. A later isolated SMS test used copies of three selected files and the existing local vendor directory mounted read-only. Dirty worktrees, other branches, deployed settings and live systems were not changed or verified. Cached remote-tracking refs are not proof of the current remote branch.
- Permission to change runtime settings applies to an isolated test environment while preserving application branch code and committed files. No real application has been reconfigured or contacted as part of this review.

## Senaei backend: first integration target

Repository: `/Users/zaid/Documents/Digital-Transformation/senaei/backend`. At inspection, local `mim/qa` pointed to `c7e3d6cd3741bc7cd7325f23b5f33154d0dea8d5`; cached `origin/mim/qa` pointed to `242cd53a4acc1e868a9937ab27bb636249c6e118`. These differ, and neither is asserted to be the current remote. The current checkout was dirty and was not checked out, reset, or modified. The inspected mail and SMS source files have identical Git blob IDs on both QA refs: `a4a02fe486c5400f15f0e4912fff5bf99e325b46` and `46fd1d3ae80981b15a28a2570ab2dc8750d29206`, respectively.

### Email

`config/mail.php` contains an SMTP mailer configured with `MAIL_MAILER`, `MAIL_URL`, `MAIL_HOST`, `MAIL_PORT`, `MAIL_ENCRYPTION`, `MAIL_USERNAME`, and `MAIL_PASSWORD`. A [local SMTP drill](senaei-smtp-verification.md) exercised runtime settings, queued mail and worker restart against DevLab without changing the application branch. It identified an empty-`MAIL_URL` failure and showed that `MAIL_ENCRYPTION=tls` did not by itself require TLS in the tested Laravel/Symfony versions. The selected local `mim/qa` source passed the separate uncached mail drill but failed configuration caching and its [actual HTTP challenge](senaei-host-runtime-verification.md). A different [cached remote-tracking source](senaei-cached-qa-http-verification.md) passed the actual HTTP challenge with uncached and cached settings. These checks do not establish the current remote ref or a deployed application.

### SMS

`app/Services/Sms/SmsService.php` posts JSON to `services.sms.base_url`, authenticates with a bearer token, and sends `src`, `dests` (an array), `body`, and `priority`; a successful HTTP response is treated as success. The source uses a configured retry count. The related configuration exposes `SMS_BASE_URL`, `SMS_DRIVER`, `SMS_RETRY`, `SMS_SRC`, `SMS_TOKEN`, and `SMS_USERNAME`; verify which values the chosen runtime actually loads.

The DevLab Twilio-compatible endpoint uses a different request shape. The separate [observed-client SMS adapter](senaei-sms-adapter-contract.md) captures the bearer-authenticated JSON subset without forwarding SMS. A [local Docker drill](senaei-sms-verification.md) exercised the exact selected service source through verified HTTPS with synthetic settings and data, including project isolation, failures and retry. Its locally available dependencies differ from the QA lockfile, so it does not establish the deployed Senaei runtime, other callers or complete OurSMS compatibility. Repeated successful requests create separate captures; ambiguous failures followed by retry can duplicate them.

## Other application leads

| Local source inspected | Observation | Next proof |
| --- | --- | --- |
| `Digital-Transformation/ip-platform/backend` (`c34910c5a207`) and `Digital-Transformation/mim-website/backend` (`2acada9f65dd`) | Both selected `MimSmsService` files submit `msg`, comma-separated `numbers`, and `username` with `X-API-Key`; URL and token use runtime settings. | The [local client drill](mim-sms-client-verification.md) covers their selected source with synthetic inputs, a replaced username and nonmatching dependencies. Verify the chosen deployment, lockfiles, runtime settings and TLS separately. |
| `Digital-Transformation/senaei/shared-services` (`7c1989aaba50`) and `MIM21/appointments` (`26fdf2aab18d`) | Laravel mail configuration exists; messaging code needs targeted review. | Confirm runtime overrides, selected drivers and scoped test routes. |
| `MIM21/tohemmona/notificationservice` (`1737c0adbc85`) | The .NET SMS client formats a URL from settings, including credential fields; its batch overload expects the literal success response `100`. | Establish a disposable runtime settings override, verify encoding with synthetic values, and prevent sensitive query strings from being retained in request or proxy logs. |
| `MIM21/adaa-worker` (`943c3a41438c`) | The Java SMS client places credentials and message fields in a query to a hard-coded HTTPS destination. | Prove isolated routing and TLS trust without changing the application, logging sensitive query strings, or intercepting real traffic. Verify encoding and response handling with synthetic values. |
| `Digital-Transformation/compass/cms` (`2b0c87d47dc5`) | Node mailer-related source is a candidate. | Inspect its selected mail transport and environment configuration. |

The abbreviated IDs above identify locally inspected commits only. Each additional app requires its own branch, transport, authentication, request/response, configuration and isolation review. No universal compatibility is implied.

For reproducibility, the selected .NET client is `MIM.Notifcations.Services/SMS/RestSms.cs` (blob `c318616cfc041a0043fad6d184eabefa6665eda8`) at commit `1737c0adbc855e0bfc535a3140805947c90f6825`; its number helper and settings type are `SMSProvider.cs` (blob `541e1ee857b8a2b3493f6904e195446a936a98c6`) and `SMSSetting.cs` (blob `96dbcfd57325272d439bcac73b4a7f9426cc2a0b`). The selected Java client is `src/main/java/sa/gov/mim/adaaworker/service/SmsService.java` (blob `c3ea03bad7c2386436e0217a6a42f5752ede9ec6`) at commit `943c3a41438c5d390e62af4cec1e72cc729ec09b`. These source observations are not runtime compatibility evidence; a shared adapter and unchanged-client drills remain unverified.

The [legacy GET ingress assessment](legacy-sms-ingress-assessment.md) reproduces data loss with one synthetic URL template using the unchanged .NET client source on an available .NET 9 SDK. The target .NET 5 runtime, Java runtime, safe routing and query-log controls remain unverified. No adapter was added for these clients.

## Ordered implementation and acceptance

1. Preserve the existing SMTP and Twilio contracts while completing shared-mode authorization and environment isolation.
2. The observed SMS subset has local implementation and test evidence. Before claiming deployment compatibility, verify the selected current QA source, locked dependencies, runtime settings, TLS trust and other callers in an isolated Senaei test deployment, with synthetic data and no application code changes.
3. The [selected cached-QA source](senaei-cached-qa-http-verification.md) passes a local HTTP challenge using runtime-only SMTP settings with and without cached configuration. The separate [queue drill](senaei-smtp-verification.md) used a synthetic mailable and worker. Confirm the intended current source and its deployed configuration and queue independently; the earlier local `mim/qa` candidate's failures remain open.
4. For each additional application, inspect the exact selected source and decide whether runtime configuration, an existing compatible adapter, or a controlled test-only proxy is sufficient. Treat a hard-coded endpoint, URL credentials, TLS trust, or an unproven settings store as an explicit unresolved prerequisite, not a pass.
5. Add application-specific fixtures and a supported-contract matrix only after these tests pass. Keep real delivery disabled by default, avoid storing or printing secrets, and isolate test data from real users and production services.

These are pending integration tasks. The inventory does not establish live QA connectivity, deployed settings, provider parity, or end-to-end acceptance.
