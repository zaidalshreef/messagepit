# SMTP authentication failure recovery

Date: 14 November 2026. Starting candidate: `39f77fc`. [RFC 4954](https://datatracker.ietf.org/doc/html/rfc4954#section-4) distinguishes successful authentication from an error. An AUTH handler error now clears the session's authenticated state and username even if the handler also returns `true`. PLAIN and LOGIN do not record an identity when their handler returns an error.

- **FAIL, then PASS:** Local TCP checks showed that PLAIN and LOGIN could record an identity on a `(true, error)` handler result; CRAM-MD5 could accept MAIL afterward. With optional authentication, a later capture could also inherit the failed identity. The rerun denies MAIL when authentication is required, leaves the username absent when it is optional, and permits a successful retry on the same connection. A rejected second AUTH after a successful one still leaves the existing authenticated session intact.
- **FAIL, then PASS:** A success-shaped handler error was emitted as a 235 reply. Malformed, success-shaped, continuation-shaped and multiline errors now receive a generic 454 without echoing their synthetic credential marker. Existing well-formed negative replies remain unchanged; a 421 reply closes the session. Well-formed negative handler replies are forwarded verbatim, so handler implementations remain responsible for excluding credentials from those messages.
- **PASS:** Focused local TCP checks cover PLAIN, LOGIN and CRAM-MD5 with synthetic handlers; standalone, open and local-account SQLite capture after a failed attempt; scoped token revocation and environment isolation; existing DATA error-reply, STARTTLS and scoped-auth behavior; and a focused race run. The local-account capture check uses the existing PLAIN token authentication.

## Open CRAM-MD5 identity issue

**FAIL, not fixed by this change:** A synthetic CRAM-MD5 handler can return success and receive a 235 reply, but the following message handler receives no username. In standalone mode this can omit the authenticated username from the capture. A scoped `mailHandler` requires an identity, so a compatible custom CRAM authenticator would be unable to capture after that nominal success; the built-in local-token CRAM flow itself was not established by this synthetic check.

The opt-in test `TestSMTPAuthCRAMIdentityReproducer` is skipped by default because it intentionally asserts the currently missing behavior. To reproduce the recorded failure with Go available, run:

```sh
MIM_DEVLAB_REPRO_CRAM_IDENTITY=1 go test ./internal/smtpd -run '^TestSMTPAuthCRAMIdentityReproducer$' -count=1
```

This is a separate open compatibility issue. No external provider, real delivery, clustered rqlite or full regression suite was tested.
