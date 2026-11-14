# SMTP authentication failure recovery

Date: 14 November 2026. Starting candidate: `39f77fc`. [RFC 4954](https://datatracker.ietf.org/doc/html/rfc4954#section-4) distinguishes successful authentication from an error. An AUTH handler error now clears the session's authenticated state and username even if the handler also returns `true`. PLAIN and LOGIN do not record an identity when their handler returns an error.

- **FAIL, then PASS:** Local TCP checks showed that PLAIN and LOGIN could record an identity on a `(true, error)` handler result; CRAM-MD5 could accept MAIL afterward. With optional authentication, a later capture could also inherit the failed identity. The rerun denies MAIL when authentication is required, leaves the username absent when it is optional, and permits a successful retry on the same connection. A rejected second AUTH after a successful one still leaves the existing authenticated session intact.
- **FAIL, then PASS:** A success-shaped handler error was emitted as a 235 reply. Malformed, success-shaped, continuation-shaped and multiline errors now receive a generic 454 without echoing their synthetic credential marker. Existing well-formed negative replies remain unchanged; a 421 reply closes the session. Well-formed negative handler replies are forwarded verbatim, so handler implementations remain responsible for excluding credentials from those messages.
- **PASS:** Focused local TCP checks cover PLAIN, LOGIN and CRAM-MD5 with synthetic handlers; standalone, open and local-account SQLite capture after a failed attempt; scoped token revocation and environment isolation; existing DATA error-reply, STARTTLS and scoped-auth behavior; and a focused race run. The local-account capture check uses the existing PLAIN token authentication.

## CRAM-MD5 identity follow-up

**FAIL on `8be6364`, then PASS:** A custom CRAM-MD5 handler could return success and receive a 235 reply, but the following message handler received no username. This omitted the authenticated username in standalone captures and prevented a compatible scoped handler from capturing. The username now uses the same identity hook as PLAIN and LOGIN only after an error-free success. Failed authentication clears it; the callback still receives the same username, hexadecimal digest and challenge. [RFC 2195](https://datatracker.ietf.org/doc/html/rfc2195#section-2) specifies those CRAM response components, and [RFC 3207](https://datatracker.ietf.org/doc/html/rfc3207#section-4.2) requires session knowledge to be discarded after STARTTLS.

- The original reproducer is now an ordinary test. Focused local TCP checks also cover HMAC verification with synthetic credentials, invalid and revoked credentials, independent transactions and concurrent sessions on the same server, successful scoped capture without crossing environments, and an actual verified STARTTLS handshake. Scoped checks use the token as the test username and confirm that `scopedSMTPIdentity` strips its secret before the capture handler receives it; SMTP read logs do not contain the secret or CRAM response.
- **Limitation:** These checks inject a test-only CRAM verifier. The built-in service-token authenticator stores hashes and does not verify CRAM challenge digests; configured built-in SMTP authentication disables CRAM. This change does not add built-in CRAM support, store a password, or alter PLAIN or LOGIN.
- **FAIL on `29ba26d`, then PASS after a separate fix:** The Go race detector found concurrent reads and writes of the shared default `Server.MaxRecipients` in `session.serve`. Each session now resolves its default locally without changing the shared server configuration. The exact same race check passed afterward; a separate protocol check confirms the default limit of 100, a configured limit of 3, rejection beyond each limit and recovery after RSET.

The race check before and after the recipient-limit fix was:

```sh
go test -race ./internal/smtpd -run '^(TestSMTPAuthCRAMCaptureModesAndRevocation|TestSMTPAuthCRAMSTARTTLSResetsIdentity|TestSMTPAuthCRAMConcurrentSessionIsolation)$' -count=1
```

No external provider, real delivery, clustered rqlite or full regression suite was tested.

## CRAM initial response follow-up

**FAIL, then PASS:** A local TCP client sent an initial response with `AUTH CRAM-MD5`; the server previously issued a challenge instead of rejecting it. The same focused test now receives `501 5.7.0` for an encoded value, `=` and `*`, without calling the verifier. A valid CRAM exchange then succeeds on the same connection. [RFC 4954](https://www.rfc-editor.org/rfc/rfc4954#section-4) requires this rejection for mechanisms in which the server begins the exchange. The existing built-in CRAM limitation above still applies.
