# Decoded display names in email client requests

Date: 14 November 2026. Starting candidate: `8eb474a`. Tests use synthetic local captures.

The [email API reference](https://postmarkapp.com/developer/api/email-api) permits display names and comma-separated recipient and reply addresses. MIM DevLab now applies its existing text validation to the decoded display names after parsing From, To, Cc, Bcc and Reply-To. This closes a local inconsistency where an encoded control character bypassed the check on the original request. Valid names with punctuation, Arabic text and ordinary encoded words remain supported. This rule describes local behavior, not complete external-provider validation.

- **FAIL, then PASS:** standalone, open and local-account requests accepted encoded NUL, tab and Unicode control characters, created captures and accepted the same values in validation-only requests. The unchanged tests now reject them without capture or queued callbacks.
- **FAIL, then PASS:** a mixed batch previously captured the invalid item, and scoped template sends accepted it. The unchanged rerun preserves ordered per-item errors, captures the two valid batch items and rejects the invalid template request; a valid request works afterward.
- **PASS:** the full local email adapter package and the official Node SDK 5.1.1 against a disposable network-isolated standalone instance. The SDK check covered an invalid encoded name, a valid named address, mixed batch ordering and capture counts. Existing authentication and environment-isolation checks passed locally.
- **Limits:** no live provider, real delivery, full application regression or deployed runtime was tested.
