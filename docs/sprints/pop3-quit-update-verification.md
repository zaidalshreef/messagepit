# POP3 QUIT deletion failures

Date: 14 November 2026. Starting candidate: `e895fec`. [RFC 1939](https://datatracker.ietf.org/doc/html/rfc1939#section-6) requires a QUIT response to report whether marked-message removal succeeded, and forbids applying marks when a session disconnects without QUIT.

- **FAIL, then PASS:** A synthetic SQLite trigger rejected deletion after an authenticated client issued DELE. The configured POP3 listener sent `+OK` to QUIT before attempting the failed update. Over both implicit TLS and plaintext, the rerun sends a generic `-ERR`, closes the session, leaves the message available and permits deletion after the injected failure is removed. Storage error details are not returned to the client.
- **PASS:** A client that disconnects after DELE leaves the message intact; successful QUIT removes it before returning `+OK`. Existing standalone POP3, TLS/untrusted-server-certificate, shared-configuration and focused race checks pass. The initial failure and rerun used `go test ./internal/pop3 -run '^TestPOP3QuitReportsDeletionFailure$' -count=1`.

This fixes QUIT status and cleanup, not the independent [maildrop concurrency gap](pop3-concurrency-verification.md). Tests used disposable SQLite and loopback clients; clustered rqlite, a full regression suite and deployed networks remain unverified.
