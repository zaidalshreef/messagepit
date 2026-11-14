# SMTP greeting recovery

Date: 14 November 2026. Starting candidate: `2f37ac2`. [RFC 5321 sections 4.1.1.1 and 4.1.4](https://datatracker.ietf.org/doc/html/rfc5321#section-4.1.4) require a greeting argument and specify that a rejected EHLO must preserve the existing session state. The RFC also advises tolerating historical identifying text after an address literal.

- **FAIL, then PASS:** On local TCP connections, empty or whitespace-only HELO and EHLO returned 250 and reset a previously accepted envelope. They now return 501 before changing the session or envelope. Without a prior successful greeting, MAIL remains rejected; a later valid greeting works.
- **PASS:** Local protocol tests retain the accepted sender, recipient and client trace identity after rejection. A valid mixed-case greeting with an address literal and legacy identifying text still succeeds and resets an active transaction. Standalone, open-workspace and local-account SQLite captures preserve the correct environment and, where applicable, the authenticated identity.
- **PASS:** Existing HELO, EHLO, SMTP client, authentication and STARTTLS session-reset checks pass. The original focused failure and rerun used `go test ./internal/smtpd -run '^(TestSMTPGreetingRequiresArgumentAndPreservesEnvelope|TestSMTPGreetingMissingBeforeInitialization|TestSMTPGreetingFailureCaptureModes)$' -count=1`.

This change checks for a missing argument only; it does not add full domain or address-literal validation. No external delivery, clustered rqlite, deployed-client compatibility, production TLS configuration or full regression suite was tested. M3.1 remains open for broader SMTP transport and envelope coverage.

## Embedded controls in greeting arguments

Starting candidate: `fd241a4`. [RFC 5321](https://datatracker.ietf.org/doc/html/rfc5321#section-4.1.1.1) describes greeting arguments and historical identifying text, while its [reply syntax](https://datatracker.ietf.org/doc/html/rfc5321#section-4.2) permits horizontal tab but not carriage return in reply text.

- **FAIL, then PASS:** A local TCP probe confirmed that a nonempty HELO or EHLO containing an embedded carriage return was accepted, returned that byte in the 250 reply and copied it into the generated Received trace. Desired-behavior tests also failed for NUL, escape, DEL and a Unicode control. The rerun rejects embedded non-tab control characters with 501 before changing the identity or transaction, and redacts the invalid greeting in incoming debug logs. Existing horizontal-tab and legacy identifying text remain accepted.
- **PASS:** Focused protocol and SQLite checks cover both greeting verbs, safe error replies, transaction recovery, standalone/open/local-account capture, environment isolation and scoped authentication. Existing greeting, authentication, debug-redaction and STARTTLS checks also passed. The focused race run passed after test-session cleanup was synchronized.
- **Test evidence:** The first post-fix debug-log assertion incorrectly classified the legitimate CRLF in an outgoing multiline EHLO reply as unsafe; the test was corrected to inspect incoming command logs. The first race run also failed because the shared test listener fixture could finish before its SMTP session goroutine while the test toggled the global debug flag. The test now closes and waits for each session before changing that flag; the same race command then passed.

The focused race command was:

```sh
go test -race ./internal/smtpd -run '^(TestSMTPGreetingControlReproducer|TestSMTPGreetingControlCaptureModes|TestSMTPGreetingControlDebugLogs)$' -count=1
```

This validates embedded non-tab controls in HELO/EHLO arguments; it does not add full greeting syntax validation, change line-termination handling, or assess other SMTP commands, external delivery, clustered rqlite or deployed servers.
