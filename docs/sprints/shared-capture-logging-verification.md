# Shared capture logging verification

Snapshot: 12 November 2026. Application source candidate `b8db5d9b4ef6ac1fc7a1497518689d813ef0222b` on `feature/platform-foundation`. These checks cover selected SMTP, SendGrid-compatible email and Twilio-compatible SMS logging paths; they are not a complete log-redaction audit.

- **Initial FAIL:** focused tests showed shared-mode SMTP message and recipient details, a SendGrid recipient and SMS test numbers in debug or warning logs. A four-channel loopback smoke with verbose logging also found synthetic email addresses or a subject in its log.
- **PASS:** the same focused tests and socket smoke passed after the change. Shared SMTP command and response details are redacted while response codes are retained; selected message parsing, recipient-rejection, Bcc, SendGrid storage and SMS simulated-rejection logs omit the tested data. Synthetic credentials were not found in the smoke's application log.
- **PASS:** a focused callback test confirms shared SMTP warnings/errors do not use the legacy instance-wide client-error broadcast; the sampled standalone debug line and error broadcast are retained in that test. This is a direct callback test, not an end-to-end WebSocket acceptance result.
- **PASS:** the verbose socket smoke also repeated two-project SMTP, SendGrid, SMS and webhook capture/isolation checks, credential rejection and SMTP command-limit checks. It explicitly enabled insecure SMTP authentication only for loopback testing. Separate certificate-verifying local STARTTLS and implicit TLS checks passed on the same application source.
- **PASS:** `go test -count=1 ./...`, `go vet ./...` and focused `go test -race` for the new SMTP and provider logging checks passed.

Shared-mode logs still include operational information such as client IP addresses and random record IDs. Other paths, error cases, access logs, third-party components and standalone-mode logs have not been comprehensively reviewed; standalone verbose logging can include message details. Protect access to logs and keep M1.8/M7.1 open until broader redaction and failure cases are tested.
