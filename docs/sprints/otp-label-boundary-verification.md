# Verification-code label boundaries

Snapshot: 12 November 2026. All messages and codes were synthetic.

- **Initial FAIL:** the extractor treated `otp` inside `Hotpot` and other words or identifiers as a label. A correlated SMS lookup returned an unrelated number, and the injected notification sink received it as a verification code. A false match could also make a later genuine code appear ambiguous.
- **Focused rerun — PASS:** English labels no longer match inside another word or identifier, including next to Unicode letters and combining marks. The extractor continues searching after a rejected match. Compact `OTP1234`, explicit `HOTP` and `TOTP`, Arabic digits, and an Arabic label with an attached preposition remain supported. The scoped correlation API returned 404 for the unrelated number and returned the genuine code when one was added. The local push sink suppressed the unrelated number and delivered a later valid code.
- **Automated checks — PASS:** the full Go suite, `go vet ./...`, and focused race tests for extraction, scoped correlation and the local push integration passed in network-disabled containers.

The check is still a text heuristic: a standalone label near an unrelated number can be misinterpreted, and the existing Arabic-label handling is unchanged. These tests do not establish real mobile or push-provider delivery, support for every message format, or completion of the wider SMS and OTP milestones.
