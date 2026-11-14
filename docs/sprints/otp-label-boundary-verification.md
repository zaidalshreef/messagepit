# Verification-code label boundaries

Snapshot: 12 November 2026. All messages and codes were synthetic.

- **Initial FAIL:** the extractor treated `otp` inside `Hotpot` and other words or identifiers as a label. A correlated SMS lookup returned an unrelated number, and the injected notification sink received it as a verification code. A false match could also make a later genuine code appear ambiguous.
- **Focused rerun — PASS:** English labels no longer match inside another word or identifier, including next to Unicode letters and combining marks. The extractor continues searching after a rejected match. Compact `OTP1234`, explicit `HOTP` and `TOTP`, Arabic digits, and an Arabic label with an attached preposition remain supported. The scoped correlation API returned 404 for the unrelated number and returned the genuine code when one was added. The local push sink suppressed the unrelated number and delivered a later valid code.
- **Automated checks — PASS:** the full Go suite, `go vet ./...`, and focused race tests for extraction, scoped correlation and the local push integration passed in network-disabled containers.

The check is still a text heuristic: a standalone label near an unrelated number can be misinterpreted, and the existing Arabic-label handling is unchanged. These tests do not establish real mobile or push-provider delivery, support for every message format, or completion of the wider SMS and OTP milestones.

## Arabic label boundary follow-up

14 November 2026. Starting candidate: `9185885`. The shared extractor now rejects `رمز التحقق` when it is embedded in a longer word or identifier, while preserving selected attached Arabic conjunctions and prepositions such as `ورمز التحقق` and `برمز التحقق`. Compact digits and the existing supported digit sets remain available. The same boundary applies when an email subject authorizes a generic following-code instruction.

- **FAIL, then PASS:** six focused cases previously returned an unrelated number or an incorrect ambiguity for embedded or suffixed Arabic labels. The rerun rejects those candidates, finds a later valid label, preserves common prefixes and still rejects conflicting codes.
- **PASS:** the shared extractor tests and scoped SMS, email and correlated-code API checks passed with synthetic data. The existing local CI-viewer fixture also passed. These checks did not send a real PWA notification or run the full regression suite.

This is still a text heuristic and does not recognize every Arabic prefix, diacritic or verification phrase. A standalone label followed by an unrelated number can still be misidentified; broader OTP behavior remains open under M4.2.
