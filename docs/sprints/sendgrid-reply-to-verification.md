# SendGrid reply-address verification

Date: 13 November 2026. Starting candidate: `4c837b9` plus this change. All accounts, messages and listeners were synthetic and local; no email was sent to the real provider.

- **FAIL, then PASS:** Standalone, open-workspace and local-account captures discarded `reply_to` and `reply_to_list`, while malformed or conflicting fields still returned 202. Focused tests now check one reply address, multiple ordered addresses with display names, an empty list and rejection before capture of null, invalid, duplicate, conflicting or oversized fields.
- **PASS:** A list of 1,000 unique addresses was stored and parsed; 1,001 returned HTTP 400 without capture. This checks the selected [documented limit and mutual exclusion](https://www.twilio.com/docs/sendgrid/api-reference/mail-send), not every provider validation rule. DevLab compares list addresses case-insensitively.
- **FAIL, then PASS:** SendGrid Node SDK 8.1.6 initially lost the single reply address against the previous source-mounted listener. After the fix, local-account and open-workspace listeners retained the single and multiple reply addresses for the intended recipients. The fixture also rechecked selected attachments, sender and subject overrides, viewer denial and environment isolation.
- **PASS:** A fresh Chromium session displayed two reply addresses in the scoped email detail and checked the selected Arabic, right-to-left dark layout at a 320-pixel viewport. An earlier browser session logged WebSocket disconnections when its server was deliberately restarted; the fresh session passed after restart. This is not physical-device or cross-browser acceptance.
- **PASS:** The full Go test suite, `go vet` and the focused SendGrid race test passed using Go 1.25.14. No application image was rebuilt.
- **PASS:** The development preview was restarted after a protected SQLite online backup. It returned HTTP 200, passed database integrity checks and retained identical rows in all 22 tables. In-memory sessions and pending notifications are reset by the restart.

An empty list produces no Reply-To header. Reply fields only affect captured messages; the sandbox does not send replies. Templates, substitutions, per-personalization headers and scheduling remain incomplete and unsupported fields can still be ignored. Keep M3.3 open.
