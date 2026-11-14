# POP3 command arguments and session recovery

14 November 2026. [RFC 1939](https://www.rfc-editor.org/rfc/rfc1939#section-5) defines the number of arguments for each transaction command; [RFC 2449](https://www.rfc-editor.org/rfc/rfc2449#section-5) defines `CAPA` without arguments.

- **Original failure:** Real standalone plaintext and TLS clients observed that `CAPA`, `STAT`, `NOOP`, `RSET` and `QUIT` accepted extra arguments, as did `LIST` and `DELE`. A malformed `RSET` cleared pending deletion marks, and a malformed `QUIT` committed a marked deletion and closed the connection.
- **Verified:** Both transports now reject arguments to `CAPA`, `STAT`, `NOOP`, `RSET` and `QUIT`, reject more than one `LIST` argument, and require exactly one `DELE` argument. Rejection happens before session state or pending deletion marks change. A client can issue valid commands, reset marks, retrieve mail and commit a later valid deletion on the same connection. A malformed `QUIT` before authentication is rejected without closing the connection; the client can then sign in. Transaction commands still report the existing unauthenticated error before authentication.
- **Regression checks:** Valid case-insensitive commands, trailing spaces, capabilities, TLS behavior, deletion visibility, QUIT failure recovery, credential-safe logging, the existing 50-message POP3 flow and shared-configuration rejection passed locally with race detection.

These checks cover the listed command arities, not every parser or authentication input. The cross-process maildrop-lock gap remains open in `pop3-concurrency-verification.md`.
