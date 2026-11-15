# SendGrid unsupported template and scheduling fields

Date: 13 November 2026. Starting candidate: `57a84cc` plus this change. All requests, addresses and credentials in these checks were synthetic. The [SendGrid Mail Send reference](https://www.twilio.com/docs/sendgrid/api-reference/mail-send/mail-send) describes template rendering, substitutions and message or personalization scheduling.

At this candidate, MIM DevLab returned a structured HTTP 400 identifying `template_id`, `dynamic_template_data`, `substitutions` or `send_at` if the field appeared at the root or in any personalization. This applied even to null, empty or zero values. Validation happened before any recipient was stored. A later [personalized-content workflow](sendgrid-substitutions-verification.md) supports bounded personalization-level substitutions, the [template workflow](email-template-workflow.md) adds a bounded local template subset, and [JSON scheduling](json-email-scheduling.md) supports bounded `send_at` values. Root substitutions remain unsupported.

- **FAIL, then PASS:** SQLite tests in standalone, open-workspace and local-account modes initially showed all selected fields being ignored and messages stored. The rerun checks root and later-personalization fields, null and zero values, clear errors, no partial captures, and an ordinary two-recipient request afterward.
- **FAIL, then PASS:** SendGrid Node SDK 8.1.6 initially sent a dynamic-template request to the previous source-mounted candidate and received success. The final SDK reruns in local-account and open workspaces check rejection of dynamic templates, substitutions and global and per-personalization scheduling, with no extra captures; selected supported messages and personalized headers still pass. The SDK sends only to guarded local listeners. Synthetic DevLab credentials produce the SDK's API-key format warning.
- **Fixture correction:** An initial SDK assertion expected dynamic-template data without a dynamic template ID to reach the server. The SDK itself removes that data in this case. The fixture now supplies a dynamic template; the independent API test checks the data field without a template ID.
- **PASS:** The full Go suite, Go vet, focused SendGrid race checks and frontend lint passed. No frontend build was necessary for this server-only behavior change.
- **PASS:** A protected online SQLite backup matched the existing preview before restart. The preview responded afterward, passed integrity checks and retained identical rows in all 22 tables. No application image was rebuilt. The restart may invalidate in-memory sessions and pending notifications.

At this candidate these fields were rejected, not simulated. Later bounded personalization and [template](email-template-workflow.md) support is documented separately. Other unsupported fields can still be ignored, and the simulator does not claim complete provider parity or real email delivery. Live provider behavior, other SDK versions and broader error compatibility remain unverified.

## Delivery and rendering option follow-up

The JSON capture endpoint rejects explicit root `asm`, `ip_pool_name`, `sections`
and `mail_settings.spam_check` fields, plus the `On-Behalf-Of` header, with a
clear HTTP 400 before capturing, scheduling or validating a message. Explicit
null and disabled values are also rejected. The local application has no
matching group-specific unsubscribe, IP-pool selection, section expansion,
per-request spam-check or delegated-account behavior; rejecting these requests
avoids presenting a capture as though those settings were applied. Existing
local suppressions, supported substitutions, other settings and ordinary
requests retain their documented behavior. Other unsupported or unknown fields
are not covered by this change.

Before the correction, focused mixed immediate/scheduled requests containing
`asm`, `ip_pool_name`, `spam_check` or the delegated header returned HTTP 202
or a successful validation-only response in standalone, open and local-account
modes. The section field was also ignored by the request structure. The
focused race run below passed after the correction, including case variants,
explicit nulls, validation-only requests, viewer denial, cross-environment
checks, zero partial captures/queue entries/callback jobs, and a valid retry.
Existing scheduling, Bcc, footer, suppression and batch-delegation tests also
passed.

The installed `@sendgrid/mail` Node SDK 8.1.6 independently sent each of the
five option types to a source-mounted application in a disposable, network-
isolated open workspace. Both ordinary and validation-only requests returned
HTTP 400, the inbox stayed empty, and a supported retry returned HTTP 202 with
one capture. The temporary containers were removed; no image was rebuilt and
no real provider was contacted. These checks preceded the instruction to reuse
the existing development container. Local-account SDK behavior and a full
regression suite were not tested in this follow-up. The [Mail Send reference](https://www.twilio.com/docs/sendgrid/api-reference/mail-send/mail-send)
documents group and IP-pool inputs, and the [section-tag reference](https://www.twilio.com/docs/sendgrid/for-developers/sending-email/section-tags)
describes section substitutions.

```sh
go test -race -count=1 -run '^(TestUnsupportedDeliveryOptionsDoNotCreateCaptures|TestRejectsUnsupportedTemplateAndInvalidSchedulingBeforeCapture|TestValidationOnlyEmail|TestValidationOnlyHeader|TestScopedJSONSuppressionAndBypass|TestMailSettingsBCCUsesFirstPersonalization|TestCapturedMailFooter|TestScheduledJSONMixedPersonalizations|TestScheduledBatchRejectsDelegatedAccount)$' ./internal/sendgrid
```

To repeat the remaining unsupported-field SDK checks, install `@sendgrid/mail@8.1.6` in an isolated prefix and run `scripts/fixtures/sendgrid-sdk-attachments.cjs local` against a disposable local-account runtime on `8073/8173`, or `open` against a disposable open workspace on `8074/8174`, with `SENDGRID_SDK_DIR` set to that prefix. The fixture no longer expects supported personalization substitutions to be rejected; their current checks are documented separately. Do not run the fixture against an existing workspace.
