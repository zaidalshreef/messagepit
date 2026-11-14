# SMTP event arguments in application metadata

Status: **verified local workflow**, 14 November 2026. Baseline: `b9c4e74` plus this change. This is a local capture workflow, not a claim of complete provider compatibility or actual delivery.

The SMTP `X-SMTPAPI` header can carry a `unique_args` object. For accepted captures, include its string fields in the existing application metadata view and search alongside the other supported SMTP metadata headers. For expanded recipient batches, use each recipient's already-personalized event arguments, never the original substitution array. Preserve the original headers available to that recipient.

All supported metadata sources form one map. If any source cannot be represented, exceeds the existing metadata bounds, or repeats a key from another source, show the existing unavailable warning and index none of the map for that capture. Continue accepting otherwise valid email and preserve existing rejection and authorization rules. An empty arguments object contributes no fields; `null` and non-string values are unavailable. Existing captured messages are not backfilled.

The existing 32 MiB capture-batch bound remains in force. Reserve the existing capture weight first and omit the whole metadata map with its warning when the additional index copy cannot fit. Persist queued metadata with the same recipient capture and preserve atomic acceptance, cancellation and prior-worker behavior. The independent queue count and byte limits still apply to the resulting stored payload, including metadata, and may reject a full queue without partial acceptance.

## Local verification

All addresses, messages, users and credentials were synthetic. Containers used disposable databases.

- **FAIL, then PASS:** the initial focused tests captured email without event arguments in metadata, and invalid arguments left other fields looking complete. The final tests cover ordinary and expanded captures in standalone, open and local-account modes; merging multiple sources; per-recipient values and scoped search; empty, invalid, conflicting and exactly bounded metadata; malformed-header rejection; and the 32 MiB expanded-batch fallback. A value valid for one recipient and invalid for another affects only the latter.
- **PASS:** mixed immediate and future recipient tests preserve each recipient's metadata, queue release and search. SQLite fault injection on a later write and in-flight token revocation roll back the full batch; a subsequent submission recovers. The focused SMTP tests passed with the race detector.
- **PASS:** the pinned, isolated single-node rqlite verifier ran the ordinary and personalized paths three times, including compressed and uncompressed storage, reindex, queue and release failure, restart and retry, search, and cleanup. This does not prove clustered failover or uncertain-response behavior.
- **FAIL, then PASS:** the first real-SMTP runtime fixture queried the standalone list endpoint as though it were the search endpoint. After correcting the fixture to use the existing search endpoint, the same check passed. Plaintext and certificate-verified STARTTLS clients exercised recipient-specific arguments, MIME attachments, mixed delivery times, cancellation, raw headers and search in all three modes. Local-account checks deny a viewer's SMTP write, other-environment search and revoked credentials; an authorized viewer can inspect and search the captured metadata. Standalone simulated callbacks used only a loopback receiver.
- **PASS:** local Chromium checks in all three modes cover ordinary metadata, conflicting metadata warnings, personalized values, HTML-like text rendering, pending recipients and cancellation. Selected Arabic, dark-mode and 320-pixel layouts were exercised. These checks do not establish full accessibility, native-language or physical-device acceptance.
- **PASS:** the current worker queued personalized captures, the previous `2469c13` worker released them with their metadata, and the resumed current worker produced no duplicates. The disposable fixture advanced due times and removed its resources.
- **PASS:** the full Go 1.25.14 suite and `go vet`, focused race tests, ShellCheck and JavaScript/Python syntax checks passed. Gated rqlite checks were exercised separately above rather than treating their normal-suite skips as a pass.
- **PASS:** the source-mounted preview returned readiness after restart. Integrity-checked before and after snapshots matched across 25 tables; no synthetic email was added to that database. Restart may invalidate in-memory sessions.

Broader provider contracts, actual external delivery, deployed application clients, clustered rqlite, the full redesign and release acceptance remain open. Queue count and byte limits can reject requests normally; adding metadata contributes to the stored payload size. Event arguments are application data retained in captures, search indexes, queued payloads and backups.

Reference: [SMTP event arguments](https://www.twilio.com/docs/sendgrid/for-developers/sending-email/unique-arguments).
