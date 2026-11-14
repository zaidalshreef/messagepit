# Scoped callback destination policy review

Date: 14 November 2026. Owner: messaging. Starting candidate: `9116d74`. This review covers the four implemented project-workspace callback types and the shared destination policy. It does not establish a deployment's network routing, full provider compatibility or real message delivery.

## Contract and boundaries

Each policy is an administrator-managed file with exact environment/URL approvals and explicit address ranges. The four approvals are independent because the data sent differs:

- SMS status callbacks use `MP_SCOPED_CALLBACK_POLICY_FILE`; a sending client selects one approved URL.
- Simulated incoming SMS uses `MP_SCOPED_INBOUND_SMS_POLICY_FILE`; the selected receiver obtains the synthetic message body.
- Simulated email events use `MP_SCOPED_EMAIL_CALLBACK_POLICY_FILE`; approved receivers receive event data for captures in that environment.
- Simulated incoming email uses `MP_SCOPED_INBOUND_EMAIL_POLICY_FILE`; the selected receiver obtains the captured message contents and attachments.

No scoped policy is enabled by default. With no status policy, a submitted status callback is ignored; without an email-event policy, captures do not create those events. Incoming simulations require their separate policies. A policy must be a valid, readable regular file at startup. During operation an invalid or unreadable policy prevents new work that depends on it; a pending attempt whose policy is no longer valid is stopped. Fixing the file permits a new request, but does not automatically replay a stopped job.

The [documented policy rules and limits](../../README.md#scoped-twilio-callbacks) apply to all four categories: explicit loopback or private ranges permit local test receivers, every DNS answer must be approved, the checked address is pinned for the connection, authorization is checked again after resolution, redirects and proxy environment settings are not used, and HTTPS uses system trust roots. HTTP remains available and unencrypted. Jobs, payloads and retries follow the relevant [SMS](../../README.md#scoped-twilio-callbacks), [incoming SMS](../../README.md#simulated-incoming-sms), [email event](../../README.md#project-scoped-email-events) and [incoming email](../../README.md#simulated-incoming-email) limits. Policy and rate limits do not replace organization-specific network controls.

Standalone legacy callbacks do not use these scoped files. Their existing configuration and per-request status URLs have separate behavior, and project captures do not use the standalone global callback defaults. OurSMS callbacks remain unavailable. Later [project webhook replay](scoped-webhook-replay-verification.md) uses a separate receiver policy and an immediate request rather than the callback queue; the four-type review below predates it.

## Focused verification

- **FAIL, then PASS:** The shared policy parser accepted duplicate root or target fields, case variants of the same field, and an unpaired Unicode surrogate. A synthetic SMS request using an ambiguous policy was accepted and captured. The [Go JSON decoder](https://pkg.go.dev/encoding/json#Unmarshal) permits case-insensitive field matches and replaces invalid Unicode unless additional validation is applied. The corrected parser uses the existing strict JSON validator and rejects ambiguous policy fields; the same parser and SMS recovery checks passed afterward.
- **PASS:** All four configured policy paths rejected an ambiguous file at startup and accepted the corrected file. A valid policy with 100 targets and 32 ranges per target remained accepted within the file-size limit.
- **PASS:** In disposable SQLite workspaces, ambiguous policies prevented a new SMS-status capture, a simulated incoming SMS and an email-event capture; each recovered after correction. A queued incoming-email callback was stopped before reaching its synthetic receiver when the policy became ambiguous, and a new simulation succeeded after correction. No external service was contacted.
- **Limits:** The original and rerun tests exercise selected local behavior. Full regression, organization-specific DNS/network routes, other browsers and multi-instance deployment remain unverified. The existing broader listener-transport prerequisite M1.9 and callback-delivery milestone M4.5 stay open.
