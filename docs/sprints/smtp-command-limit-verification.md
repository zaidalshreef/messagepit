# SMTP command-line resource limit verification

Snapshot: 12 November 2026. Source candidate `8f944f9b106eae5176d26900a7ea00605e53229a` on `feature/platform-foundation`. These are focused SMTP resource and scoped capture checks, not a complete content, transport or denial-of-service assessment.

- **Initial FAIL:** a regression test sent 32 KiB without a newline on a command line and during an `AUTH LOGIN` response. Both cases timed out waiting for a rejection because the server buffered the input while waiting for a newline.
- **PASS:** the same regression test passed after bounding SMTP command and authentication lines to 16 KiB including the line ending. Oversized input receives a `500` response and the server closes the connection. A boundary test accepts a line exactly at the limit and rejects one over it. The separate SMTP `DATA` path continues to use its message-body limits.
- **Initial harness FAIL, then PASS:** the first local TCP smoke expected an orderly EOF after the `500` response but received a TCP reset because unread client bytes remained. The check was corrected to accept either close or reset after verifying the error response. The same socket test then passed for command and authentication input without a newline.
- **PASS:** on the same locally built source, real loopback sockets captured synthetic SMTP, SendGrid-compatible email, Twilio-compatible SMS and webhooks across two isolated projects. Missing, invalid, viewer and revoked service credentials were rejected, and authorized captures stayed in their assigned environments. SMTP authentication without TLS was enabled only for this loopback test.
- **PASS:** `go test -count=1 ./...`, `go vet ./...` and `go test -race -count=1 ./internal/smtpd` completed successfully.

The 16 KiB command limit applies to standalone and shared modes and is documented in the README. SMTP remote TLS, slow-client behavior beyond this limit, legacy inline attachments, malformed MIME, browser rendering, other input limits and log redaction remain separate open checks; this result does not complete M1.8.
