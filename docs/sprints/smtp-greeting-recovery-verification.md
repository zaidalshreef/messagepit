# SMTP greeting recovery

Date: 14 November 2026. Starting candidate: `2f37ac2`. [RFC 5321 sections 4.1.1.1 and 4.1.4](https://datatracker.ietf.org/doc/html/rfc5321#section-4.1.4) require a greeting argument and specify that a rejected EHLO must preserve the existing session state. The RFC also advises tolerating historical identifying text after an address literal.

- **FAIL, then PASS:** On local TCP connections, empty or whitespace-only HELO and EHLO returned 250 and reset a previously accepted envelope. They now return 501 before changing the session or envelope. Without a prior successful greeting, MAIL remains rejected; a later valid greeting works.
- **PASS:** Local protocol tests retain the accepted sender, recipient and client trace identity after rejection. A valid mixed-case greeting with an address literal and legacy identifying text still succeeds and resets an active transaction. Standalone, open-workspace and local-account SQLite captures preserve the correct environment and, where applicable, the authenticated identity.
- **PASS:** Existing HELO, EHLO, SMTP client, authentication and STARTTLS session-reset checks pass. The original focused failure and rerun used `go test ./internal/smtpd -run '^(TestSMTPGreetingRequiresArgumentAndPreservesEnvelope|TestSMTPGreetingMissingBeforeInitialization|TestSMTPGreetingFailureCaptureModes)$' -count=1`.

This change checks for a missing argument only; it does not add full domain or address-literal validation. No external delivery, clustered rqlite, deployed-client compatibility, production TLS configuration or full regression suite was tested. M3.1 remains open for broader SMTP transport and envelope coverage.
