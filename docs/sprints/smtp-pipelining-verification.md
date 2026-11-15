# SMTP pipelining verification

The SMTP listener advertises `PIPELINING` in its EHLO response. It handles grouped commands in order using the existing transaction and capture paths. A recipient acknowledged with `250` counts toward the recipient limit even if the configured policy silently discards it; a new MAIL command cannot replace that transaction until it is reset or finished. This keeps a discarded recipient out of captures while preserving the client-visible transaction and limit.

The STARTTLS upgrade now retains bytes already read into the SMTP buffer as TLS input. After a successful handshake, greeting, authentication, sender, recipients and forwarded identity are still reset. Buffered plaintext cannot become an SMTP command after the upgrade: an invalid TLS handshake closes the connection. The behavior is informed by [RFC 2920](https://www.rfc-editor.org/rfc/rfc2920) and [RFC 3207](https://www.rfc-editor.org/rfc/rfc3207).

## Focused evidence

On 2026-11-15, focused tests ran in the existing source-mounted development container with the Go race detector, offline module lookup, synthetic loopback listeners and temporary SQLite databases. The demo database was not used.

- The initial pipelining and buffered-handshake tests failed because EHLO omitted the extension and a buffered TLS ClientHello timed out. After the changes, both passed.
- A separate recipient-limit test initially failed because a third silently discarded recipient received `250` instead of `452`. The focused rerun passed after accepted-but-discarded recipients were included in the limit.
- Tests passed for ordered MAIL/RCPT/DATA replies, rejected sender and recipient handling, RSET, a temporary handler or storage failure followed by a successful transaction, and a following command group in the same input as a DATA terminator. Rejected recipients and previous message contents did not enter the next capture.
- Standalone, open-workspace and local-account captures passed against temporary databases. A viewer could not authenticate for SMTP capture, an unauthenticated capture was rejected, a revoked writer could not store a later message, and another environment remained empty.
- Verified-certificate loopback STARTTLS and implicit TLS connections passed, as did existing tests for the post-STARTTLS reset and failed handshake. One synthetic test sends the ClientHello together with STARTTLS to force buffered bytes; this is a robustness test, not a recommendation for normal clients. Another confirms buffered plaintext causes TLS failure and connection closure.
- A local Python standard-library `smtplib` client discovered the EHLO extension, sent an envelope group before reading replies and captured a message. The test skips when Python is unavailable.

The final race-enabled run selected `TestSMTPPipeliningCountsSilentlyDroppedRecipients`, `TestSMTPPipeliningOrderedTransactionsAndRecovery`, `TestSMTPPipeliningCaptureModesAndRecovery`, `TestSMTPPipeliningTLSModes`, `TestSTARTTLSRetainsBufferedHandshakeBytes`, `TestSTARTTLSRejectsBufferedPlaintext`, `TestSMTPPythonClientPipelinesCommands`, `TestSMTPEnvelopeKeywordsAtStart`, `TestSMTPSizeDeclarationProtocol`, `TestSTARTTLSResetsPreUpgradeSession`, `TestSTARTTLSScopedCredentialMustBeReauthenticated`, and `TestSTARTTLSFailedHandshakeClosesSession` in `./internal/smtpd` and passed.

Replies are flushed individually rather than combined. No throughput or large-batch stress benchmark, deployed application, external provider or complete SMTP conformance suite was verified. Clients must still follow RFC 2920 group and response handling rules. This evidence covers this workflow and does not close all M3.1 work.
